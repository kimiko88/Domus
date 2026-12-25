// Package sqlite provides SQLite persistence for household assets and maintenance.
package sqlite

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"time"

	domainhome "github.com/domus-hub/domus/internal/domain/homecare"
	"github.com/domus-hub/domus/internal/infrastructure/crypto"
	"github.com/google/uuid"
)

var _ domainhome.Repository = (*HomeCareRepository)(nil)

// HomeCareRepository persists household assets, maintenance records and private documents.
type HomeCareRepository struct {
	db     *sql.DB
	cipher *crypto.EnvelopeCipher
}

func NewHomeCareRepository(db *sql.DB) *HomeCareRepository {
	return &HomeCareRepository{db: db}
}

// WithCipher encrypts document payloads at rest using Domus' existing envelope key.
func (r *HomeCareRepository) WithCipher(cipher *crypto.EnvelopeCipher) *HomeCareRepository {
	r.cipher = cipher
	return r
}

func (r *HomeCareRepository) CreateAsset(ctx context.Context, a *domainhome.Asset) error {
	if a.ID == "" {
		a.ID = uuid.NewString()
	}
	active := 0
	if a.Active {
		active = 1
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO home_assets (
			id,name,category,manufacturer,model,serial_number,location,area_id,device_id,
			installer,installed_at,purchased_at,warranty_until,expected_life_years,notes,active,
			created_at,updated_at
		) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
	`,
		a.ID, a.Name, string(a.Category), a.Manufacturer, a.Model, a.SerialNumber, a.Location,
		a.AreaID, a.DeviceID, a.Installer, nullableHomeTime(a.InstalledAt), nullableHomeTime(a.PurchasedAt),
		nullableHomeTime(a.WarrantyUntil), a.ExpectedLifeYears, a.Notes, active,
		a.CreatedAt.UTC().Format(time.RFC3339Nano), a.UpdatedAt.UTC().Format(time.RFC3339Nano),
	)
	if err != nil {
		return fmt.Errorf("sqlite: create home asset: %w", err)
	}
	return nil
}

func (r *HomeCareRepository) GetAsset(ctx context.Context, id string) (*domainhome.Asset, error) {
	return scanHomeAsset(r.db.QueryRowContext(ctx, `
		SELECT id,name,category,manufacturer,model,serial_number,location,area_id,device_id,
			installer,installed_at,purchased_at,warranty_until,expected_life_years,notes,active,
			created_at,updated_at
		FROM home_assets WHERE id=?
	`, id))
}

func (r *HomeCareRepository) ListAssets(ctx context.Context, category string) ([]*domainhome.Asset, error) {
	query := `
		SELECT id,name,category,manufacturer,model,serial_number,location,area_id,device_id,
			installer,installed_at,purchased_at,warranty_until,expected_life_years,notes,active,
			created_at,updated_at
		FROM home_assets
	`
	args := []any{}
	if category != "" {
		query += " WHERE category=?"
		args = append(args, category)
	}
	query += " ORDER BY active DESC, name COLLATE NOCASE ASC"
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("sqlite: list home assets: %w", err)
	}
	defer rows.Close()
	result := make([]*domainhome.Asset, 0)
	for rows.Next() {
		asset, scanErr := scanHomeAsset(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		result = append(result, asset)
	}
	return result, rows.Err()
}

func (r *HomeCareRepository) UpdateAsset(ctx context.Context, a *domainhome.Asset) error {
	active := 0
	if a.Active {
		active = 1
	}
	res, err := r.db.ExecContext(ctx, `
		UPDATE home_assets SET name=?,category=?,manufacturer=?,model=?,serial_number=?,location=?,
			area_id=?,device_id=?,installer=?,installed_at=?,purchased_at=?,warranty_until=?,
			expected_life_years=?,notes=?,active=?,updated_at=? WHERE id=?
	`,
		a.Name, string(a.Category), a.Manufacturer, a.Model, a.SerialNumber, a.Location,
		a.AreaID, a.DeviceID, a.Installer, nullableHomeTime(a.InstalledAt), nullableHomeTime(a.PurchasedAt),
		nullableHomeTime(a.WarrantyUntil), a.ExpectedLifeYears, a.Notes, active,
		time.Now().UTC().Format(time.RFC3339Nano), a.ID,
	)
	if err != nil {
		return fmt.Errorf("sqlite: update home asset: %w", err)
	}
	return requireHomeRows(res, domainhome.ErrAssetNotFound)
}

func (r *HomeCareRepository) DeleteAsset(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, "DELETE FROM home_assets WHERE id=?", id)
	if err != nil {
		return fmt.Errorf("sqlite: delete home asset: %w", err)
	}
	return requireHomeRows(res, domainhome.ErrAssetNotFound)
}

func (r *HomeCareRepository) CreateMaintenance(ctx context.Context, m *domainhome.MaintenanceRecord) error {
	if m.ID == "" {
		m.ID = uuid.NewString()
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO home_maintenance (
			id,asset_id,title,description,kind,due_at,completed_at,provider,cost_eur,status,
			recurrence,chore_id,appointment_at,calendar_event_id,purchase_item,shopping_item_id,
			source_type,source_id,created_at,updated_at
		) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
	`,
		m.ID, nullableHomeString(m.AssetID), m.Title, m.Description, m.Kind,
		nullableHomeTime(m.DueAt), nullableHomeTime(m.CompletedAt), m.Provider, m.CostEUR,
		string(m.Status), string(m.Recurrence), m.ChoreID, nullableHomeTime(m.AppointmentAt),
		m.CalendarEventID, m.PurchaseItem, m.ShoppingItemID, m.SourceType, m.SourceID,
		m.CreatedAt.UTC().Format(time.RFC3339Nano), m.UpdatedAt.UTC().Format(time.RFC3339Nano),
	)
	if err != nil {
		return fmt.Errorf("sqlite: create maintenance record: %w", err)
	}
	return nil
}

func (r *HomeCareRepository) GetMaintenance(ctx context.Context, id string) (*domainhome.MaintenanceRecord, error) {
	return scanHomeMaintenance(r.db.QueryRowContext(ctx, homeMaintenanceSelect+" WHERE id=?", id))
}

func (r *HomeCareRepository) GetMaintenanceBySource(ctx context.Context, sourceType, sourceID string) (*domainhome.MaintenanceRecord, error) {
	return scanHomeMaintenance(r.db.QueryRowContext(ctx,
		homeMaintenanceSelect+" WHERE source_type=? AND source_id=?", sourceType, sourceID))
}

func (r *HomeCareRepository) ListMaintenance(ctx context.Context, assetID, status string) ([]*domainhome.MaintenanceRecord, error) {
	query := homeMaintenanceSelect
	conditions := make([]string, 0, 2)
	args := make([]any, 0, 2)
	if assetID != "" {
		conditions = append(conditions, "asset_id=?")
		args = append(args, assetID)
	}
	if status != "" {
		conditions = append(conditions, "status=?")
		args = append(args, status)
	}
	if len(conditions) > 0 {
		query += " WHERE " + conditions[0]
		for _, condition := range conditions[1:] {
			query += " AND " + condition
		}
	}
	query += " ORDER BY CASE WHEN due_at IS NULL THEN 1 ELSE 0 END, due_at ASC, created_at DESC"
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("sqlite: list maintenance records: %w", err)
	}
	defer rows.Close()
	result := make([]*domainhome.MaintenanceRecord, 0)
	for rows.Next() {
		record, scanErr := scanHomeMaintenance(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		result = append(result, record)
	}
	return result, rows.Err()
}

func (r *HomeCareRepository) UpdateMaintenance(ctx context.Context, m *domainhome.MaintenanceRecord) error {
	res, err := r.db.ExecContext(ctx, `
		UPDATE home_maintenance SET asset_id=?,title=?,description=?,kind=?,due_at=?,completed_at=?,
			provider=?,cost_eur=?,status=?,recurrence=?,appointment_at=?,purchase_item=?,updated_at=? WHERE id=?
	`,
		nullableHomeString(m.AssetID), m.Title, m.Description, m.Kind, nullableHomeTime(m.DueAt),
		nullableHomeTime(m.CompletedAt), m.Provider, m.CostEUR, string(m.Status),
		string(m.Recurrence), nullableHomeTime(m.AppointmentAt), m.PurchaseItem,
		time.Now().UTC().Format(time.RFC3339Nano), m.ID,
	)
	if err != nil {
		return fmt.Errorf("sqlite: update maintenance record: %w", err)
	}
	return requireHomeRows(res, domainhome.ErrMaintenanceNotFound)
}

func (r *HomeCareRepository) DeleteMaintenance(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, "DELETE FROM home_maintenance WHERE id=?", id)
	if err != nil {
		return fmt.Errorf("sqlite: delete maintenance record: %w", err)
	}
	return requireHomeRows(res, domainhome.ErrMaintenanceNotFound)
}

// SetMaintenanceTask uses a compare-and-set update so retried API requests do not
// overwrite an already-linked chore.
func (r *HomeCareRepository) SetMaintenanceTask(ctx context.Context, id, choreID string) error {
	res, err := r.db.ExecContext(ctx, `
		UPDATE home_maintenance SET chore_id=?,updated_at=?
		WHERE id=? AND (chore_id='' OR chore_id IS NULL)
	`, choreID, time.Now().UTC().Format(time.RFC3339Nano), id)
	if err != nil {
		return fmt.Errorf("sqlite: link maintenance chore: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected > 0 {
		return nil
	}
	existing, err := r.GetMaintenance(ctx, id)
	if err != nil {
		return err
	}
	if existing.ChoreID == choreID {
		return nil
	}
	return domainhome.ErrMaintenanceTaskAlreadySet
}

// SetMaintenanceCalendarEvent idempotently links a created calendar appointment.
func (r *HomeCareRepository) SetMaintenanceCalendarEvent(ctx context.Context, id, eventID string) error {
	return r.setMaintenanceLink(ctx, id, "calendar_event_id", eventID, domainhome.ErrAppointmentAlreadyLinked)
}

// SetMaintenanceShoppingItem idempotently links a shopping-list item to an intervention.
func (r *HomeCareRepository) SetMaintenanceShoppingItem(ctx context.Context, id, itemID string) error {
	return r.setMaintenanceLink(ctx, id, "shopping_item_id", itemID, domainhome.ErrShoppingItemAlreadyLinked)
}

func (r *HomeCareRepository) setMaintenanceLink(ctx context.Context, id, column, value string, conflict error) error {
	// column is supplied only by the two fixed methods above.
	query := "UPDATE home_maintenance SET " + column + "=?,updated_at=? WHERE id=? AND (" + column + "='' OR " + column + " IS NULL)"
	res, err := r.db.ExecContext(ctx, query, value, time.Now().UTC().Format(time.RFC3339Nano), id)
	if err != nil {
		return fmt.Errorf("sqlite: link maintenance resource: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected > 0 {
		return nil
	}
	existing, err := r.GetMaintenance(ctx, id)
	if err != nil {
		return err
	}
	var linked string
	switch column {
	case "calendar_event_id":
		linked = existing.CalendarEventID
	case "shopping_item_id":
		linked = existing.ShoppingItemID
	default:
		return errors.New("sqlite: unsupported maintenance link column")
	}
	if linked == value {
		return nil
	}
	return conflict
}

func (r *HomeCareRepository) CreateDocument(ctx context.Context, d *domainhome.Document) error {
	if d.ID == "" {
		d.ID = uuid.NewString()
	}
	payload := append([]byte(nil), d.Content...)
	encoding := "identity"
	// PDFs, JPEGs and DOCX files are already compressed. Keep them unchanged
	// unless gzip actually reduces the stored payload.
	var compressed bytes.Buffer
	writer := gzip.NewWriter(&compressed)
	if _, err := writer.Write(payload); err != nil {
		_ = writer.Close()
		return fmt.Errorf("sqlite: compress home document: %w", err)
	}
	if err := writer.Close(); err != nil {
		return fmt.Errorf("sqlite: finalize home document compression: %w", err)
	}
	if compressed.Len() < len(payload) {
		payload = append([]byte(nil), compressed.Bytes()...)
		encoding = "gzip"
	}
	encrypted := 0
	if r.cipher != nil {
		ciphertext, err := r.cipher.EncryptBytes(payload)
		if err != nil {
			return fmt.Errorf("sqlite: encrypt home document: %w", err)
		}
		payload = []byte(ciphertext)
		encrypted = 1
	}
	d.ContentEncoding = encoding
	d.StoredSizeBytes = int64(len(payload))
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO home_documents (
			id,asset_id,maintenance_id,title,category,filename,content_type,size_bytes,
			stored_size_bytes,content_encoding,source_url,sha256,content,content_encrypted,created_at
		) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
	`,
		d.ID, nullableHomeString(d.AssetID), nullableHomeString(d.MaintenanceID),
		d.Title, d.Category, d.Filename, d.ContentType, d.SizeBytes,
		d.StoredSizeBytes, encoding, nullableHomeString(d.SourceURL), d.SHA256,
		payload, encrypted, d.CreatedAt.UTC().Format(time.RFC3339Nano),
	)
	if err != nil {
		return fmt.Errorf("sqlite: create home document: %w", err)
	}
	return nil
}

// UpdateDocument replaces document metadata and bytes in one SQL update. The
// previous payload remains intact unless the caller supplies a validated replacement.
func (r *HomeCareRepository) UpdateDocument(ctx context.Context, d *domainhome.Document) error {
	payload := append([]byte(nil), d.Content...)
	encoding := "identity"
	var compressed bytes.Buffer
	writer := gzip.NewWriter(&compressed)
	if _, err := writer.Write(payload); err != nil {
		_ = writer.Close()
		return fmt.Errorf("sqlite: compress home document: %w", err)
	}
	if err := writer.Close(); err != nil {
		return fmt.Errorf("sqlite: finalize home document compression: %w", err)
	}
	if compressed.Len() < len(payload) {
		payload = append([]byte(nil), compressed.Bytes()...)
		encoding = "gzip"
	}
	encrypted := 0
	if r.cipher != nil {
		ciphertext, err := r.cipher.EncryptBytes(payload)
		if err != nil {
			return fmt.Errorf("sqlite: encrypt home document: %w", err)
		}
		payload = append([]byte(nil), ciphertext...)
		encrypted = 1
	}
	d.ContentEncoding = encoding
	d.StoredSizeBytes = int64(len(payload))
	result, err := r.db.ExecContext(ctx, `
		UPDATE home_documents SET
			asset_id=?,maintenance_id=?,title=?,category=?,filename=?,content_type=?,size_bytes=?,
			stored_size_bytes=?,content_encoding=?,source_url=?,sha256=?,content=?,content_encrypted=?
		WHERE id=?
	`,
		nullableHomeString(d.AssetID), nullableHomeString(d.MaintenanceID), d.Title, d.Category,
		d.Filename, d.ContentType, d.SizeBytes, d.StoredSizeBytes, encoding,
		nullableHomeString(d.SourceURL), d.SHA256, payload, encrypted, d.ID,
	)
	if err != nil {
		return fmt.Errorf("sqlite: update home document: %w", err)
	}
	return requireHomeRows(result, domainhome.ErrDocumentNotFound)
}

func (r *HomeCareRepository) GetDocument(ctx context.Context, id string) (*domainhome.Document, error) {
	var (
		d          domainhome.Document
		assetID    sql.NullString
		maintID    sql.NullString
		sourceURL  sql.NullString
		payload    []byte
		encoding   string
		encrypted  int
		createdAt  string
	)
	err := r.db.QueryRowContext(ctx, `
		SELECT id,asset_id,maintenance_id,title,category,filename,content_type,size_bytes,
			stored_size_bytes,content_encoding,source_url,sha256,content,content_encrypted,created_at
		FROM home_documents WHERE id=?
	`, id).Scan(
		&d.ID, &assetID, &maintID, &d.Title, &d.Category, &d.Filename, &d.ContentType,
		&d.SizeBytes, &d.StoredSizeBytes, &encoding, &sourceURL, &d.SHA256, &payload, &encrypted, &createdAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domainhome.ErrDocumentNotFound
		}
		return nil, fmt.Errorf("sqlite: get home document: %w", err)
	}
	d.AssetID, d.MaintenanceID, d.SourceURL = assetID.String, maintID.String, sourceURL.String
	d.ContentEncoding = encoding
	if encrypted == 1 {
		if r.cipher == nil {
			return nil, errors.New("sqlite: home document is encrypted but no envelope cipher is configured")
		}
		legacyCiphertext := !r.cipher.IsCompactEncryptedBytes(payload)
		storedCiphertext := append([]byte(nil), payload...)
		plain, err := r.cipher.DecryptBytes(payload)
		if err != nil {
			return nil, fmt.Errorf("sqlite: decrypt home document: %w", err)
		}
		payload = plain

		// Compact legacy Base64 ciphertext lazily on first read. This preserves
		// compatibility with existing archives while reclaiming Base64 expansion.
		if legacyCiphertext {
			if compact, encryptErr := r.cipher.EncryptBytes(payload); encryptErr == nil {
				if result, updateErr := r.db.ExecContext(ctx, `
					UPDATE home_documents SET content=?,stored_size_bytes=?
					WHERE id=? AND content_encrypted=1 AND content=?
				`, compact, len(compact), id, storedCiphertext); updateErr == nil {
					if affected, rowsErr := result.RowsAffected(); rowsErr == nil && affected > 0 {
						d.StoredSizeBytes = int64(len(compact))
					}
				}
			}
		}
	}
	switch encoding {
	case "", "identity":
		d.Content = payload
	case "gzip":
		reader, err := gzip.NewReader(bytes.NewReader(payload))
		if err != nil {
			return nil, fmt.Errorf("sqlite: open compressed home document: %w", err)
		}
		plain, readErr := io.ReadAll(io.LimitReader(reader, domainhome.MaxDocumentSize+1))
		closeErr := reader.Close()
		if readErr != nil {
			return nil, fmt.Errorf("sqlite: decompress home document: %w", readErr)
		}
		if closeErr != nil {
			return nil, fmt.Errorf("sqlite: close compressed home document: %w", closeErr)
		}
		if int64(len(plain)) > domainhome.MaxDocumentSize {
			return nil, errors.New("sqlite: decompressed home document exceeds the configured size limit")
		}
		d.Content = plain
	default:
		return nil, fmt.Errorf("sqlite: unsupported home document content encoding %q", encoding)
	}
	d.CreatedAt, _ = parseHomeTime(createdAt)
	return &d, nil
}

func (r *HomeCareRepository) ListDocuments(ctx context.Context, assetID, maintenanceID string) ([]*domainhome.Document, error) {
	query := `
		SELECT id,asset_id,maintenance_id,title,category,filename,content_type,size_bytes,
			stored_size_bytes,content_encoding,source_url,sha256,created_at
		FROM home_documents
	`
	conditions := make([]string, 0, 2)
	args := make([]any, 0, 2)
	if assetID != "" {
		conditions = append(conditions, "asset_id=?")
		args = append(args, assetID)
	}
	if maintenanceID != "" {
		conditions = append(conditions, "maintenance_id=?")
		args = append(args, maintenanceID)
	}
	if len(conditions) > 0 {
		query += " WHERE " + conditions[0]
		for _, condition := range conditions[1:] {
			query += " AND " + condition
		}
	}
	query += " ORDER BY created_at DESC"
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("sqlite: list home documents: %w", err)
	}
	defer rows.Close()
	result := make([]*domainhome.Document, 0)
	for rows.Next() {
		var d domainhome.Document
		var asset, maintenance, sourceURL sql.NullString
		var created string
		if err := rows.Scan(&d.ID, &asset, &maintenance, &d.Title, &d.Category, &d.Filename,
			&d.ContentType, &d.SizeBytes, &d.StoredSizeBytes, &d.ContentEncoding, &sourceURL, &d.SHA256, &created); err != nil {
			return nil, err
		}
		d.AssetID, d.MaintenanceID, d.SourceURL = asset.String, maintenance.String, sourceURL.String
		d.CreatedAt, _ = parseHomeTime(created)
		result = append(result, &d)
	}
	return result, rows.Err()
}

func (r *HomeCareRepository) DeleteDocument(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, "DELETE FROM home_documents WHERE id=?", id)
	if err != nil {
		return fmt.Errorf("sqlite: delete home document: %w", err)
	}
	return requireHomeRows(res, domainhome.ErrDocumentNotFound)
}

const homeMaintenanceSelect = `
	SELECT id,asset_id,title,description,kind,due_at,completed_at,provider,cost_eur,status,
		recurrence,chore_id,appointment_at,calendar_event_id,purchase_item,shopping_item_id,
		source_type,source_id,created_at,updated_at
	FROM home_maintenance
`

type homeScanner interface {
	Scan(dest ...any) error
}

func scanHomeAsset(row homeScanner) (*domainhome.Asset, error) {
	var a domainhome.Asset
	var category string
	var installed, purchased, warranty sql.NullString
	var active int
	var created, updated string
	err := row.Scan(
		&a.ID, &a.Name, &category, &a.Manufacturer, &a.Model, &a.SerialNumber, &a.Location,
		&a.AreaID, &a.DeviceID, &a.Installer, &installed, &purchased, &warranty,
		&a.ExpectedLifeYears, &a.Notes, &active, &created, &updated,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domainhome.ErrAssetNotFound
		}
		return nil, fmt.Errorf("sqlite: scan home asset: %w", err)
	}
	a.Category = domainhome.AssetCategory(category)
	a.Active = active == 1
	a.InstalledAt = parseNullableHomeTime(installed)
	a.PurchasedAt = parseNullableHomeTime(purchased)
	a.WarrantyUntil = parseNullableHomeTime(warranty)
	a.CreatedAt, _ = parseHomeTime(created)
	a.UpdatedAt, _ = parseHomeTime(updated)
	return &a, nil
}

func scanHomeMaintenance(row homeScanner) (*domainhome.MaintenanceRecord, error) {
	var m domainhome.MaintenanceRecord
	var assetID, due, completed, appointment sql.NullString
	var status, recurrence string
	var created, updated string
	err := row.Scan(
		&m.ID, &assetID, &m.Title, &m.Description, &m.Kind, &due, &completed,
		&m.Provider, &m.CostEUR, &status, &recurrence, &m.ChoreID, &appointment,
		&m.CalendarEventID, &m.PurchaseItem, &m.ShoppingItemID, &m.SourceType, &m.SourceID, &created, &updated,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domainhome.ErrMaintenanceNotFound
		}
		return nil, fmt.Errorf("sqlite: scan maintenance record: %w", err)
	}
	m.AssetID = assetID.String
	m.Status = domainhome.MaintenanceStatus(status)
	m.Recurrence = domainhome.MaintenanceRecurrence(recurrence)
	m.DueAt = parseNullableHomeTime(due)
	m.CompletedAt = parseNullableHomeTime(completed)
	m.AppointmentAt = parseNullableHomeTime(appointment)
	m.CreatedAt, _ = parseHomeTime(created)
	m.UpdatedAt, _ = parseHomeTime(updated)
	return &m, nil
}

func nullableHomeTime(value *time.Time) any {
	if value == nil || value.IsZero() {
		return nil
	}
	return value.UTC().Format(time.RFC3339Nano)
}

func nullableHomeString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func parseNullableHomeTime(value sql.NullString) *time.Time {
	if !value.Valid || value.String == "" {
		return nil
	}
	parsed, err := parseHomeTime(value.String)
	if err != nil {
		return nil
	}
	return &parsed
}

func parseHomeTime(value string) (time.Time, error) {
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05"} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed, nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid stored timestamp %q", value)
}

func requireHomeRows(result sql.Result, notFound error) error {
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return notFound
	}
	return nil
}
