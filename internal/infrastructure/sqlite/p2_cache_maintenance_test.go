package sqlite_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/domus-hub/domus/internal/domain/entity"
	"github.com/domus-hub/domus/internal/infrastructure/config"
	"github.com/domus-hub/domus/internal/infrastructure/sqlite"
)

func p2CachedRepo(t *testing.T) (context.Context, *sqlite.EntityRepository, *sqlite.CachedEntityRepository) {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "p2.db"), WALMode: true, BusyTimeoutMs: 5000})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := sqlite.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	base := sqlite.NewEntityRepository(db)
	return ctx, base, sqlite.NewCachedEntityRepository(base)
}

func p2Entity(id, key, state string, at time.Time) *entity.Entity {
	return &entity.Entity{ID: id, EntityKey: key, Domain: "light", Name: id, State: state,
		Attributes: `{}`, Available: true, LastChangedAt: at, LastUpdatedAt: at}
}

// C15: bypass writes become visible after Invalidate (and after the TTL),
// and Delete clears both indexes.
func TestCachedEntityRepository_InvalidationAndDelete(t *testing.T) {
	ctx, base, cached := p2CachedRepo(t)
	now := time.Now().UTC().Truncate(time.Second)
	if err := base.Create(ctx, p2Entity("e1", "light.a", `"on"`, now)); err != nil {
		t.Fatal(err)
	}
	if err := cached.WarmUp(ctx); err != nil {
		t.Fatal(err)
	}
	// Bypass write: invisible while fresh, visible after Invalidate.
	if err := base.UpdateState(ctx, "e1", `"off"`, `{}`, true, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	got, err := cached.GetByID(ctx, "e1")
	if err != nil || got.State != `"on"` {
		t.Fatalf("fresh cache should serve snapshot, got %+v err=%v", got, err)
	}
	cached.Invalidate()
	got, err = cached.GetByID(ctx, "e1")
	if err != nil || got.State != `"off"` {
		t.Fatalf("after Invalidate bypass write must be visible, got %+v err=%v", got, err)
	}
	// Delete removes both indexes.
	if err := cached.Delete(ctx, "e1"); err != nil {
		t.Fatal(err)
	}
	if _, err := cached.GetByKey(ctx, "light.a"); err == nil {
		t.Fatal("deleted entity still resolvable by key")
	}
}

// C15/C34: out-of-order telemetry is dropped and last_changed_at only moves
// on a real state change.
func TestEntityUpdateState_OutOfOrderAndLastChanged(t *testing.T) {
	ctx, base, cached := p2CachedRepo(t)
	t0 := time.Now().UTC().Truncate(time.Second)
	if err := cached.Create(ctx, p2Entity("e1", "light.a", `"on"`, t0)); err != nil {
		t.Fatal(err)
	}
	if err := cached.UpdateState(ctx, "e1", `"off"`, `{}`, true, t0.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	// Stale update must not regress state (cache or DB).
	if err := cached.UpdateState(ctx, "e1", `"on"`, `{}`, true, t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	got, err := base.GetByID(ctx, "e1")
	if err != nil || got.State != `"off"` {
		t.Fatalf("stale telemetry regressed DB state: %+v err=%v", got, err)
	}
	changed := got.LastChangedAt
	// Same state again: last_updated moves, last_changed does not.
	if err := base.UpdateState(ctx, "e1", `"off"`, `{"x":1}`, true, t0.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	got, err = base.GetByID(ctx, "e1")
	if err != nil {
		t.Fatal(err)
	}
	if !got.LastChangedAt.Equal(changed) {
		t.Fatalf("last_changed_at moved without state change: %v -> %v", changed, got.LastChangedAt)
	}
	if !got.LastUpdatedAt.After(changed) {
		t.Fatalf("last_updated_at should advance: changed=%v updated=%v", got.LastChangedAt, got.LastUpdatedAt)
	}
}

// C21: LastStats returns a copy; mutating it must not corrupt service state.
func TestMaintenanceLastStats_ReturnsCopy(t *testing.T) {
	ctx := context.Background()
	pool, err := sqlite.OpenDualPool(config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "m.db"), WALMode: true, BusyTimeoutMs: 5000, MaxOpenConns: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := sqlite.Migrate(ctx, pool.Write); err != nil {
		t.Fatal(err)
	}
	maint := sqlite.NewMaintenanceService(pool, sqlite.MaintenanceConfig{CheckpointInterval: time.Hour})
	if maint.LastStats() != nil {
		t.Fatal("LastStats before any checkpoint must be nil")
	}
	if _, err := maint.RunCheckpoint(ctx); err != nil {
		t.Fatal(err)
	}
	first := maint.LastStats()
	if first == nil {
		t.Fatal("expected stats after checkpoint")
	}
	first.Busy = 999
	if maint.LastStats().Busy == 999 {
		t.Fatal("LastStats leaked the internal pointer")
	}
	// Start/Stop/Start must not panic or wedge.
	maint.Start(ctx)
	maint.Start(ctx)
	maint.Stop()
	maint.Stop()
	maint.Start(ctx)
	maint.Stop()
}
