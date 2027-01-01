// Package sqlite provides SQLite database initialization, PRAGMA configuration,
// and embedded schema migrations for Domus.
package sqlite

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/domus-hub/domus/internal/domain/events"
	"github.com/domus-hub/domus/internal/infrastructure/config"
	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// DBPool encapsulates separate SQLite connection pools for serialized writes
// and high-throughput concurrent reads under WAL mode.
type DBPool struct {
	Write *sql.DB
	Read  *sql.DB
}

// Close closes both write and read database pools cleanly.
func (p *DBPool) Close() error {
	var firstErr error
	if p.Write != nil {
		if err := p.Write.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if p.Read != nil && p.Read != p.Write {
		if err := p.Read.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// sqliteDSN builds a DSN whose connection-scoped PRAGMAs are applied by the
// driver every time database/sql creates a physical connection.
func sqliteDSN(path string, cfg config.DatabaseConfig, readOnly bool) string {
	if path != ":memory:" {
		if absolute, err := filepath.Abs(path); err == nil {
			path = absolute
		}
		path = (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
	} else {
		path = "file::memory:"
	}

	busyTimeout := cfg.BusyTimeoutMs
	if busyTimeout <= 0 {
		busyTimeout = 5000
	}
	params := url.Values{}
	params.Set("_foreign_keys", "1")
	params.Set("_busy_timeout", fmt.Sprintf("%d", busyTimeout))
	params.Set("_synchronous", "NORMAL")
	if cfg.WALMode && !readOnly {
		params.Set("_journal_mode", "WAL")
	}
	if readOnly {
		params.Set("_query_only", "1")
	}
	return path + "?" + params.Encode()
}

// Open establishes a SQLite connection pool. Connection-scoped PRAGMAs are
// part of the driver DSN so every connection receives the same settings.
func Open(cfg config.DatabaseConfig) (*sql.DB, error) {
	if cfg.Path == "" {
		return nil, fmt.Errorf("sqlite: database path cannot be empty")
	}
	if cfg.Path != ":memory:" {
		dir := filepath.Dir(cfg.Path)
		if dir != "." && dir != "" {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("sqlite: failed to create database directory: %w", err)
			}
		}
	}

	db, err := sql.Open("sqlite", sqliteDSN(cfg.Path, cfg, false))
	if err != nil {
		return nil, fmt.Errorf("sqlite: failed to open database: %w", err)
	}
	maxConns := cfg.MaxOpenConns
	if maxConns <= 0 {
		maxConns = 1
	}
	db.SetMaxOpenConns(maxConns)

	// Ping forces creation and initialization of the first physical connection,
	// surfacing invalid DSN PRAGMAs during startup rather than on a later query.
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("sqlite: failed to initialize database connection: %w", err)
	}
	return db, nil
}

// OpenDualPool opens separate write and read connection pools for SQLite.
// The write pool has MaxOpenConns = 1 to guarantee serialized write transactions.
// The read pool has MaxOpenConns = max(4, NumCPU*2) to allow high-throughput concurrent SELECTs in WAL mode.
func OpenDualPool(cfg config.DatabaseConfig) (*DBPool, error) {
	writeCfg := cfg
	writeCfg.MaxOpenConns = 1
	writeDB, err := Open(writeCfg)
	if err != nil {
		return nil, fmt.Errorf("sqlite: failed to open write pool: %w", err)
	}

	// Each :memory: connection owns a separate database. Keep tests and
	// in-memory deployments on the same single connection for reads and writes.
	if cfg.Path == ":memory:" {
		return &DBPool{Write: writeDB, Read: writeDB}, nil
	}

	readDB, err := sql.Open("sqlite", sqliteDSN(cfg.Path, cfg, true))
	if err != nil {
		_ = writeDB.Close()
		return nil, fmt.Errorf("sqlite: failed to open read pool: %w", err)
	}

	readConns := cfg.MaxOpenConns
	if readConns <= 1 {
		readConns = runtime.NumCPU() * 2
		if readConns < 4 {
			readConns = 4
		}
	}
	readDB.SetMaxOpenConns(readConns)
	readDB.SetMaxIdleConns(readConns)
	if err := readDB.Ping(); err != nil {
		_ = readDB.Close()
		_ = writeDB.Close()
		return nil, fmt.Errorf("sqlite: failed to initialize read-only pool: %w", err)
	}

	return &DBPool{Write: writeDB, Read: readDB}, nil
}

// Migrate executes pending migrations embedded in migrationFS in a single transaction.
func Migrate(ctx context.Context, db *sql.DB) error {
	// Ensure schema_version table exists to track migrations
	_, err := db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_version (
			version     INTEGER PRIMARY KEY,
			applied_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
		);
	`)
	if err != nil {
		return fmt.Errorf("sqlite: failed to verify schema_version table: %w", err)
	}

	migrations := []struct {
		version int
		file    string
	}{
		{version: 1, file: "migrations/000001_init.up.sql"},
		{version: 2, file: "migrations/000002_family_invites.up.sql"},
		{version: 3, file: "migrations/000003_floorplans.up.sql"},
		{version: 4, file: "migrations/000004_chores.up.sql"},
		{version: 5, file: "migrations/000005_advanced_features.up.sql"},
		{version: 6, file: "migrations/000006_hardware_and_advanced_dashboards.up.sql"},
		{version: 7, file: "migrations/000007_advanced_ecosystem.up.sql"},
		{version: 8, file: "migrations/000008_shopping_list.up.sql"},
		{version: 9, file: "migrations/000009_advanced_security_and_integrations.up.sql"},
		{version: 10, file: "migrations/000010_home_assistant_parity.up.sql"},
		{version: 11, file: "migrations/000011_scripts_logbook_push.up.sql"},
		{version: 12, file: "migrations/000012_outbound_webhooks_and_inapp_notifications.up.sql"},
		{version: 13, file: "migrations/000013_home_finance.up.sql"},
		{version: 14, file: "migrations/000014_pantry_recipes_mealplan.up.sql"},
		{version: 15, file: "migrations/000015_medicines.up.sql"},
		{version: 16, file: "migrations/000016_predictive_climate.up.sql"},
		{version: 17, file: "migrations/000017_predictive_climate_profiles.up.sql"},
		{version: 18, file: "migrations/000018_advanced_features_persistence.up.sql"},
		{version: 19, file: "migrations/000019_marketplace_tiers_and_community.up.sql"},
		{version: 20, file: "migrations/000020_granular_user_permissions.up.sql"},
		{version: 21, file: "migrations/000021_predictive_climate_presence.up.sql"},
		{version: 22, file: "migrations/000022_web_push.up.sql"},
		{version: 23, file: "migrations/000023_household_web_push_preferences.up.sql"},
		{version: 24, file: "migrations/000024_secure_alarm_pin_defaults.up.sql"},
		{version: 25, file: "migrations/000025_climate_history.up.sql"},
		{version: 26, file: "migrations/000026_receipt_history.up.sql"},
		{version: 27, file: "migrations/000027_chore_recurrence_links.up.sql"},
		{version: 28, file: "migrations/000028_plugin_marketplace.up.sql"},
		{version: 29, file: "migrations/000029_medicine_packages_and_pao_defaults.up.sql"},
		{version: 30, file: "migrations/000030_remote_backup_encrypted_credentials.up.sql"},
		{version: 31, file: "migrations/000031_media_player_transports.up.sql"},
		{version: 32, file: "migrations/000032_home_care_assets_documents.up.sql"},
		{version: 33, file: "migrations/000033_medicine_therapies.up.sql"},
		{version: 34, file: "migrations/000034_medicine_intake_notifications.up.sql"},
		{version: 35, file: "migrations/000035_maintenance_reminder_preferences.up.sql"},
		{version: 36, file: "migrations/000036_energy_tariff_schedules.up.sql"},
		{version: 37, file: "migrations/000037_home_document_sources_and_compression.up.sql"},
		{version: 38, file: "migrations/000038_recipe_title_uniqueness.up.sql"},
		{version: 39, file: "migrations/000039_recipe_kitchen_equipment.up.sql"},
		{version: 40, file: "migrations/000040_recipe_enrichment.up.sql"},
		{version: 41, file: "migrations/000041_pantry_unit_cost.up.sql"},
		{version: 42, file: "migrations/000042_pantry_item_source_recipe.up.sql"},
		{version: 43, file: "migrations/000043_recipe_ingredient_order.up.sql"},
		{version: 44, file: "migrations/000044_safety_valve_entity_alarm_pending.up.sql"},
		{version: 45, file: "migrations/000045_audit_hash_chain.up.sql"},
		{version: 46, file: "migrations/000046_totp_replay_share_revocation.up.sql"},
		{version: 47, file: "migrations/000047_shopping_item_order.up.sql"},
		{version: 48, file: "migrations/000048_medicine_therapy_structured_dose.up.sql"},
	}

	for _, m := range migrations {
		var count int
		err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM schema_version WHERE version = ?;", m.version).Scan(&count)
		if err != nil {
			return fmt.Errorf("sqlite: failed to query schema_version for v%d: %w", m.version, err)
		}
		if count > 0 {
			continue // Already applied
		}

		content, err := migrationFS.ReadFile(m.file)
		if err != nil {
			return fmt.Errorf("sqlite: failed to read migration %s: %w", m.file, err)
		}

		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("sqlite: failed to start migration transaction for v%d: %w", m.version, err)
		}

		if _, err := tx.ExecContext(ctx, string(content)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("sqlite: failed to execute migration v%d (%s): %w", m.version, m.file, err)
		}

		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO schema_version (version) VALUES (?);", m.version); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("sqlite: failed to record schema_version %d: %w", m.version, err)
		}

		if err := tx.Commit(); err != nil {
			return fmt.Errorf("sqlite: failed to commit migration transaction for v%d: %w", m.version, err)
		}
	}

	return nil
}

// LogWALTrace logs a SQLite WAL transaction or query execution correlating it with W3C distributed trace context.
func LogWALTrace(ctx context.Context, op string, duration time.Duration, err error) {
	attrs := []any{
		"db", "sqlite_wal",
		"operation", op,
		"duration_ms", duration.Milliseconds(),
	}
	if tc := events.TraceFromContext(ctx); tc != nil {
		attrs = append(attrs, "trace_id", tc.TraceID, "span_id", tc.SpanID, "traceparent", tc.String())
	}
	if err != nil {
		attrs = append(attrs, "error", err.Error())
		slog.Error("sqlite wal operation failed", attrs...)
	} else if duration > 50*time.Millisecond {
		slog.Warn("sqlite wal slow query", attrs...)
	} else {
		slog.Debug("sqlite wal operation", attrs...)
	}
}
