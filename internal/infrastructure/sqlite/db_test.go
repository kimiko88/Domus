// Package sqlite_test tests the SQLite database connection, PRAGMA configuration,
// and embedded schema migrations (TDD red-to-green phase).
package sqlite_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/domus-hub/domus/internal/domain/entity"
	"github.com/domus-hub/domus/internal/infrastructure/config"
	"github.com/domus-hub/domus/internal/infrastructure/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOpen_PRAGMAsAndPing(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "test_domus.db")

	cfg := config.DatabaseConfig{
		Path:          dbPath,
		WALMode:       true,
		BusyTimeoutMs: 5000,
		MaxOpenConns:  1,
	}

	db, err := sqlite.Open(cfg)
	require.NoError(t, err)
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	err = db.PingContext(ctx)
	assert.NoError(t, err)

	// Verify journal_mode is WAL
	var journalMode string
	err = db.QueryRowContext(ctx, "PRAGMA journal_mode;").Scan(&journalMode)
	require.NoError(t, err)
	assert.Equal(t, "wal", journalMode)

	// Verify foreign_keys is ON
	var foreignKeys int
	err = db.QueryRowContext(ctx, "PRAGMA foreign_keys;").Scan(&foreignKeys)
	require.NoError(t, err)
	assert.Equal(t, 1, foreignKeys)

	// Verify busy_timeout is set
	var busyTimeout int
	err = db.QueryRowContext(ctx, "PRAGMA busy_timeout;").Scan(&busyTimeout)
	require.NoError(t, err)
	assert.Equal(t, 5000, busyTimeout)
}

func TestMigrate_CreatesAllTablesAndIsIdempotent(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "test_migrate.db")

	cfg := config.DatabaseConfig{
		Path:          dbPath,
		WALMode:       true,
		BusyTimeoutMs: 5000,
		MaxOpenConns:  1,
	}

	db, err := sqlite.Open(cfg)
	require.NoError(t, err)
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1st migration run
	err = sqlite.Migrate(ctx, db)
	require.NoError(t, err)

	// Verify tables exist
	expectedTables := []string{
		"areas",
		"integrations",
		"devices",
		"entities",
		"users",
		"sessions",
		"automations",
		"automation_runs",
		"scenes",
		"state_history",
		"audit_log",
		"schema_version",
		"marketplace_repositories",
		"marketplace_packages",
		"medicine_pao_defaults",
		"medicine_regimens",
		"medicine_intakes",
		"web_push_preferences",
	}

	for _, table := range expectedTables {
		var name string
		query := "SELECT name FROM sqlite_master WHERE type='table' AND name=?;"
		err := db.QueryRowContext(ctx, query, table).Scan(&name)
		assert.NoError(t, err, "Table %s should exist in database", table)
		assert.Equal(t, table, name)
	}

	// 2nd migration run (idempotency check)
	err = sqlite.Migrate(ctx, db)
	assert.NoError(t, err, "Migrate must be idempotent")
}

func TestForeignKeyEnforcement(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "test_fk.db")

	cfg := config.DatabaseConfig{
		Path:          dbPath,
		WALMode:       true,
		BusyTimeoutMs: 5000,
		MaxOpenConns:  1,
	}

	db, err := sqlite.Open(cfg)
	require.NoError(t, err)
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	require.NoError(t, sqlite.Migrate(ctx, db))

	// Inserting a device with non-existent integration_id must fail due to FK
	_, err = db.ExecContext(ctx, `
		INSERT INTO devices (id, integration_id, external_id, name)
		VALUES ('dev-1', 'non-existent-integration', 'ext-1', 'Living Room Sensor');
	`)
	assert.Error(t, err, "Inserting child record with invalid FK must fail")
}

func TestOpenDualPool_WriteAndReadConnections(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "test_dual_pool.db")

	cfg := config.DatabaseConfig{
		Path:          dbPath,
		WALMode:       true,
		BusyTimeoutMs: 5000,
		MaxOpenConns:  1,
	}

	pool, err := sqlite.OpenDualPool(cfg)
	require.NoError(t, err)
	defer pool.Close()

	require.NotNil(t, pool.Write)
	require.NotNil(t, pool.Read)
	assert.NotEqual(t, pool.Write, pool.Read, "File-based DB should have distinct write and read pools")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	require.NoError(t, sqlite.Migrate(ctx, pool.Write))

	// Write record via Write connection
	_, err = pool.Write.ExecContext(ctx, `
		INSERT INTO areas (id, name, icon)
		VALUES ('area-kitchen', 'Cucina', 'kitchen');
	`)
	require.NoError(t, err)

	// Read record via Read connection
	var areaName string
	err = pool.Read.QueryRowContext(ctx, "SELECT name FROM areas WHERE id = ?;", "area-kitchen").Scan(&areaName)
	require.NoError(t, err)
	assert.Equal(t, "Cucina", areaName)

	// Pin several physical connections simultaneously. Every connection must
	// be foreign-key aware, use the configured timeout, and reject writes.
	const concurrentReadConnections = 4
	connections := make([]*sql.Conn, 0, concurrentReadConnections)
	defer func() {
		for _, conn := range connections {
			_ = conn.Close()
		}
	}()
	for i := 0; i < concurrentReadConnections; i++ {
		conn, err := pool.Read.Conn(ctx)
		require.NoError(t, err)
		connections = append(connections, conn)

		var foreignKeys, busyTimeout, queryOnly, synchronous int
		require.NoError(t, conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys))
		require.NoError(t, conn.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busyTimeout))
		require.NoError(t, conn.QueryRowContext(ctx, "PRAGMA query_only").Scan(&queryOnly))
		require.NoError(t, conn.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&synchronous))
		assert.Equal(t, 1, foreignKeys, "foreign_keys must be enabled on read connection %d", i)
		assert.Equal(t, 5000, busyTimeout, "busy_timeout must be configured on read connection %d", i)
		assert.Equal(t, 1, queryOnly, "query_only must be enabled on read connection %d", i)
		// SQLite reports synchronous=NORMAL as numeric value 1.
		assert.Equal(t, 1, synchronous, "synchronous=NORMAL must be configured on read connection %d", i)

		_, err = conn.ExecContext(ctx, "INSERT INTO areas (id, name, icon) VALUES (?, ?, ?)", "read-write-"+string(rune('a'+i)), "Not allowed", "ban")
		assert.Error(t, err, "read-only connection %d must reject INSERT", i)
	}
}

func TestMigrate_UpgradesSchemaVersion27To34(t *testing.T) {
	db, err := sqlite.Open(config.DatabaseConfig{
		Path:          ":memory:",
		WALMode:       false,
		BusyTimeoutMs: 1000,
	})
	require.NoError(t, err)
	defer db.Close()

	ctx := context.Background()
	_, err = db.ExecContext(ctx, `
		CREATE TABLE schema_version (
			version INTEGER PRIMARY KEY,
			applied_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
		);
	`)
	require.NoError(t, err)
	// Seed the tables expected in a valid v27 database; migrations 29 and 30
	// alter these existing tables in-place.
	_, err = db.ExecContext(ctx, `
		CREATE TABLE users (
			id TEXT PRIMARY KEY, enabled INTEGER NOT NULL DEFAULT 1
		);
		CREATE TABLE web_push_preferences (
			user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
			alarm_alerts INTEGER NOT NULL DEFAULT 1,
			emergency_alerts INTEGER NOT NULL DEFAULT 1,
			device_offline_alerts INTEGER NOT NULL DEFAULT 1,
			automation_failure_alerts INTEGER NOT NULL DEFAULT 1,
			command_failure_alerts INTEGER NOT NULL DEFAULT 0,
			network_alerts INTEGER NOT NULL DEFAULT 1,
			camera_alerts INTEGER NOT NULL DEFAULT 0,
			doorbell_alerts INTEGER NOT NULL DEFAULT 1,
			pantry_alerts INTEGER NOT NULL DEFAULT 0,
			finance_alerts INTEGER NOT NULL DEFAULT 0,
			task_alerts INTEGER NOT NULL DEFAULT 1,
			medicine_expiry_alerts INTEGER NOT NULL DEFAULT 1,
			medicine_low_stock_alerts INTEGER NOT NULL DEFAULT 1,
			medicine_expiry_days INTEGER NOT NULL DEFAULT 7,
			food_expiry_alerts INTEGER NOT NULL DEFAULT 1,
			food_low_stock_alerts INTEGER NOT NULL DEFAULT 1,
			food_expiry_days INTEGER NOT NULL DEFAULT 3,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		);
		INSERT INTO users(id, enabled) VALUES ('legacy-push-user', 1);
		INSERT INTO web_push_preferences(user_id) VALUES ('legacy-push-user');
		CREATE TABLE medicines (
			id TEXT PRIMARY KEY, name TEXT NOT NULL, active_ingredient TEXT, dosage TEXT, form TEXT,
			aic TEXT, barcode TEXT, lot_number TEXT, expiration_date TEXT NOT NULL,
			pao_days INTEGER NOT NULL DEFAULT 0, opened_at TEXT,
			effective_expiration_date TEXT NOT NULL, location TEXT NOT NULL DEFAULT 'armadietto_bagno',
			requires_cold_chain INTEGER NOT NULL DEFAULT 0, quantity REAL NOT NULL DEFAULT 1.0,
			unit TEXT NOT NULL DEFAULT 'compresse', min_threshold REAL NOT NULL DEFAULT 0.0,
			prescription_required INTEGER NOT NULL DEFAULT 0, notes TEXT,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		);
		CREATE TABLE remote_backup_configs (
			id TEXT PRIMARY KEY, enabled INTEGER NOT NULL DEFAULT 0,
			destination_type TEXT NOT NULL DEFAULT 'webdav', endpoint TEXT NOT NULL DEFAULT '',
			path TEXT NOT NULL DEFAULT '/DomusBackups', bucket TEXT NOT NULL DEFAULT '',
			retention_days INTEGER NOT NULL DEFAULT 7, encryption_enabled INTEGER NOT NULL DEFAULT 1,
			updated_at DATETIME NOT NULL
		);
		CREATE TABLE media_players (
			id TEXT PRIMARY KEY, name TEXT NOT NULL, device_id TEXT, area_id TEXT,
			platform TEXT NOT NULL, state TEXT NOT NULL DEFAULT 'idle',
			volume REAL NOT NULL DEFAULT 0.5, muted INTEGER NOT NULL DEFAULT 0,
			current_title TEXT, current_artist TEXT,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		);
	`)
	require.NoError(t, err)
	for version := 1; version <= 27; version++ {
		_, err = db.ExecContext(ctx, "INSERT INTO schema_version(version) VALUES (?)", version)
		require.NoError(t, err)
	}

	require.NoError(t, sqlite.Migrate(ctx, db))
	for _, table := range []string{"marketplace_repositories", "marketplace_packages", "medicine_pao_defaults", "medicine_regimens", "medicine_intakes"} {
		var found string
		require.NoError(t, db.QueryRowContext(ctx,
			"SELECT name FROM sqlite_master WHERE type='table' AND name=?", table).Scan(&found))
		assert.Equal(t, table, found)
	}
	var maxVersion int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT MAX(version) FROM schema_version").Scan(&maxVersion))
	assert.Equal(t, 34, maxVersion)

	columns := map[string]bool{}
	rows, err := db.QueryContext(ctx, "PRAGMA table_info(remote_backup_configs)")
	require.NoError(t, err)
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, dataType string
		var defaultValue sql.NullString
		require.NoError(t, rows.Scan(&cid, &name, &dataType, &notNull, &defaultValue, &primaryKey))
		columns[name] = true
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	assert.True(t, columns["credentials_encrypted"])
	assert.True(t, columns["interval_minutes"])

	mediaColumns := map[string]bool{}
	mediaRows, err := db.QueryContext(ctx, "PRAGMA table_info(media_players)")
	require.NoError(t, err)
	for mediaRows.Next() {
		var cid, notNull, primaryKey int
		var name, dataType string
		var defaultValue sql.NullString
		require.NoError(t, mediaRows.Scan(&cid, &name, &dataType, &notNull, &defaultValue, &primaryKey))
		mediaColumns[name] = true
	}
	require.NoError(t, mediaRows.Err())
	require.NoError(t, mediaRows.Close())
	assert.True(t, mediaColumns["endpoint"])
	assert.True(t, mediaColumns["current_url"])
	intakeColumns := map[string]bool{}
	intakeRows, err := db.QueryContext(ctx, "PRAGMA table_info(medicine_intakes)")
	require.NoError(t, err)
	for intakeRows.Next() {
		var cid, notNull, primaryKey int
		var name, dataType string
		var defaultValue sql.NullString
		require.NoError(t, intakeRows.Scan(&cid, &name, &dataType, &notNull, &defaultValue, &primaryKey))
		intakeColumns[name] = true
	}
	require.NoError(t, intakeRows.Err())
	require.NoError(t, intakeRows.Close())
	assert.True(t, intakeColumns["delivery_scope"])

	pushColumns := map[string]bool{}
	pushRows, err := db.QueryContext(ctx, "PRAGMA table_info(web_push_preferences)")
	require.NoError(t, err)
	for pushRows.Next() {
		var cid, notNull, primaryKey int
		var name, dataType string
		var defaultValue sql.NullString
		require.NoError(t, pushRows.Scan(&cid, &name, &dataType, &notNull, &defaultValue, &primaryKey))
		pushColumns[name] = true
	}
	require.NoError(t, pushRows.Err())
	require.NoError(t, pushRows.Close())
	assert.True(t, pushColumns["medicine_intake_alerts"])
	var existingPreference int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT medicine_intake_alerts FROM web_push_preferences WHERE user_id = ?", "legacy-push-user").Scan(&existingPreference))
	assert.Equal(t, 1, existingPreference, "v27 subscribers keep the enabled default after upgrade")
}

func TestRepositories_DualPoolAndWarmUp(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "test_repos_dual.db")

	cfg := config.DatabaseConfig{
		Path:          dbPath,
		WALMode:       true,
		BusyTimeoutMs: 5000,
		MaxOpenConns:  1,
	}

	pool, err := sqlite.OpenDualPool(cfg)
	require.NoError(t, err)
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	require.NoError(t, sqlite.Migrate(ctx, pool.Write))

	repos := sqlite.NewRepositoriesWithPool(pool)
	require.NotNil(t, repos)
	require.NotNil(t, repos.CachedEntities)

	// Insert entity through repos.Entities (which writes via Write pool and caches)
	err = repos.Entities.Create(ctx, &entity.Entity{
		ID:        "light.kitchen_main",
		EntityKey: "light.kitchen_main",
		Domain:    "light",
		Name:      "Kitchen Light",
		Writable:  true,
		State:     "off",
	})
	require.NoError(t, err)

	// Test WarmUp preloading
	err = repos.WarmUp(ctx)
	assert.NoError(t, err)

	// Fast cache read
	ent, err := repos.Entities.GetByID(ctx, "light.kitchen_main")
	require.NoError(t, err)
	assert.Equal(t, "Kitchen Light", ent.Name)
}
