package sqlite_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/domus-hub/domus/internal/domain/audit"
	"github.com/domus-hub/domus/internal/infrastructure/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func auditTestRepo(t *testing.T) (*sqlite.AuditRepository, *sql.DB) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "domus.db")+"?_busy_timeout=5000")
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	require.NoError(t, sqlite.Migrate(context.Background(), db))
	return sqlite.NewAuditRepository(db), db
}

func TestAuditHashChain_VerifyTamperPurge(t *testing.T) {
	repo, db := auditTestRepo(t)
	ctx := context.Background()
	base := time.Now().UTC().Add(-100 * 24 * time.Hour)
	for i := 0; i < 3; i++ {
		require.NoError(t, repo.Record(ctx, &audit.Entry{ActorType: audit.ActorSystem, Action: "old", CreatedAt: base.Add(time.Duration(i) * time.Hour)}))
	}
	for i := 0; i < 2; i++ {
		require.NoError(t, repo.Record(ctx, &audit.Entry{ActorType: audit.ActorLocalUser, ActorID: "u1", Action: "new"}))
	}
	verified, legacy, err := repo.VerifyChain(ctx)
	require.NoError(t, err)
	assert.Equal(t, 5, verified)
	assert.Equal(t, 0, legacy)

	// Retention purge keeps the surviving chain verifiable via checkpoint.
	n, err := repo.PurgeOlderThan(ctx, time.Now().UTC().Add(-90*24*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, int64(3), n)
	verified, _, err = repo.VerifyChain(ctx)
	require.NoError(t, err)
	assert.Equal(t, 2, verified)

	// Editing a surviving row breaks verification.
	_, err = db.Exec(`UPDATE audit_log SET action = 'forged' WHERE id = (SELECT MIN(id) FROM audit_log)`)
	require.NoError(t, err)
	_, _, err = repo.VerifyChain(ctx)
	require.Error(t, err)
}

func TestAuditHashChain_DeletionDetectedAndConcurrentWriters(t *testing.T) {
	repo, db := auditTestRepo(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = repo.Record(ctx, &audit.Entry{ActorType: audit.ActorSystem, Action: "concurrent"})
		}()
	}
	wg.Wait()
	verified, _, err := repo.VerifyChain(ctx)
	require.NoError(t, err)
	assert.Equal(t, 8, verified)
	_, err = db.Exec(`DELETE FROM audit_log WHERE id = (SELECT MIN(id)+1 FROM audit_log)`)
	require.NoError(t, err)
	_, _, err = repo.VerifyChain(ctx)
	require.Error(t, err)
}

func TestAuditHashChain_LegacyPrefixAnchored(t *testing.T) {
	repo, db := auditTestRepo(t)
	ctx := context.Background()
	_, err := db.Exec(`INSERT INTO audit_log (actor_type, action, payload, created_at) VALUES ('system','legacy','{}','2026-01-01T00:00:00Z')`)
	require.NoError(t, err)
	require.NoError(t, repo.Record(ctx, &audit.Entry{ActorType: audit.ActorSystem, Action: "chained"}))
	verified, legacy, err := repo.VerifyChain(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, verified)
	assert.Equal(t, 1, legacy)
}
