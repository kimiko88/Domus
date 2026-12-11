package medicine

import (
	"context"
	"fmt"
	"strings"
	"time"

	domain "github.com/domus-hub/domus/internal/domain/medicine"
	"github.com/domus-hub/domus/internal/domain/user"
)

type RegimenService struct {
	repo domain.RegimenRepository
	medicines domain.Repository
	users user.UserRepository
}

func NewRegimenService(repo domain.RegimenRepository, medicines domain.Repository, users user.UserRepository) *RegimenService {
	return &RegimenService{repo: repo, medicines: medicines, users: users}
}

type CreateRegimenRequest struct {
	MedicineID string `json:"medicine_id"`
	PatientUserID string `json:"patient_user_id"`
	StartsOn string `json:"starts_on"`
	EndsOn string `json:"ends_on,omitempty"`
	DoseAmount float64 `json:"dose_amount"`
	DoseUnit domain.Unit `json:"dose_unit"`
	Schedule domain.RegimenSchedule `json:"schedule"`
	Notes string `json:"notes,omitempty"`
	DeliveryScope domain.DeliveryScope `json:"delivery_scope"`
	Timezone string `json:"timezone"`
}

func (s *RegimenService) CreateRegimen(ctx context.Context, createdBy string, req CreateRegimenRequest) (*domain.Regimen, error) {
	if s.repo == nil || s.medicines == nil || s.users == nil || strings.TrimSpace(createdBy) == "" {
		return nil, domain.ErrInvalidRegimen
	}
	med, err := s.medicines.GetByID(ctx, strings.TrimSpace(req.MedicineID))
	if err != nil {
		return nil, err
	}
	patient, err := s.users.GetByID(ctx, strings.TrimSpace(req.PatientUserID))
	if err != nil || patient == nil || !patient.Enabled || patient.IsGuest || patient.IsGuestExpired() {
		return nil, domain.ErrInvalidRegimen
	}
	starts := strings.TrimSpace(req.StartsOn)
	if _, err := time.Parse("2006-01-02", starts); err != nil {
		return nil, domain.ErrInvalidRegimen
	}
	var ends *string
	if strings.TrimSpace(req.EndsOn) != "" {
		end := strings.TrimSpace(req.EndsOn)
		if _, err := time.Parse("2006-01-02", end); err != nil || end < starts {
			return nil, domain.ErrInvalidRegimen
		}
		ends = &end
	}
	if req.DoseAmount <= 0 || req.DoseAmount > 100000 || (req.DoseUnit != "" && req.DoseUnit != med.Unit) {
		return nil, domain.ErrInvalidRegimen
	}
	if req.DoseUnit == "" {
		req.DoseUnit = med.Unit
	}
	if req.DeliveryScope != domain.DeliveryScopePatient && req.DeliveryScope != domain.DeliveryScopeHousehold {
		return nil, domain.ErrInvalidRegimen
	}
	if len(req.Schedule.Times) == 0 || len(req.Schedule.Times) > 24 {
		return nil, domain.ErrInvalidRegimen
	}
	seenTimes := make(map[string]bool)
	for _, raw := range req.Schedule.Times {
		value := strings.TrimSpace(raw)
		parsed, parseErr := time.Parse("15:04", value)
		if parseErr != nil || parsed.Format("15:04") != value || seenTimes[value] {
			return nil, domain.ErrInvalidRegimen
		}
		seenTimes[value] = true
	}
	seenDays := make(map[int]bool)
	for _, day := range req.Schedule.Weekdays {
		if day < 1 || day > 7 || seenDays[day] {
			return nil, domain.ErrInvalidRegimen
		}
		seenDays[day] = true
	}
	zone := strings.TrimSpace(req.Timezone)
	if zone == "" {
		zone = "UTC"
	}
	if _, err := time.LoadLocation(zone); err != nil {
		return nil, domain.ErrInvalidRegimen
	}
	if len(req.Notes) > 4000 {
		return nil, domain.ErrInvalidRegimen
	}

	item := &domain.Regimen{
		MedicineID: med.ID,
		PatientUserID: patient.ID,
		CreatedByUserID: createdBy,
		StartsOn: starts,
		EndsOn: ends,
		DoseAmount: req.DoseAmount,
		DoseUnit: req.DoseUnit,
		Schedule: domain.RegimenSchedule{Times: req.Schedule.Times, Weekdays: req.Schedule.Weekdays},
		Notes: strings.TrimSpace(req.Notes),
		DeliveryScope: req.DeliveryScope,
		Timezone: zone,
		Active: true,
	}
	if err := s.repo.CreateRegimen(ctx, item); err != nil {
		return nil, fmt.Errorf("medicine regimen: create: %w", err)
	}
	return s.repo.GetRegimen(ctx, item.ID)
}

func (s *RegimenService) ListRegimens(ctx context.Context) ([]*domain.Regimen, error) {
	return s.repo.ListRegimens(ctx)
}

func (s *RegimenService) GetRegimen(ctx context.Context, id string) (*domain.Regimen, error) {
	return s.repo.GetRegimen(ctx, id)
}

func (s *RegimenService) SetRegimenActive(ctx context.Context, id string, active bool) error {
	return s.repo.SetRegimenActive(ctx, id, active)
}

func (s *RegimenService) DeleteRegimen(ctx context.Context, id string) error {
	return s.repo.DeleteRegimen(ctx, id)
}

func (s *RegimenService) ListIntakes(ctx context.Context, limit int) ([]*domain.Intake, error) {
	if limit <= 0 { limit = 100 }
	if limit > 500 { limit = 500 }
	return s.repo.ListIntakes(ctx, limit)
}

func (s *RegimenService) GetIntake(ctx context.Context, id string) (*domain.Intake, error) {
	return s.repo.GetIntake(ctx, id)
}

func (s *RegimenService) ConfirmIntake(ctx context.Context, id, actorUserID string, status domain.IntakeStatus, notes string) (*domain.Intake, error) {
	if status != domain.IntakeTaken && status != domain.IntakeNotTaken {
		return nil, domain.ErrInvalidRegimen
	}
	if len(notes) > 4000 {
		return nil, domain.ErrInvalidRegimen
	}
	return s.repo.ConfirmIntake(ctx, id, actorUserID, status, strings.TrimSpace(notes))
}
