package sqlite_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/domus-hub/domus/internal/application/presence"
	"github.com/domus-hub/domus/internal/infrastructure/config"
	"github.com/domus-hub/domus/internal/infrastructure/sqlite"
	"github.com/stretchr/testify/require"
)

func TestVacationRepositoryPersistsRoutineScheduleAndExecutionCheckpoint(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(config.DatabaseConfig{
		Path: filepath.Join(t.TempDir(), "vacation.db"),
		WALMode: false, BusyTimeoutMs: 1000,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, sqlite.Migrate(ctx, db))

	repo := sqlite.NewVacationRepository(db)
	lastRun := time.Date(2026, time.October, 20, 20, 31, 0, 0, time.UTC)
	action := presence.SimulatedAction{
		ID: "routine-living-room", EntityID: "light.living_room", Command: "turn_on",
		TimeOfDaySec: 20*60*60 + 30*60, JitterMin: -1,
		DaysOfWeek: []time.Weekday{time.Tuesday, time.Thursday},
		LastExecuted: lastRun,
	}
	require.NoError(t, repo.SaveAction(ctx, action))

	loaded, err := repo.ListActions(ctx)
	require.NoError(t, err)
	require.Len(t, loaded, 1)
	require.Equal(t, action.ID, loaded[0].ID)
	require.Equal(t, action.EntityID, loaded[0].EntityID)
	require.Equal(t, action.Command, loaded[0].Command)
	require.Equal(t, action.TimeOfDaySec, loaded[0].TimeOfDaySec)
	require.Equal(t, action.JitterMin, loaded[0].JitterMin)
	require.Equal(t, action.DaysOfWeek, loaded[0].DaysOfWeek)
	require.True(t, action.LastExecuted.Equal(loaded[0].LastExecuted))

	// An update must replace the schedule but retain the checkpoint supplied by the caller.
	action.TimeOfDaySec = 7 * 60 * 60
	action.DaysOfWeek = []time.Weekday{time.Saturday}
	require.NoError(t, repo.SaveAction(ctx, action))
	loaded, err = repo.ListActions(ctx)
	require.NoError(t, err)
	require.Len(t, loaded, 1)
	require.Equal(t, 7*60*60, loaded[0].TimeOfDaySec)
	require.Equal(t, []time.Weekday{time.Saturday}, loaded[0].DaysOfWeek)
	require.True(t, action.LastExecuted.Equal(loaded[0].LastExecuted))

	require.NoError(t, repo.DeleteAction(ctx, action.ID))
	loaded, err = repo.ListActions(ctx)
	require.NoError(t, err)
	require.Empty(t, loaded)
	require.ErrorIs(t, repo.DeleteAction(ctx, action.ID), sql.ErrNoRows)
}

func TestVacationRepositoryRejectsInvalidRoutineBeforeWriting(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(config.DatabaseConfig{Path: ":memory:", WALMode: false, BusyTimeoutMs: 1000})
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, sqlite.Migrate(ctx, db))
	repo := sqlite.NewVacationRepository(db)

	err = repo.SaveAction(ctx, presence.SimulatedAction{
		ID: "unsafe", EntityID: "lock.front_door", Command: "unlock", TimeOfDaySec: 8 * 60 * 60,
	})
	require.ErrorIs(t, err, presence.ErrInvalidSimulatedAction)
	actions, err := repo.ListActions(ctx)
	require.NoError(t, err)
	require.Empty(t, actions)
}
