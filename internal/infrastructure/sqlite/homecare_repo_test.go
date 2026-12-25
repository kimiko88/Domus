package sqlite_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"math/rand"
	"testing"
	"time"

	domainenergy "github.com/domus-hub/domus/internal/domain/energy"
	domainhome "github.com/domus-hub/domus/internal/domain/homecare"
	"github.com/domus-hub/domus/internal/infrastructure/config"
	"github.com/domus-hub/domus/internal/infrastructure/crypto"
	"github.com/domus-hub/domus/internal/infrastructure/sqlite"
	"github.com/stretchr/testify/require"
)

func openHomeCareTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sqlite.Open(config.DatabaseConfig{
		Path: ":memory:", WALMode: false, BusyTimeoutMs: 1000, MaxOpenConns: 1,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, sqlite.Migrate(context.Background(), db))
	return db
}

func TestHomeCareRepository_AssetMaintenanceAndEncryptedDocumentRoundTrip(t *testing.T) {
	db := openHomeCareTestDB(t)
	ctx := context.Background()
	repo := sqlite.NewHomeCareRepository(db)
	cipher, err := crypto.NewEnvelopeCipher([]byte("test-homecare-master-key"))
	require.NoError(t, err)
	repo.WithCipher(cipher)

	now := time.Now().UTC().Truncate(time.Second)
	warranty := now.AddDate(2, 0, 0)
	asset := &domainhome.Asset{
		ID: "boiler-1", Name: "Caldaia piano terra",
		Category: domainhome.CategoryBoiler, Manufacturer: "Example",
		Model: "B-100", SerialNumber: "SN-001", Location: "Locale tecnico",
		Installer: "Installatore", WarrantyUntil: &warranty, Active: true,
		CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, repo.CreateAsset(ctx, asset))
	storedAsset, err := repo.GetAsset(ctx, asset.ID)
	require.NoError(t, err)
	require.Equal(t, asset.Name, storedAsset.Name)
	require.Equal(t, asset.Category, storedAsset.Category)
	require.True(t, storedAsset.Active)
	require.NotNil(t, storedAsset.WarrantyUntil)
	require.True(t, storedAsset.WarrantyUntil.Equal(warranty))

	due := now.Add(24 * time.Hour)
	appointment := now.Add(48 * time.Hour)
	maintenance := &domainhome.MaintenanceRecord{
		ID: "service-1", AssetID: asset.ID, Title: "Revisione annuale",
		Kind: "inspection", DueAt: &due, AppointmentAt: &appointment, PurchaseItem: "Filtro caldaia",
		Status: domainhome.MaintenancePlanned, Recurrence: domainhome.RecurrenceYearly, CostEUR: 85,
		CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, repo.CreateMaintenance(ctx, maintenance))
	require.NoError(t, repo.SetMaintenanceTask(ctx, maintenance.ID, "chore-1"))
	storedMaintenance, err := repo.GetMaintenance(ctx, maintenance.ID)
	require.NoError(t, err)
	require.Equal(t, "chore-1", storedMaintenance.ChoreID)
	require.Equal(t, asset.ID, storedMaintenance.AssetID)
	require.Equal(t, domainhome.RecurrenceYearly, storedMaintenance.Recurrence)
	require.NotNil(t, storedMaintenance.AppointmentAt)
	require.True(t, storedMaintenance.AppointmentAt.Equal(appointment))
	require.Equal(t, "Filtro caldaia", storedMaintenance.PurchaseItem)
	require.ErrorIs(t, repo.SetMaintenanceTask(ctx, maintenance.ID, "chore-2"), domainhome.ErrMaintenanceTaskAlreadySet)
	require.NoError(t, repo.SetMaintenanceCalendarEvent(ctx, maintenance.ID, "event-1"))
	require.NoError(t, repo.SetMaintenanceShoppingItem(ctx, maintenance.ID, "shop-1"))
	require.ErrorIs(t, repo.SetMaintenanceCalendarEvent(ctx, maintenance.ID, "event-2"), domainhome.ErrAppointmentAlreadyLinked)
	require.ErrorIs(t, repo.SetMaintenanceShoppingItem(ctx, maintenance.ID, "shop-2"), domainhome.ErrShoppingItemAlreadyLinked)
	storedMaintenance, err = repo.GetMaintenance(ctx, maintenance.ID)
	require.NoError(t, err)
	require.Equal(t, "event-1", storedMaintenance.CalendarEventID)
	require.Equal(t, "shop-1", storedMaintenance.ShoppingItemID)

	payload := []byte("%PDF-1.7\\nexample maintenance manual")
	sum := sha256.Sum256(payload)
	document := &domainhome.Document{
		ID: "manual-1", AssetID: asset.ID, MaintenanceID: maintenance.ID,
		Title: "Manuale caldaia", Category: "manual", Filename: "manuale.pdf",
		ContentType: "application/pdf", SizeBytes: int64(len(payload)),
		SHA256: hex.EncodeToString(sum[:]), Content: payload, CreatedAt: now,
	}
	require.NoError(t, repo.CreateDocument(ctx, document))

	var storedPayload []byte
	var encrypted int
	require.NoError(t, db.QueryRowContext(ctx,
		"SELECT content,content_encrypted FROM home_documents WHERE id=?", document.ID,
	).Scan(&storedPayload, &encrypted))
	require.Equal(t, 1, encrypted)
	require.NotEqual(t, payload, storedPayload)
	require.NotContains(t, string(storedPayload), crypto.EncryptedPrefix)
	require.Equal(t, int64(len(storedPayload)), document.StoredSizeBytes)
	require.Less(t, len(storedPayload), len(payload)+len(crypto.EncryptedPrefix)+32, "binary encryption must not incur Base64 expansion")

	storedDocument, err := repo.GetDocument(ctx, document.ID)
	require.NoError(t, err)
	require.Equal(t, payload, storedDocument.Content)
	require.Equal(t, document.SHA256, storedDocument.SHA256)

	replacement := []byte("%PDF-1.7\\nreplacement manual revision")
	replacementSum := sha256.Sum256(replacement)
	document.Title = "Manuale caldaia aggiornato"
	document.Filename = "manuale-revisione.pdf"
	document.Content = replacement
	document.SizeBytes = int64(len(replacement))
	document.SHA256 = hex.EncodeToString(replacementSum[:])
	require.NoError(t, repo.UpdateDocument(ctx, document))
	updatedDocument, err := repo.GetDocument(ctx, document.ID)
	require.NoError(t, err)
	require.Equal(t, "manual-1", updatedDocument.ID, "replacement must update the existing document, not create or delete its identity")
	require.Equal(t, "Manuale caldaia aggiornato", updatedDocument.Title)
	require.Equal(t, replacement, updatedDocument.Content, "the replacement payload must be readable after encryption")

	list, err := repo.ListDocuments(ctx, asset.ID, "")
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Empty(t, list[0].Content, "document listing must not load or expose binary content")
	require.NoError(t, repo.DeleteDocument(ctx, document.ID))
	_, err = repo.GetDocument(ctx, document.ID)
	require.ErrorIs(t, err, domainhome.ErrDocumentNotFound)
}

func TestUtilityMeterReadingRepository_DeltaCostAndCounterReset(t *testing.T) {
	db := openHomeCareTestDB(t)
	ctx := context.Background()
	meterRepo := sqlite.NewUtilityMeterRepository(db)
	meter := &domainenergy.UtilityMeter{
		ID: "electricity-main", Name: "Contatore elettrico",
		UtilityType: "electricity", Unit: "kWh", CostPerUnit: 0.30,
		SourceEntityID: "sensor.electricity_total", CurrentReading: 100,
	}
	require.NoError(t, meterRepo.Create(ctx, meter))

	readings := sqlite.NewUtilityMeterReadingRepository(db)
	now := time.Now().UTC().Truncate(time.Second)
	first, err := readings.Record(ctx, meter.ID, 110, now.Add(-2*time.Hour))
	require.NoError(t, err)
	require.InDelta(t, 10, first.ConsumptionDelta, 0.0001)
	require.InDelta(t, 3, first.CostEUR, 0.0001)
	require.False(t, first.ResetDetected)

	second, err := readings.Record(ctx, meter.ID, 125, now.Add(-time.Hour))
	require.NoError(t, err)
	require.InDelta(t, 15, second.ConsumptionDelta, 0.0001)
	require.InDelta(t, 4.5, second.CostEUR, 0.0001)

	reset, err := readings.Record(ctx, meter.ID, 3, now)
	require.NoError(t, err)
	require.True(t, reset.ResetDetected)
	require.Zero(t, reset.ConsumptionDelta)
	require.Zero(t, reset.CostEUR)

	latest, err := meterRepo.Get(ctx, meter.ID)
	require.NoError(t, err)
	require.InDelta(t, 3, latest.CurrentReading, 0.0001)
	require.NotNil(t, latest.LastReset)

	_, err = readings.Record(ctx, meter.ID, 10, now.Add(-time.Hour))
	require.ErrorIs(t, err, domainenergy.ErrMeterReadingOutOfOrder)

	history, err := readings.List(ctx, meter.ID, 10)
	require.NoError(t, err)
	require.Len(t, history, 3)
	require.Equal(t, reset.ID, history[0].ID)
	require.True(t, history[0].ResetDetected)
}

func TestUtilityMeterReadingRepository_RejectsInvalidValues(t *testing.T) {
	db := openHomeCareTestDB(t)
	ctx := context.Background()
	_, err := db.ExecContext(ctx, `
		INSERT INTO energy_utility_meters
			(id,name,utility_type,unit,cost_per_unit,source_entity_id,current_reading)
		VALUES ('meter-1','Acqua','water','L',0.002,'sensor.water',50)
	`)
	require.NoError(t, err)

	repo := sqlite.NewUtilityMeterReadingRepository(db)
	_, err = repo.Record(ctx, "meter-1", -1, time.Now())
	require.Error(t, err)
	_, err = repo.Record(ctx, "meter-1", 10, time.Now().Add(24*time.Hour))
	require.Error(t, err)
	_, err = repo.Record(ctx, "missing-meter", 10, time.Now())
	require.ErrorIs(t, err, domainenergy.ErrMeterNotFound)
}

func TestHomeCareRepository_CompactsLegacyEncryptedDocumentsOnRead(t *testing.T) {
	db := openHomeCareTestDB(t)
	ctx := context.Background()
	repo := sqlite.NewHomeCareRepository(db)
	cipher, err := crypto.NewEnvelopeCipher([]byte("test-homecare-master-key"))
	require.NoError(t, err)
	repo.WithCipher(cipher)

	payload := []byte("%PDF-1.7\\nlegacy PDF payload")
	sum := sha256.Sum256(payload)
	doc := &domainhome.Document{
		ID: "legacy-encrypted-pdf", Title: "Manuale legacy", Category: "manual",
		Filename: "manuale.pdf", ContentType: "application/pdf",
		SizeBytes: int64(len(payload)), SHA256: hex.EncodeToString(sum[:]),
		Content: payload, CreatedAt: time.Now().UTC(),
	}
	require.NoError(t, repo.CreateDocument(ctx, doc))

	legacyCiphertext, err := cipher.Encrypt(string(payload))
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `UPDATE home_documents SET content=?,stored_size_bytes=? WHERE id=?`,
		[]byte(legacyCiphertext), len(legacyCiphertext), doc.ID)
	require.NoError(t, err)

	stored, err := repo.GetDocument(ctx, doc.ID)
	require.NoError(t, err)
	require.Equal(t, payload, stored.Content)
	require.Less(t, stored.StoredSizeBytes, int64(len(legacyCiphertext)))

	var compactCiphertext []byte
	require.NoError(t, db.QueryRowContext(ctx, `SELECT content FROM home_documents WHERE id=?`, doc.ID).Scan(&compactCiphertext))
	require.True(t, cipher.IsCompactEncryptedBytes(compactCiphertext))
	require.Equal(t, int64(len(compactCiphertext)), stored.StoredSizeBytes)
}
func TestHomeCareRepository_CompressesOnlyWhenItSavesSpace(t *testing.T) {
	db := openHomeCareTestDB(t)
	ctx := context.Background()
	repo := sqlite.NewHomeCareRepository(db)
	cipher, err := crypto.NewEnvelopeCipher([]byte("test-homecare-master-key"))
	require.NoError(t, err)
	repo.WithCipher(cipher)

	payload := bytes.Repeat([]byte("manuale-di-manutenzione-domus-"), 8192)
	sum := sha256.Sum256(payload)
	doc := &domainhome.Document{
		ID: "compressed-manual", Title: "Manuale testo", Category: "manual",
		Filename: "manuale.txt", ContentType: "text/plain", SizeBytes: int64(len(payload)),
		SHA256: hex.EncodeToString(sum[:]), Content: payload, CreatedAt: time.Now().UTC(),
	}
	require.NoError(t, repo.CreateDocument(ctx, doc))
	require.Equal(t, "gzip", doc.ContentEncoding)
	require.Less(t, doc.StoredSizeBytes, doc.SizeBytes)

	stored, err := repo.GetDocument(ctx, doc.ID)
	require.NoError(t, err)
	require.Equal(t, payload, stored.Content)
	require.Equal(t, doc.SHA256, stored.SHA256)
	require.Equal(t, "gzip", stored.ContentEncoding)
	require.Less(t, stored.StoredSizeBytes, stored.SizeBytes)

	listing, err := repo.ListDocuments(ctx, "", "")
	require.NoError(t, err)
	require.Len(t, listing, 1)
	require.Empty(t, listing[0].Content)
	require.Equal(t, doc.SourceURL, listing[0].SourceURL)
}

func TestHomeCareRepository_LeavesAlreadyCompressedPDFUncompressed(t *testing.T) {
	db := openHomeCareTestDB(t)
	ctx := context.Background()
	repo := sqlite.NewHomeCareRepository(db)
	payload := make([]byte, len("%PDF-1.7\\n")+8192)
	copy(payload, []byte("%PDF-1.7\\n"))
	random := rand.New(rand.NewSource(42))
	_, err := random.Read(payload[len("%PDF-1.7\\n"):])
	require.NoError(t, err)
	sum := sha256.Sum256(payload)
	doc := &domainhome.Document{
		ID: "pdf-identity", Title: "Manuale PDF", Category: "manual",
		Filename: "manuale.pdf", ContentType: "application/pdf", SizeBytes: int64(len(payload)),
		SHA256: hex.EncodeToString(sum[:]), Content: payload, CreatedAt: time.Now().UTC(),
	}
	require.NoError(t, repo.CreateDocument(ctx, doc))
	require.Equal(t, "identity", doc.ContentEncoding)
	stored, err := repo.GetDocument(ctx, doc.ID)
	require.NoError(t, err)
	require.Equal(t, payload, stored.Content)
}


func TestHomeCareRepository_UpdatesAndDeletesAssetWithoutRemovingHistory(t *testing.T) {
	db := openHomeCareTestDB(t)
	ctx := context.Background()
	repo := sqlite.NewHomeCareRepository(db)
	now := time.Now().UTC().Truncate(time.Second)

	asset := &domainhome.Asset{
		ID: "asset-history-1", Name: "Caldaia", Category: domainhome.CategoryBoiler,
		Manufacturer: "Example", Model: "B-100", Active: true,
		CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, repo.CreateAsset(ctx, asset))

	asset.Name = "Caldaia aggiornata"
	asset.Active = false
	require.NoError(t, repo.UpdateAsset(ctx, asset))
	updated, err := repo.GetAsset(ctx, asset.ID)
	require.NoError(t, err)
	require.Equal(t, "Caldaia aggiornata", updated.Name)
	require.False(t, updated.Active)

	maintenance := &domainhome.MaintenanceRecord{
		ID: "asset-history-maintenance", AssetID: asset.ID, Title: "Revisione annuale",
		Status: domainhome.MaintenancePlanned, Recurrence: domainhome.RecurrenceNone,
		CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, repo.CreateMaintenance(ctx, maintenance))

	payload := []byte("%PDF-1.7\\nmanuale di prova")
	sum := sha256.Sum256(payload)
	document := &domainhome.Document{
		ID: "asset-history-document", AssetID: asset.ID, Title: "Manuale caldaia",
		Category: "manual", Filename: "manuale.pdf", ContentType: "application/pdf",
		SizeBytes: int64(len(payload)), SHA256: hex.EncodeToString(sum[:]),
		Content: payload, CreatedAt: now,
	}
	require.NoError(t, repo.CreateDocument(ctx, document))

	require.NoError(t, repo.DeleteAsset(ctx, asset.ID))
	_, err = repo.GetAsset(ctx, asset.ID)
	require.ErrorIs(t, err, domainhome.ErrAssetNotFound)

	storedMaintenance, err := repo.GetMaintenance(ctx, maintenance.ID)
	require.NoError(t, err)
	require.Empty(t, storedMaintenance.AssetID, "maintenance history must remain after its asset is removed")
	require.Equal(t, maintenance.Title, storedMaintenance.Title)

	storedDocument, err := repo.GetDocument(ctx, document.ID)
	require.NoError(t, err)
	require.Empty(t, storedDocument.AssetID, "saved manuals must remain after their asset is removed")
	require.Equal(t, payload, storedDocument.Content)
}
