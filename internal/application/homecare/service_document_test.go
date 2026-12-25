package homecare_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"

	domaincalendar "github.com/domus-hub/domus/internal/domain/calendar"
	domainchore "github.com/domus-hub/domus/internal/domain/chore"
	domainshopping "github.com/domus-hub/domus/internal/domain/shopping"

	apphome "github.com/domus-hub/domus/internal/application/homecare"
	domainhome "github.com/domus-hub/domus/internal/domain/homecare"
	"github.com/domus-hub/domus/internal/infrastructure/config"
	"github.com/domus-hub/domus/internal/infrastructure/sqlite"
	"github.com/stretchr/testify/require"
)

func TestServiceUpdateDocumentPreservesOrReplacesFileAtomically(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(config.DatabaseConfig{
		Path: ":memory:", WALMode: false, BusyTimeoutMs: 1000, MaxOpenConns: 1,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, sqlite.Migrate(ctx, db))

	repo := sqlite.NewHomeCareRepository(db)
	service := apphome.NewService(repo, nil)
	asset := &domainhome.Asset{
		ID: "asset-manual-test", Name: "Caldaia test",
		Category: domainhome.CategoryBoiler, Active: true,
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	require.NoError(t, repo.CreateAsset(ctx, asset))

	original := []byte("%PDF-1.7\\noriginal manual")
	originalHash := sha256.Sum256(original)
	document := &domainhome.Document{
		ID: "manual-test", AssetID: asset.ID, Title: "Manuale originale",
		Category: "manual", Filename: "manuale.pdf", ContentType: "application/pdf",
		SizeBytes: int64(len(original)), SHA256: hex.EncodeToString(originalHash[:]),
		Content: original, CreatedAt: time.Now().UTC(),
	}
	require.NoError(t, service.CreateDocument(ctx, document))

	// Metadata-only edits must preserve the existing bytes and filename.
	require.NoError(t, service.UpdateDocument(ctx, &domainhome.Document{
		ID: document.ID, AssetID: asset.ID, Title: "Manuale rinominato", Category: "manual",
	}))
	stored, err := service.GetDocument(ctx, document.ID)
	require.NoError(t, err)
	require.Equal(t, "Manuale rinominato", stored.Title)
	require.Equal(t, "manuale.pdf", stored.Filename)
	require.Equal(t, original, stored.Content)

	// Replacing the attachment updates the same record; it does not delete the
	// document and recreate it under a different identifier.
	replacement := []byte("%PDF-1.7\\nreplacement manual")
	replacementHash := sha256.Sum256(replacement)
	require.NoError(t, service.UpdateDocument(ctx, &domainhome.Document{
		ID: document.ID, AssetID: asset.ID, Title: "Manuale aggiornato", Category: "manual",
		Filename: "manuale-nuovo.pdf", ContentType: "application/pdf",
		SizeBytes: int64(len(replacement)), SHA256: hex.EncodeToString(replacementHash[:]),
		Content: replacement,
	}))
	stored, err = service.GetDocument(ctx, document.ID)
	require.NoError(t, err)
	require.Equal(t, "manual-test", stored.ID)
	require.Equal(t, "manuale-nuovo.pdf", stored.Filename)
	require.Equal(t, replacement, stored.Content)
}


type maintenanceTestChoreCreator struct {
	created []*domainchore.Chore
}

func (f *maintenanceTestChoreCreator) CreateTask(_ context.Context, chore *domainchore.Chore) error {
	f.created = append(f.created, chore)
	return nil
}

type maintenanceTestCalendarCreator struct{}

func (maintenanceTestCalendarCreator) CreateCalendarEvent(_ context.Context, _, _ string, _, _ time.Time, _ string) (*domaincalendar.Event, error) {
	return &domaincalendar.Event{ID: "calendar-event-test"}, nil
}

type maintenanceTestShoppingCreator struct{}

func (maintenanceTestShoppingCreator) AddItem(_ context.Context, _, _ string, _ domainshopping.Category, _ string) (*domainshopping.Item, error) {
	return &domainshopping.Item{ID: "shopping-item-test"}, nil
}

func TestServiceCreatesAndPersistsAllSelectedMaintenanceLinks(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(config.DatabaseConfig{
		Path: ":memory:", WALMode: false, BusyTimeoutMs: 1000, MaxOpenConns: 1,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, sqlite.Migrate(ctx, db))

	repo := sqlite.NewHomeCareRepository(db)
	choreCreator := &maintenanceTestChoreCreator{}
	service := apphome.NewService(repo, choreCreator).
		WithCalendar(maintenanceTestCalendarCreator{}).
		WithShopping(maintenanceTestShoppingCreator{})

	now := time.Now().UTC()
	due := now.Add(24 * time.Hour)
	appointment := now.Add(48 * time.Hour)
	record := &domainhome.MaintenanceRecord{
		ID: "maintenance-links-test", Title: "Revisione caldaia", Kind: "inspection",
		DueAt: &due, AppointmentAt: &appointment, PurchaseItem: "Filtro caldaia",
		Status: domainhome.MaintenancePlanned, Recurrence: domainhome.RecurrenceYearly,
	}
	require.NoError(t, service.CreateMaintenance(ctx, record))

	task, err := service.CreateTaskForMaintenance(ctx, record.ID, "")
	require.NoError(t, err)
	require.True(t, task.Created)
	require.NotEmpty(t, task.TaskID)
	require.Len(t, choreCreator.created, 1)
	require.Equal(t, record.Title, choreCreator.created[0].Title)

	event, err := service.CreateAppointmentForMaintenance(ctx, record.ID)
	require.NoError(t, err)
	require.True(t, event.Created)
	require.Equal(t, "calendar-event-test", event.ID)

	shoppingItem, err := service.CreateShoppingItemForMaintenance(ctx, record.ID)
	require.NoError(t, err)
	require.True(t, shoppingItem.Created)
	require.Equal(t, "shopping-item-test", shoppingItem.ID)

	stored, err := repo.GetMaintenance(ctx, record.ID)
	require.NoError(t, err)
	require.Equal(t, task.TaskID, stored.ChoreID)
	require.Equal(t, event.ID, stored.CalendarEventID)
	require.Equal(t, shoppingItem.ID, stored.ShoppingItemID)

	// Repeated requests reuse the persisted links rather than duplicating resources.
	taskAgain, err := service.CreateTaskForMaintenance(ctx, record.ID, "")
	require.NoError(t, err)
	require.False(t, taskAgain.Created)
	require.Equal(t, task.TaskID, taskAgain.TaskID)
}
