package sqlite_test

import (
	"context"
	"testing"

	domainShop "github.com/domus-hub/domus/internal/domain/shopping"
	"github.com/domus-hub/domus/internal/infrastructure/config"
	"github.com/domus-hub/domus/internal/infrastructure/sqlite"
	"github.com/stretchr/testify/require"
)

func TestShoppingRepositoryIntakeItemIsIdempotent(t *testing.T) {
	db, err := sqlite.Open(config.DatabaseConfig{
		Path: ":memory:",
		WALMode: false,
		BusyTimeoutMs: 1000,
		MaxOpenConns: 1,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	require.NoError(t, sqlite.Migrate(ctx, db))

	repo := sqlite.NewShoppingRepository(db)
	first := &domainShop.Item{
		Name: "Latte", Quantity: "2 kg", Category: domainShop.CategoryGrocery,
		Supermarket: "Coop", AddedBy: "test",
	}
	created, wasCreated, err := repo.IntakeItem(ctx, first)
	require.NoError(t, err)
	require.True(t, wasCreated)

	second := &domainShop.Item{
		Name: " latte ", Quantity: "1 kg", Category: domainShop.CategoryGrocery,
		Supermarket: " coop ", AddedBy: "test",
	}
	merged, wasCreated, err := repo.IntakeItem(ctx, second)
	require.NoError(t, err)
	require.False(t, wasCreated)
	require.Equal(t, created.ID, merged.ID)
	require.Equal(t, "3 kg", merged.Quantity)

	// Completing an item removes it from the active identity index.
	merged.Completed = true
	require.NoError(t, repo.SaveItem(ctx, merged))
	third, wasCreated, err := repo.IntakeItem(ctx, &domainShop.Item{
		Name: "Latte", Quantity: "1 kg", Category: domainShop.CategoryGrocery,
		Supermarket: "Coop", AddedBy: "test",
	})
	require.NoError(t, err)
	require.True(t, wasCreated)
	require.NotEqual(t, merged.ID, third.ID)

	require.NoError(t, repo.DeleteItem(ctx, third.ID))
	fourth, wasCreated, err := repo.IntakeItem(ctx, &domainShop.Item{
		Name: "Latte", Quantity: "500 g", Category: domainShop.CategoryGrocery,
		Supermarket: "Coop", AddedBy: "test",
	})
	require.NoError(t, err)
	require.True(t, wasCreated)
	require.NotEqual(t, third.ID, fourth.ID)
}
