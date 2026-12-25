// Package homecare defines household asset, maintenance and document records.
package homecare

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"
)

const MaxDocumentSize = 12 << 20 // 12 MiB; keeps uploads bounded on Raspberry Pi storage.

var (
	ErrAssetNotFound             = errors.New("homecare: asset not found")
	ErrMaintenanceNotFound       = errors.New("homecare: maintenance record not found")
	ErrDocumentNotFound          = errors.New("homecare: document not found")
	ErrMaintenanceTaskAlreadySet = errors.New("homecare: maintenance record already has a linked chore")
	ErrAppointmentAlreadyLinked = errors.New("homecare: maintenance record already has a calendar appointment")
	ErrShoppingItemAlreadyLinked = errors.New("homecare: maintenance record already has a shopping item")
	ErrInvalidAsset              = errors.New("homecare: asset name and a supported category are required")
	ErrInvalidMaintenance        = errors.New("homecare: maintenance title, status and valid recurrence are required")
	ErrInvalidDocument           = errors.New("homecare: document metadata is invalid")
	ErrDocumentIntegrity          = errors.New("homecare: document checksum verification failed")
)

type AssetCategory string

const (
	CategoryBoiler         AssetCategory = "boiler"
	CategoryAirConditioner AssetCategory = "air_conditioner"
	CategoryFilter         AssetCategory = "filter"
	CategoryAppliance      AssetCategory = "appliance"
	CategoryPhotovoltaic   AssetCategory = "photovoltaic"
	CategoryElectrical     AssetCategory = "electrical"
	CategoryPlumbing       AssetCategory = "plumbing"
	CategorySafety         AssetCategory = "safety"
	CategoryProduct        AssetCategory = "product"
	CategoryOther          AssetCategory = "other"
)

var validAssetCategories = map[AssetCategory]struct{}{
	CategoryBoiler: {}, CategoryAirConditioner: {}, CategoryFilter: {},
	CategoryAppliance: {}, CategoryPhotovoltaic: {}, CategoryElectrical: {},
	CategoryPlumbing: {}, CategorySafety: {}, CategoryProduct: {}, CategoryOther: {},
}

// Asset is an installed system or maintainable household appliance.
type Asset struct {
	ID               string        `json:"id"`
	Name             string        `json:"name"`
	Category         AssetCategory `json:"category"`
	Manufacturer     string        `json:"manufacturer,omitempty"`
	Model            string        `json:"model,omitempty"`
	SerialNumber     string        `json:"serial_number,omitempty"`
	Location         string        `json:"location,omitempty"`
	AreaID           string        `json:"area_id,omitempty"`
	DeviceID         string        `json:"device_id,omitempty"`
	Installer        string        `json:"installer,omitempty"`
	InstalledAt      *time.Time    `json:"installed_at,omitempty"`
	PurchasedAt      *time.Time    `json:"purchased_at,omitempty"`
	WarrantyUntil    *time.Time    `json:"warranty_until,omitempty"`
	ExpectedLifeYears int          `json:"expected_life_years,omitempty"`
	Notes            string        `json:"notes,omitempty"`
	Active            bool          `json:"active"`
	CreatedAt         time.Time     `json:"created_at"`
	UpdatedAt         time.Time     `json:"updated_at"`
}

func (a *Asset) Validate() error {
	a.Name = strings.TrimSpace(a.Name)
	a.Category = AssetCategory(strings.ToLower(strings.TrimSpace(string(a.Category))))
	if a.Name == "" || len(a.Name) > 150 {
		return ErrInvalidAsset
	}
	if _, ok := validAssetCategories[a.Category]; !ok {
		return ErrInvalidAsset
	}
	if a.ExpectedLifeYears < 0 || a.ExpectedLifeYears > 100 {
		return ErrInvalidAsset
	}
	a.Manufacturer = strings.TrimSpace(a.Manufacturer)
	a.Model = strings.TrimSpace(a.Model)
	a.SerialNumber = strings.TrimSpace(a.SerialNumber)
	a.Location = strings.TrimSpace(a.Location)
	a.AreaID = strings.TrimSpace(a.AreaID)
	a.DeviceID = strings.TrimSpace(a.DeviceID)
	a.Installer = strings.TrimSpace(a.Installer)
	return nil
}

type MaintenanceStatus string

const (
	MaintenancePlanned   MaintenanceStatus = "planned"
	MaintenanceCompleted MaintenanceStatus = "completed"
	MaintenanceCancelled MaintenanceStatus = "cancelled"
)

type MaintenanceRecurrence string

const (
	RecurrenceNone    MaintenanceRecurrence = "none"
	RecurrenceDaily   MaintenanceRecurrence = "daily"
	RecurrenceWeekly  MaintenanceRecurrence = "weekly"
	RecurrenceMonthly MaintenanceRecurrence = "monthly"
	RecurrenceYearly  MaintenanceRecurrence = "yearly"
)

// MaintenanceRecord stores planned service and performed maintenance. ChoreID links
// an intervention to the existing household chore/reminder workflow.
type MaintenanceRecord struct {
	ID          string               `json:"id"`
	AssetID     string               `json:"asset_id,omitempty"`
	Title       string               `json:"title"`
	Description string               `json:"description,omitempty"`
	Kind        string               `json:"kind,omitempty"`
	DueAt       *time.Time           `json:"due_at,omitempty"`
	CompletedAt *time.Time           `json:"completed_at,omitempty"`
	Provider    string               `json:"provider,omitempty"`
	CostEUR     float64              `json:"cost_eur"`
	Status      MaintenanceStatus    `json:"status"`
	Recurrence  MaintenanceRecurrence `json:"recurrence"`
	ChoreID     string               `json:"chore_id,omitempty"`
	AppointmentAt *time.Time         `json:"appointment_at,omitempty"`
	CalendarEventID string            `json:"calendar_event_id,omitempty"`
	PurchaseItem string               `json:"purchase_item,omitempty"`
	ShoppingItemID string             `json:"shopping_item_id,omitempty"`
	SourceType  string               `json:"source_type,omitempty"`
	SourceID    string               `json:"source_id,omitempty"`
	CreatedAt   time.Time            `json:"created_at"`
	UpdatedAt   time.Time            `json:"updated_at"`
}

func (m *MaintenanceRecord) Validate() error {
	m.Title = strings.TrimSpace(m.Title)
	m.Kind = strings.TrimSpace(m.Kind)
	m.Provider = strings.TrimSpace(m.Provider)
	m.AssetID = strings.TrimSpace(m.AssetID)
	if m.Title == "" || len(m.Title) > 150 || len(m.PurchaseItem) > 150 || math.IsNaN(m.CostEUR) || math.IsInf(m.CostEUR, 0) || m.CostEUR < 0 {
		return ErrInvalidMaintenance
	}
	if m.Status == "" {
		m.Status = MaintenancePlanned
	}
	switch m.Status {
	case MaintenancePlanned, MaintenanceCompleted, MaintenanceCancelled:
	default:
		return ErrInvalidMaintenance
	}
	if m.Recurrence == "" {
		m.Recurrence = RecurrenceNone
	}
	switch m.Recurrence {
	case RecurrenceNone, RecurrenceDaily, RecurrenceWeekly, RecurrenceMonthly, RecurrenceYearly:
	default:
		return ErrInvalidMaintenance
	}
	if m.Status == MaintenanceCompleted && m.CompletedAt == nil {
		now := time.Now().UTC()
		m.CompletedAt = &now
	}
	return nil
}

// Document stores both searchable metadata and its bounded binary payload in SQLite.
// Content is deliberately omitted from JSON responses and is only returned by download.
type Document struct {
	ID              string    `json:"id"`
	AssetID         string    `json:"asset_id,omitempty"`
	MaintenanceID   string    `json:"maintenance_id,omitempty"`
	Title           string    `json:"title"`
	Category        string    `json:"category"`
	Filename        string    `json:"filename"`
	ContentType     string    `json:"content_type"`
	SizeBytes       int64     `json:"size_bytes"`
	StoredSizeBytes int64     `json:"stored_size_bytes"`
	ContentEncoding string    `json:"content_encoding,omitempty"`
	SourceURL       string    `json:"source_url,omitempty"`
	SHA256          string    `json:"sha256"`
	Content         []byte    `json:"-"`
	CreatedAt       time.Time `json:"created_at"`
}

func (d *Document) Validate() error {
	d.Title = strings.TrimSpace(d.Title)
	d.Category = strings.ToLower(strings.TrimSpace(d.Category))
	d.Filename = strings.TrimSpace(d.Filename)
	switch d.Category {
	case "manual", "invoice", "warranty", "certificate", "installation", "other":
	default:
		return ErrInvalidDocument
	}
	if d.Title == "" || len(d.Title) > 180 || d.Filename == "" ||
		d.SizeBytes <= 0 || d.SizeBytes > MaxDocumentSize || d.ContentType == "" || len(d.SHA256) != 64 {
		return ErrInvalidDocument
	}
	if len(d.Content) > 0 && int64(len(d.Content)) != d.SizeBytes {
		return ErrInvalidDocument
	}
	return nil
}

// Repository defines persistence for home assets, maintenance records and documents.
type Repository interface {
	CreateAsset(context.Context, *Asset) error
	GetAsset(context.Context, string) (*Asset, error)
	ListAssets(context.Context, string) ([]*Asset, error)
	UpdateAsset(context.Context, *Asset) error
	DeleteAsset(context.Context, string) error

	CreateMaintenance(context.Context, *MaintenanceRecord) error
	GetMaintenance(context.Context, string) (*MaintenanceRecord, error)
	GetMaintenanceBySource(context.Context, string, string) (*MaintenanceRecord, error)
	ListMaintenance(context.Context, string, string) ([]*MaintenanceRecord, error)
	UpdateMaintenance(context.Context, *MaintenanceRecord) error
	DeleteMaintenance(context.Context, string) error
	SetMaintenanceTask(context.Context, string, string) error
	SetMaintenanceCalendarEvent(context.Context, string, string) error
	SetMaintenanceShoppingItem(context.Context, string, string) error

	CreateDocument(context.Context, *Document) error
	UpdateDocument(context.Context, *Document) error
	GetDocument(context.Context, string) (*Document, error)
	ListDocuments(context.Context, string, string) ([]*Document, error)
	DeleteDocument(context.Context, string) error
}
