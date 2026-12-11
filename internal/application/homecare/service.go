// Package homecare coordinates household asset, maintenance and document use cases.
package homecare

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	domainhome "github.com/domus-hub/domus/internal/domain/homecare"
	domainchore "github.com/domus-hub/domus/internal/domain/chore"
	"github.com/google/uuid"
)

var (
	ErrTaskServiceUnavailable = errors.New("homecare: chore service is unavailable")
	ErrMaintenanceHasNoDueDate = errors.New("homecare: a due date is required before creating a chore")
)

type Repository interface {
	domainhome.Repository
}

type ChoreCreator interface {
	CreateTask(context.Context, *domainchore.Chore) error
}

type Service struct {
	repo   Repository
	chores ChoreCreator
}

func NewService(repo Repository, chores ChoreCreator) *Service {
	return &Service{repo: repo, chores: chores}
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
	record.CreatedAt = current.CreatedAt
	record.ChoreID = current.ChoreID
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

// CreateTaskForMaintenance links a maintenance deadline to Domus' existing
// chores/reminder system. The persisted chore_id makes repeated requests idempotent.
func (s *Service) CreateTaskForMaintenance(ctx context.Context, maintenanceID, assignedUserID string) (*LinkedTask, error) {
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
			Title:       "Verifica anomalia: " + strings.TrimSpace(title),
			Description: strings.TrimSpace(description),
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
