// Package medicine provides application services and orchestrators for medicine cabinet management,
// PAO calculation, stock tracking, and smart expiration alarms.
package medicine

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/domus-hub/domus/internal/domain/events"
	domain "github.com/domus-hub/domus/internal/domain/medicine"
)

// Service coordinates medicine cabinet business use cases.
type Service struct {
	repo domain.Repository
	bus  events.Bus
}

// NewService creates a new medicine application service.
func NewService(repo domain.Repository, bus events.Bus) *Service {
	return &Service{
		repo: repo,
		bus:  bus,
	}
}

// CreateMedicineRequest payload for registering a medicine.
type CreateMedicineRequest struct {
	Name                 string          `json:"name"`
	ActiveIngredient     string          `json:"active_ingredient,omitempty"`
	Dosage               string          `json:"dosage,omitempty"`
	Form                 string          `json:"form,omitempty"`
	AIC                  string          `json:"aic,omitempty"`
	Barcode              string          `json:"barcode,omitempty"`
	LotNumber            string          `json:"lot_number,omitempty"`
	ExpirationDate       string          `json:"expiration_date"`
	PaoDays              int             `json:"pao_days"`
	PaoDaysExplicit      bool            `json:"pao_days_explicit,omitempty"`
	PackageGroupID       string          `json:"package_group_id,omitempty"`
	PackageNumber        int             `json:"package_number,omitempty"`
	PackageTotal         int             `json:"package_total,omitempty"`
	OpenedAt             *string         `json:"opened_at,omitempty"`
	Location             domain.Location `json:"location"`
	RequiresColdChain    bool            `json:"requires_cold_chain"`
	Quantity             float64         `json:"quantity"`
	Unit                 domain.Unit     `json:"unit"`
	MinThreshold         float64         `json:"min_threshold"`
	PrescriptionRequired bool            `json:"prescription_required"`
	Notes                string          `json:"notes,omitempty"`
}

// UpdateMedicineRequest payload for updating an existing item.
type UpdateMedicineRequest struct {
	Name                 string          `json:"name"`
	ActiveIngredient     string          `json:"active_ingredient,omitempty"`
	Dosage               string          `json:"dosage,omitempty"`
	Form                 string          `json:"form,omitempty"`
	AIC                  string          `json:"aic,omitempty"`
	Barcode              string          `json:"barcode,omitempty"`
	LotNumber            string          `json:"lot_number,omitempty"`
	ExpirationDate       string          `json:"expiration_date"`
	PaoDays              int             `json:"pao_days"`
	OpenedAt             *string         `json:"opened_at,omitempty"`
	Location             domain.Location `json:"location"`
	RequiresColdChain    bool            `json:"requires_cold_chain"`
	Quantity             float64         `json:"quantity"`
	Unit                 domain.Unit     `json:"unit"`
	MinThreshold         float64         `json:"min_threshold"`
	PrescriptionRequired bool            `json:"prescription_required"`
	Notes                string          `json:"notes,omitempty"`
}

// CreateMedicineRequest payload for registering one bottle or package.
type CreateMedicineBatchRequest struct {
	Medicine     CreateMedicineRequest `json:"medicine"`
	PackageCount int                   `json:"package_count"`
}

func normalizeCreateRequest(req CreateMedicineRequest) CreateMedicineRequest {
	req.Name = strings.TrimSpace(req.Name)
	if req.OpenedAt != nil && strings.TrimSpace(*req.OpenedAt) == "" {
		req.OpenedAt = nil
	}
	return req
}

func (s *Service) enrichMedicineRequest(req CreateMedicineRequest) CreateMedicineRequest {
	if req.AIC == "" || req.ActiveIngredient != "" { return req }
	rec, found := domain.LookupByAIC(req.AIC)
	if !found { return req }
	if req.Name == "" { req.Name = rec.Name }
	req.ActiveIngredient = rec.ActiveIngredient
	if req.Dosage == "" { req.Dosage = rec.Dosage }
	if req.Form == "" { req.Form = rec.Form }
	if req.Unit == "" { req.Unit = rec.Unit }
	if req.Quantity <= 0 && rec.DefaultQuantity > 0 { req.Quantity = rec.DefaultQuantity }
	if rec.RequiresColdChain {
		req.RequiresColdChain = true
		if req.Location == "" || req.Location == domain.LocationBathroomCabinet { req.Location = domain.LocationFridge }
	}
	if rec.PrescriptionReq { req.PrescriptionRequired = true }
	return req
}

func (s *Service) resolvePAODays(ctx context.Context, req CreateMedicineRequest) (CreateMedicineRequest, error) {
	req = s.enrichMedicineRequest(req)
	if req.PaoDaysExplicit {
		return req, nil
	}
	if req.PaoDays > 0 {
		return req, nil
	}
	if defaults, ok := s.repo.(domain.PAODefaultRepository); ok {
		days, found, err := defaults.GetPAODays(ctx, domain.MedicineNameKey(req.Name))
		if err != nil { return req, fmt.Errorf("medicine service: load remembered PAO: %w", err) }
		if found {
			req.PaoDays = days
			return req, nil
		}
	}
	if req.AIC != "" {
		if rec, found := domain.LookupByAIC(req.AIC); found && rec.DefaultPaoDays > 0 {
			req.PaoDays = rec.DefaultPaoDays
		}
	}
	return req, nil
}

func medicineFromRequest(req CreateMedicineRequest) *domain.Medicine {
	return &domain.Medicine{
		Name:                 req.Name,
		ActiveIngredient:     req.ActiveIngredient,
		Dosage:               req.Dosage,
		Form:                 req.Form,
		AIC:                  req.AIC,
		Barcode:              req.Barcode,
		LotNumber:            req.LotNumber,
		PackageGroupID:       req.PackageGroupID,
		PackageNumber:        req.PackageNumber,
		PackageTotal:         req.PackageTotal,
		ExpirationDate:       req.ExpirationDate,
		PaoDays:              req.PaoDays,
		OpenedAt:             req.OpenedAt,
		Location:             req.Location,
		RequiresColdChain:    req.RequiresColdChain,
		Quantity:             req.Quantity,
		Unit:                 req.Unit,
		MinThreshold:         req.MinThreshold,
		PrescriptionRequired: req.PrescriptionRequired,
		Notes:                req.Notes,
	}
}

// CreateMedicine stores one medicine package. The opened date is deliberately
// left empty unless the caller supplied it.
func (s *Service) CreateMedicine(ctx context.Context, req CreateMedicineRequest) (*domain.Medicine, error) {
	items, err := s.CreateMedicineBatch(ctx, req, 1)
	if err != nil { return nil, err }
	return items[0], nil
}

// CreateMedicineBatch creates independent bottle/package records in one
// transaction when the repository supports atomic batch inserts.
func (s *Service) CreateMedicineBatch(ctx context.Context, req CreateMedicineRequest, packageCount int) ([]*domain.Medicine, error) {
	if packageCount < 1 || packageCount > 30 {
		return nil, fmt.Errorf("medicine: package count must be between 1 and 30")
	}
	req = normalizeCreateRequest(req)
	if req.OpenedAt != nil && *req.OpenedAt != "" {
		opened := domain.NormalizeDate(*req.OpenedAt)
		req.OpenedAt = &opened
	}
	var err error
	req, err = s.resolvePAODays(ctx, req)
	if err != nil { return nil, err }

	groupID := req.PackageGroupID
	if packageCount > 1 && groupID == "" { groupID = "medpkg_" + uuid.NewString() }
	items := make([]*domain.Medicine, 0, packageCount)
	for i := 1; i <= packageCount; i++ {
		itemReq := req
		itemReq.PackageGroupID = groupID
		itemReq.PackageNumber = i
		itemReq.PackageTotal = packageCount
		med := medicineFromRequest(itemReq)
		if err := med.Validate(); err != nil { return nil, err }
		items = append(items, med)
	}

	if batchRepo, ok := s.repo.(domain.BatchRepository); ok {
		if err := batchRepo.CreateMany(ctx, items); err != nil {
			return nil, fmt.Errorf("medicine service: failed to create package batch: %w", err)
		}
	} else {
		for _, med := range items {
			if err := s.repo.Create(ctx, med); err != nil {
				return nil, fmt.Errorf("medicine service: failed to create package: %w", err)
			}
		}
	}

	if req.PaoDaysExplicit || req.PaoDays > 0 {
		if defaults, ok := s.repo.(domain.PAODefaultRepository); ok {
			if err := defaults.SavePAODays(ctx, domain.MedicineNameKey(req.Name), req.Name, req.PaoDays); err != nil {
				return nil, fmt.Errorf("medicine service: PAO default could not be remembered: %w", err)
			}
		}
	}
	return items, nil
}

// GetPAODefault retrieves the remembered after-opening lifetime for a product name.
func (s *Service) GetPAODefault(ctx context.Context, name string) (int, bool, error) {
	repo, ok := s.repo.(domain.PAODefaultRepository)
	if !ok { return 0, false, nil }
	nameKey := domain.MedicineNameKey(name)
	if nameKey == "" { return 0, false, fmt.Errorf("medicine: name is required") }
	return repo.GetPAODays(ctx, nameKey)
}

// SavePAODefault remembers the PAO duration for the normalized product name.
func (s *Service) SavePAODefault(ctx context.Context, name string, days int) error {
	if days < 0 { return domain.ErrInvalidPaoDays }
	name = strings.TrimSpace(name)
	nameKey := domain.MedicineNameKey(name)
	if nameKey == "" { return domain.ErrInvalidMedicineName }
	repo, ok := s.repo.(domain.PAODefaultRepository)
	if !ok { return fmt.Errorf("medicine: PAO defaults are not supported by this repository") }
	return repo.SavePAODays(ctx, nameKey, name, days)
}

func (s *Service) UpdateMedicine(ctx context.Context, id string, req UpdateMedicineRequest) (*domain.Medicine, error) {
	med, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	med.Name = req.Name
	med.ActiveIngredient = req.ActiveIngredient
	med.Dosage = req.Dosage
	med.Form = req.Form
	med.AIC = req.AIC
	med.Barcode = req.Barcode
	med.LotNumber = req.LotNumber
	med.ExpirationDate = req.ExpirationDate
	med.PaoDays = req.PaoDays
	med.OpenedAt = req.OpenedAt
	med.Location = req.Location
	med.RequiresColdChain = req.RequiresColdChain
	med.Quantity = req.Quantity
	med.Unit = req.Unit
	med.MinThreshold = req.MinThreshold
	med.PrescriptionRequired = req.PrescriptionRequired
	med.Notes = req.Notes

	if err := med.Validate(); err != nil {
		return nil, err
	}

	if err := s.repo.Update(ctx, med); err != nil {
		return nil, err
	}
	if defaults, ok := s.repo.(domain.PAODefaultRepository); ok {
		if err := defaults.SavePAODays(ctx, domain.MedicineNameKey(med.Name), med.Name, med.PaoDays); err != nil {
			return med, fmt.Errorf("medicine: updated package but PAO default could not be remembered: %w", err)
		}
	}
	return med, nil
}

func (s *Service) DeleteMedicine(ctx context.Context, id string) error {
	return s.repo.Delete(ctx, id)
}

func (s *Service) GetMedicine(ctx context.Context, id string) (*domain.Medicine, error) {
	return s.repo.GetByID(ctx, id)
}

func (s *Service) ListMedicines(ctx context.Context, filter domain.Filter) ([]*domain.Medicine, error) {
	return s.repo.List(ctx, filter)
}

// ListMedicinesPage returns one bounded page and the full count of filtered rows.
func (s *Service) ListMedicinesPage(ctx context.Context, filter domain.Filter, limit, offset int) ([]*domain.Medicine, int, error) {
	if repo, ok := s.repo.(domain.PageRepository); ok {
		return repo.ListPage(ctx, filter, limit, offset)
	}
	items, err := s.repo.List(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	total := len(items)
	if limit <= 0 { limit = 25 }
	if offset < 0 { offset = 0 }
	if offset > total { offset = total }
	end := offset + limit
	if end > total { end = total }
	return items[offset:end], total, nil
}

// GetListStats returns aggregate dashboard counts without materializing inventory rows.
func (s *Service) GetListStats(ctx context.Context) (domain.Stats, error) {
	if repo, ok := s.repo.(domain.StatsRepository); ok {
		return repo.GetStats(ctx)
	}
	items, err := s.repo.List(ctx, domain.Filter{})
	if err != nil { return domain.Stats{}, err }
	now := time.Now().UTC()
	today := now.Format("2006-01-02")
	in30 := now.AddDate(0, 0, 30).Format("2006-01-02")
	stats := domain.Stats{Total: len(items)}
	for _, item := range items {
		expiry := item.CalculateEffectiveExpiration()
		if expiry < today { stats.Expired++ } else if expiry <= in30 { stats.Expiring++ }
		if item.RequiresColdChain { stats.ColdChain++ }
		if item.MinThreshold > 0 && item.Quantity <= item.MinThreshold { stats.LowStock++ }
	}
	return stats, nil
}

// OpenMedicine marks a medicine as opened on a specific date (or today), recalculating PAO expiration.
func (s *Service) OpenMedicine(ctx context.Context, id string, openedAt *time.Time) (*domain.Medicine, error) {
	med, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	var dStr string
	if openedAt != nil {
		dStr = openedAt.Format("2006-01-02")
	} else {
		dStr = time.Now().UTC().Format("2006-01-02")
	}
	med.OpenedAt = &dStr

	if err := med.Validate(); err != nil {
		return nil, err
	}

	if err := s.repo.Update(ctx, med); err != nil {
		return nil, err
	}
	return med, nil
}

// ConsumeDose decrements quantity of the medicine (e.g. 1 tablet, 5 ml).
func (s *Service) ConsumeDose(ctx context.Context, id string, amount float64) (*domain.Medicine, error) {
	if amount <= 0 {
		amount = 1.0
	}

	med, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	med.Quantity -= amount
	if med.Quantity < 0 {
		med.Quantity = 0
	}

	if err := med.Validate(); err != nil {
		return nil, err
	}

	if err := s.repo.Update(ctx, med); err != nil {
		return nil, err
	}
	return med, nil
}

// ParseCode parses a raw scanned Datamatrix GS1 or barcode string.
func (s *Service) ParseCode(code string) *domain.DatamatrixParseResult {
	res := domain.ParseDatamatrix(code)

	// Se abbiamo trovato l'AIC, possiamo completare subito i dati dal catalogo AIFA
	if res.AIC != "" {
		if rec, found := domain.LookupByAIC(res.AIC); found {
			if res.GTIN == "" {
				res.GTIN = rec.AIC
			}
		}
	}
	return res
}

// LookupAIFA searches or retrieves metadata from the local AIFA catalog.
func (s *Service) LookupAIFA(query string, aic string) []domain.AIFARecord {
	if aic != "" {
		if rec, found := domain.LookupByAIC(aic); found {
			return []domain.AIFARecord{*rec}
		}
	}
	return domain.SearchAIFA(query)
}

// GetAlerts returns critical notifications for medicines: expired, expiring soon, low stock, or fridge cold chain issues.
func (s *Service) GetAlerts(ctx context.Context, fridgeTemp *float64) ([]domain.MedicineAlert, error) {
	var candidates []*domain.Medicine
	if repo, ok := s.repo.(domain.PageRepository); ok {
		// The alert banner only displays a handful of messages. Bound candidate
		// rows so opening the medicines view never scans thousands into memory.
		var err error
		candidates, _, err = repo.ListPage(ctx, domain.Filter{}, 100, 0)
		if err != nil { return nil, err }
	} else {
		var err error
		candidates, err = s.repo.List(ctx, domain.Filter{})
		if err != nil { return nil, err }
	}
	now := time.Now().UTC()
	return domain.ComputeAlerts(candidates, now, fridgeTemp), nil
}
