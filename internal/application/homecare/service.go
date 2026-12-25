// Package homecare coordinates household asset, maintenance and document use cases.
package homecare

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	domainhome "github.com/domus-hub/domus/internal/domain/homecare"
	domainchore "github.com/domus-hub/domus/internal/domain/chore"
	"github.com/google/uuid"
	domaincalendar "github.com/domus-hub/domus/internal/domain/calendar"
	domainshopping "github.com/domus-hub/domus/internal/domain/shopping"
)

var (
	ErrTaskServiceUnavailable = errors.New("homecare: chore service is unavailable")
	ErrMaintenanceHasNoDueDate = errors.New("homecare: a due date is required before creating a chore")
	ErrCalendarServiceUnavailable = errors.New("homecare: calendar service is unavailable")
	ErrShoppingServiceUnavailable = errors.New("homecare: shopping service is unavailable")
	ErrAppointmentDateRequired = errors.New("homecare: an appointment date is required")
	ErrPurchaseItemRequired = errors.New("homecare: an item to buy must be specified")
)

type Repository interface {
	domainhome.Repository
}

type ChoreCreator interface {
	CreateTask(context.Context, *domainchore.Chore) error
}

type CalendarEventCreator interface {
	CreateCalendarEvent(context.Context, string, string, time.Time, time.Time, string) (*domaincalendar.Event, error)
}

type ShoppingItemCreator interface {
	AddItem(context.Context, string, string, domainshopping.Category, string) (*domainshopping.Item, error)
}

type Service struct {
	linkMu   sync.Mutex
	repo     Repository
	chores   ChoreCreator
	calendar CalendarEventCreator
	shopping ShoppingItemCreator
}

func NewService(repo Repository, chores ChoreCreator) *Service {
	return &Service{repo: repo, chores: chores}
}

func (s *Service) WithCalendar(calendar CalendarEventCreator) *Service {
	s.calendar = calendar
	return s
}

func (s *Service) WithShopping(shopping ShoppingItemCreator) *Service {
	s.shopping = shopping
	return s
}


func (s *Service) ListAssets(ctx context.Context, category string) ([]*domainhome.Asset, error) {
	return s.repo.ListAssets(ctx, category)
}

func (s *Service) CreateAsset(ctx context.Context, asset *domainhome.Asset) error {
	if asset == nil {
		return domainhome.ErrInvalidAsset
	}
	if err := asset.Validate(); err != nil {
		return err
	}
	if asset.ID == "" {
		asset.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	if asset.CreatedAt.IsZero() {
		asset.CreatedAt = now
		// New assets are active unless the caller explicitly supplies an inactive
		// record through an update operation.
	}
	asset.Active = true
	asset.UpdatedAt = now
	return s.repo.CreateAsset(ctx, asset)
}

func (s *Service) UpdateAsset(ctx context.Context, asset *domainhome.Asset) error {
	if asset == nil || strings.TrimSpace(asset.ID) == "" {
		return domainhome.ErrInvalidAsset
	}
	current, err := s.repo.GetAsset(ctx, asset.ID)
	if err != nil {
		return err
	}
	if err := asset.Validate(); err != nil {
		return err
	}
	asset.CreatedAt = current.CreatedAt
	asset.UpdatedAt = time.Now().UTC()
	return s.repo.UpdateAsset(ctx, asset)
}

func (s *Service) DeleteAsset(ctx context.Context, id string) error {
	return s.repo.DeleteAsset(ctx, id)
}

func (s *Service) GetAsset(ctx context.Context, id string) (*domainhome.Asset, error) {
	return s.repo.GetAsset(ctx, id)
}

func (s *Service) ListMaintenance(ctx context.Context, assetID, status string) ([]*domainhome.MaintenanceRecord, error) {
	return s.repo.ListMaintenance(ctx, assetID, status)
}

func (s *Service) CreateMaintenance(ctx context.Context, record *domainhome.MaintenanceRecord) error {
	if record == nil {
		return domainhome.ErrInvalidMaintenance
	}
	if err := record.Validate(); err != nil {
		return err
	}
	if record.AssetID != "" {
		if _, err := s.repo.GetAsset(ctx, record.AssetID); err != nil {
			return err
		}
	}
	if record.ID == "" {
		record.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	if record.CreatedAt.IsZero() {
		record.CreatedAt = now
	}
	record.UpdatedAt = now
	return s.repo.CreateMaintenance(ctx, record)
}

func (s *Service) UpdateMaintenance(ctx context.Context, record *domainhome.MaintenanceRecord) error {
	if record == nil || strings.TrimSpace(record.ID) == "" {
		return domainhome.ErrInvalidMaintenance
	}
	current, err := s.repo.GetMaintenance(ctx, record.ID)
	if err != nil {
		return err
	}
	if err := record.Validate(); err != nil {
		return err
	}
	if record.AssetID != "" {
		if _, err := s.repo.GetAsset(ctx, record.AssetID); err != nil {
			return err
		}
	}
	record.CreatedAt = current.CreatedAt
	record.ChoreID = current.ChoreID
	record.CalendarEventID = current.CalendarEventID
	record.ShoppingItemID = current.ShoppingItemID
	record.SourceType = current.SourceType
	record.SourceID = current.SourceID
	record.UpdatedAt = time.Now().UTC()
	return s.repo.UpdateMaintenance(ctx, record)
}

func (s *Service) DeleteMaintenance(ctx context.Context, id string) error {
	return s.repo.DeleteMaintenance(ctx, id)
}

func (s *Service) GetMaintenance(ctx context.Context, id string) (*domainhome.MaintenanceRecord, error) {
	return s.repo.GetMaintenance(ctx, id)
}

func (s *Service) CreateDocument(ctx context.Context, document *domainhome.Document) error {
	if document == nil {
		return domainhome.ErrInvalidDocument
	}
	if err := document.Validate(); err != nil {
		return err
	}
	if document.AssetID != "" {
		if _, err := s.repo.GetAsset(ctx, document.AssetID); err != nil {
			return err
		}
	}
	if document.MaintenanceID != "" {
		if _, err := s.repo.GetMaintenance(ctx, document.MaintenanceID); err != nil {
			return err
		}
	}
	if len(document.Content) == 0 || int64(len(document.Content)) != document.SizeBytes {
		return domainhome.ErrInvalidDocument
	}
	sum := sha256.Sum256(document.Content)
	if !strings.EqualFold(document.SHA256, hex.EncodeToString(sum[:])) {
		return domainhome.ErrInvalidDocument
	}
	if document.ID == "" {
		document.ID = uuid.NewString()
	}
	if document.CreatedAt.IsZero() {
		document.CreatedAt = time.Now().UTC()
	}
	return s.repo.CreateDocument(ctx, document)
}

// UpdateDocument changes the association or metadata of an existing document.
 // When Content is omitted, the current verified bytes and source are retained.
func (s *Service) UpdateDocument(ctx context.Context, document *domainhome.Document) error {
	if document == nil || strings.TrimSpace(document.ID) == "" {
		return domainhome.ErrInvalidDocument
	}
	current, err := s.repo.GetDocument(ctx, document.ID)
	if err != nil {
		return err
	}
	if len(document.Content) == 0 {
		document.Content = current.Content
		document.SizeBytes = current.SizeBytes
		document.ContentType = current.ContentType
		document.Filename = current.Filename
		document.SHA256 = current.SHA256
		document.SourceURL = current.SourceURL
	} else {
		if int64(len(document.Content)) != document.SizeBytes || document.SizeBytes <= 0 ||
			document.SizeBytes > domainhome.MaxDocumentSize {
			return domainhome.ErrInvalidDocument
		}
		sum := sha256.Sum256(document.Content)
		if !strings.EqualFold(document.SHA256, hex.EncodeToString(sum[:])) {
			return domainhome.ErrInvalidDocument
		}
		// A manually replaced file no longer comes from the previous source URL.
		document.SourceURL = ""
	}
	if err := document.Validate(); err != nil {
		return err
	}
	if document.AssetID != "" {
		if _, err := s.repo.GetAsset(ctx, document.AssetID); err != nil {
			return err
		}
	}
	if document.MaintenanceID != "" {
		if _, err := s.repo.GetMaintenance(ctx, document.MaintenanceID); err != nil {
			return err
		}
	}
	document.CreatedAt = current.CreatedAt
	return s.repo.UpdateDocument(ctx, document)
}

func (s *Service) ListDocuments(ctx context.Context, assetID, maintenanceID string) ([]*domainhome.Document, error) {
	return s.repo.ListDocuments(ctx, assetID, maintenanceID)
}

func (s *Service) GetDocument(ctx context.Context, id string) (*domainhome.Document, error) {
	document, err := s.repo.GetDocument(ctx, id)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(document.Content)
	if !strings.EqualFold(document.SHA256, hex.EncodeToString(sum[:])) {
		return nil, domainhome.ErrDocumentIntegrity
	}
	return document, nil
}

func (s *Service) DeleteDocument(ctx context.Context, id string) error {
	return s.repo.DeleteDocument(ctx, id)
}

type LinkedTask struct {
	TaskID  string `json:"task_id"`
	Created bool   `json:"created"`
}

type LinkedResource struct {
	ID      string `json:"id"`
	Created bool   `json:"created"`
}

// CreateAppointmentForMaintenance sends a scheduled service appointment to the
// existing Domus calendar. Repeated requests reuse the persisted calendar event.
func (s *Service) CreateAppointmentForMaintenance(ctx context.Context, maintenanceID string) (*LinkedResource, error) {
	s.linkMu.Lock()
	defer s.linkMu.Unlock()

	record, err := s.repo.GetMaintenance(ctx, maintenanceID)
	if err != nil {
		return nil, err
	}
	if record.CalendarEventID != "" {
		return &LinkedResource{ID: record.CalendarEventID, Created: false}, nil
	}
	if record.AppointmentAt == nil {
		return nil, ErrAppointmentDateRequired
	}
	if s.calendar == nil {
		return nil, ErrCalendarServiceUnavailable
	}

	location := ""
	summary := record.Title
	if record.AssetID != "" {
		if asset, assetErr := s.repo.GetAsset(ctx, record.AssetID); assetErr == nil && asset != nil {
			location = asset.Location
			summary = asset.Name + " · " + record.Title
		}
	}
	description := strings.TrimSpace(record.Description)
	if record.Provider != "" {
		if description != "" {
			description += "\n\n"
		}
		description += "Tecnico/fornitore: " + record.Provider
	}
	if description != "" {
		description += "\n\n"
	}
	description += "Intervento Domus: " + record.ID

	start := record.AppointmentAt.UTC()
	event, err := s.calendar.CreateCalendarEvent(ctx, summary, description, start, start.Add(time.Hour), location)
	if err != nil {
		return nil, fmt.Errorf("homecare: create calendar appointment: %w", err)
	}
	if event == nil || strings.TrimSpace(event.ID) == "" {
		return nil, errors.New("homecare: calendar service returned an empty event id")
	}
	if err := s.repo.SetMaintenanceCalendarEvent(ctx, record.ID, event.ID); err != nil {
		return nil, fmt.Errorf("homecare: link calendar appointment: %w", err)
	}
	return &LinkedResource{ID: event.ID, Created: true}, nil
}

// CreateShoppingItemForMaintenance transfers a declared required item into the
// existing shared shopping list and stores the link to make retries idempotent.
func (s *Service) CreateShoppingItemForMaintenance(ctx context.Context, maintenanceID string) (*LinkedResource, error) {
	s.linkMu.Lock()
	defer s.linkMu.Unlock()

	record, err := s.repo.GetMaintenance(ctx, maintenanceID)
	if err != nil {
		return nil, err
	}
	if record.ShoppingItemID != "" {
		return &LinkedResource{ID: record.ShoppingItemID, Created: false}, nil
	}
	purchaseItem := strings.TrimSpace(record.PurchaseItem)
	if purchaseItem == "" {
		return nil, ErrPurchaseItemRequired
	}
	if s.shopping == nil {
		return nil, ErrShoppingServiceUnavailable
	}
	item, err := s.shopping.AddItem(ctx, purchaseItem, "1", domainshopping.CategoryHome, "Domus")
	if err != nil {
		return nil, fmt.Errorf("homecare: add required item to shopping list: %w", err)
	}
	if item == nil || strings.TrimSpace(item.ID) == "" {
		return nil, errors.New("homecare: shopping service returned an empty item id")
	}
	if err := s.repo.SetMaintenanceShoppingItem(ctx, record.ID, item.ID); err != nil {
		return nil, fmt.Errorf("homecare: link shopping item: %w", err)
	}
	return &LinkedResource{ID: item.ID, Created: true}, nil
}

// CreateTaskForMaintenance links a maintenance deadline to Domus' existing
// chores/reminder system. The persisted chore_id makes repeated requests idempotent.
func (s *Service) CreateTaskForMaintenance(ctx context.Context, maintenanceID, assignedUserID string) (*LinkedTask, error) {
	s.linkMu.Lock()
	defer s.linkMu.Unlock()

	record, err := s.repo.GetMaintenance(ctx, maintenanceID)
	if err != nil {
		return nil, err
	}
	if record.ChoreID != "" {
		return &LinkedTask{TaskID: record.ChoreID, Created: false}, nil
	}
	if s.chores == nil {
		return nil, ErrTaskServiceUnavailable
	}
	if record.DueAt == nil {
		return nil, ErrMaintenanceHasNoDueDate
	}

	priority := domainchore.PriorityMedium
	if record.Kind == "critical_anomaly" || record.DueAt.Before(time.Now().UTC()) {
		priority = domainchore.PriorityUrgent
	}
	recurrence := domainchore.RecurrenceNone
	rule := ""
	switch record.Recurrence {
	case domainhome.RecurrenceDaily:
		recurrence = domainchore.RecurrenceDaily
	case domainhome.RecurrenceWeekly:
		recurrence = domainchore.RecurrenceWeekly
	case domainhome.RecurrenceMonthly:
		recurrence = domainchore.RecurrenceMonthly
	case domainhome.RecurrenceYearly:
		recurrence = domainchore.RecurrenceMonthly
		rule = "INTERVAL=12"
	}

	description := strings.TrimSpace(record.Description)
	if description != "" {
		description += "\n\n"
	}
	description += fmt.Sprintf("Intervento manutentivo Domus. Riferimento: %s", record.ID)

	chore := &domainchore.Chore{
		ID:             uuid.NewString(),
		Title:          record.Title,
		Description:    description,
		AreaID:         "",
		AssignedUserID: strings.TrimSpace(assignedUserID),
		Priority:       priority,
		DueDate:        record.DueAt,
		RecurrenceType: recurrence,
		RecurrenceRule: rule,
		Status:         domainchore.StatusPending,
	}
	if record.AssetID != "" {
		if asset, getErr := s.repo.GetAsset(ctx, record.AssetID); getErr == nil && asset != nil {
			chore.AreaID = asset.AreaID
		}
	}
	if err := s.chores.CreateTask(ctx, chore); err != nil {
		return nil, fmt.Errorf("homecare: create linked chore: %w", err)
	}
	if err := s.repo.SetMaintenanceTask(ctx, record.ID, chore.ID); err != nil {
		return nil, fmt.Errorf("homecare: persist maintenance/chore link: %w", err)
	}
	return &LinkedTask{TaskID: chore.ID, Created: true}, nil
}

// CreateTaskFromAnomaly creates one maintenance record per anomaly and links it
// to the shared chores system. The source uniqueness constraint prevents duplicate
// records when a client retries the request.
func (s *Service) CreateTaskFromAnomaly(ctx context.Context, sourceID, title, description, severity string) (*LinkedTask, error) {
	sourceID = strings.TrimSpace(sourceID)
	if sourceID == "" || strings.TrimSpace(title) == "" {
		return nil, domainhome.ErrInvalidMaintenance
	}
	record, err := s.repo.GetMaintenanceBySource(ctx, "anomaly", sourceID)
	if err != nil {
		if !errors.Is(err, domainhome.ErrMaintenanceNotFound) {
			return nil, err
		}
		now := time.Now().UTC()
		due := now.Add(24 * time.Hour)
		kind := "repair"
		if strings.EqualFold(severity, "critical") {
			kind = "critical_anomaly"
			due = now.Add(time.Hour)
		}
		record = &domainhome.MaintenanceRecord{
			Title:       "Verifica anomalia",
			Description: strings.TrimSpace(title) + "\n\n" + strings.TrimSpace(description),
			Kind:        kind,
			DueAt:       &due,
			Status:      domainhome.MaintenancePlanned,
			Recurrence:  domainhome.RecurrenceNone,
			SourceType:  "anomaly",
			SourceID:    sourceID,
		}
		if err := s.CreateMaintenance(ctx, record); err != nil {
			// A concurrent retry may have inserted the unique source record.
			existing, lookupErr := s.repo.GetMaintenanceBySource(ctx, "anomaly", sourceID)
			if lookupErr != nil {
				return nil, err
			}
			record = existing
		}
	}
	return s.CreateTaskForMaintenance(ctx, record.ID, "")
}
