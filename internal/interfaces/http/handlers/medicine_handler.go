package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	appMed "github.com/domus-hub/domus/internal/application/medicine"
	domainMed "github.com/domus-hub/domus/internal/domain/medicine"
	"github.com/domus-hub/domus/internal/domain/user"
	"github.com/domus-hub/domus/internal/interfaces/http/middleware"
	"github.com/go-chi/chi/v5"
)

type MedicineHandler struct {
	svc *appMed.Service
	therapies domainMed.TherapyRepository
	users user.UserRepository
}

func NewMedicineHandler(svc *appMed.Service) *MedicineHandler {
	return &MedicineHandler{svc: svc}
}

func (h *MedicineHandler) RegisterRoutes(r chi.Router) {
	r.Route("/medicines", func(mr chi.Router) {
		mr.Get("/", h.List)
		mr.Get("/summary", h.Summary)
		mr.Post("/", h.Create)
		mr.Get("/alerts", h.GetAlerts)
		mr.Post("/parse-code", h.ParseCode)
		mr.Get("/lookup", h.LookupAIFA)
		mr.Get("/pao-default", h.GetPAODefault)
		mr.Put("/pao-default", h.SavePAODefault)
		mr.Post("/batch", h.CreateBatch)
		if h.therapies != nil {
			mr.Route("/therapies", func(tr chi.Router) {
				tr.Get("/", h.ListTherapies)
				tr.Post("/", h.CreateTherapy)
				tr.Route("/{id}", func(ir chi.Router) {
					ir.Get("/", h.GetTherapy)
					ir.Put("/", h.UpdateTherapy)
					ir.Delete("/", h.DeleteTherapy)
					ir.Get("/intakes", h.ListTherapyIntakes)
					ir.Post("/intakes/{intakeID}/action", h.HandleTherapyIntakeAction)
				})
			})
		}

		mr.Route("/{id}", func(idR chi.Router) {
			idR.Get("/", h.Get)
			idR.Put("/", h.Update)
			idR.Delete("/", h.Delete)
			idR.Post("/open", h.Open)
			idR.Post("/consume", h.Consume)
		})
	})
}

func (h *MedicineHandler) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := domainMed.Filter{
		Location: domainMed.Location(q.Get("location")),
		Search:   q.Get("q"),
	}

	if status := q.Get("status"); status != "" {
		switch status {
		case "expired":
			val := true
			filter.IsExpired = &val
		case "expiring_7d":
			days := 7
			filter.ExpiringDays = &days
		case "expiring_30d":
			days := 30
			filter.ExpiringDays = &days
		case "cold_chain":
			val := true
			filter.ColdChain = &val
		case "low_stock":
			val := true
			filter.LowStock = &val
		default:
			writeError(w, http.StatusBadRequest, "INVALID_FILTER", "unknown medicine status filter")
			return
		}
	}

	page, paged, pageErr := parsePageRequest(q)
	if pageErr != nil {
		writePaginationError(w, pageErr)
		return
	}
	if paged {
		items, total, err := h.svc.ListMedicinesPage(r.Context(), filter, page.PageSize, page.Offset())
		if err != nil {
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
			return
		}
		if items == nil { items = []*domainMed.Medicine{} }
		writeJSON(w, http.StatusOK, page.Response(items, total))
		return
	}

	items, err := h.svc.ListMedicines(r.Context(), filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	if items == nil { items = []*domainMed.Medicine{} }
	writeJSON(w, http.StatusOK, items)
}

func (h *MedicineHandler) Summary(w http.ResponseWriter, r *http.Request) {
	stats, err := h.svc.GetListStats(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (h *MedicineHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req appMed.CreateMedicineRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}

	med, err := h.svc.CreateMedicine(r.Context(), req)
	if err != nil {
		if errors.Is(err, domainMed.ErrInvalidMedicineName) ||
			errors.Is(err, domainMed.ErrInvalidExpiration) ||
			errors.Is(err, domainMed.ErrInvalidQuantity) ||
			errors.Is(err, domainMed.ErrInvalidPaoDays) ||
			errors.Is(err, domainMed.ErrInvalidOpenedAt) ||
			errors.Is(err, domainMed.ErrInvalidPackageNumber) ||
			errors.Is(err, domainMed.ErrInvalidThreshold) {
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, med)
}

func (h *MedicineHandler) Get(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	med, err := h.svc.GetMedicine(r.Context(), id)
	if err != nil {
		if errors.Is(err, domainMed.ErrMedicineNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "medicine not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, med)
}

func (h *MedicineHandler) Update(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req appMed.UpdateMedicineRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}

	med, err := h.svc.UpdateMedicine(r.Context(), id, req)
	if err != nil {
		if errors.Is(err, domainMed.ErrMedicineNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "medicine not found")
			return
		}
		if errors.Is(err, domainMed.ErrInvalidMedicineName) ||
			errors.Is(err, domainMed.ErrInvalidExpiration) ||
			errors.Is(err, domainMed.ErrInvalidQuantity) ||
			errors.Is(err, domainMed.ErrInvalidPaoDays) ||
			errors.Is(err, domainMed.ErrInvalidOpenedAt) ||
			errors.Is(err, domainMed.ErrInvalidPackageNumber) ||
			errors.Is(err, domainMed.ErrInvalidThreshold) {
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, med)
}

func (h *MedicineHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.svc.DeleteMedicine(r.Context(), id); err != nil {
		if errors.Is(err, domainMed.ErrMedicineNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "medicine not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"deleted": id})
}

func (h *MedicineHandler) Open(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		OpenedAt *string `json:"opened_at,omitempty"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	var openedTime *time.Time
	if req.OpenedAt != nil && *req.OpenedAt != "" {
		t, err := time.Parse("2006-01-02", *req.OpenedAt)
		if err != nil {
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "opened_at must use YYYY-MM-DD")
			return
		}
		openedTime = &t
	}

	med, err := h.svc.OpenMedicine(r.Context(), id, openedTime)
	if err != nil {
		if errors.Is(err, domainMed.ErrMedicineNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "medicine not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, med)
}

func (h *MedicineHandler) Consume(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		Amount float64 `json:"amount"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.Amount <= 0 {
		req.Amount = 1.0
	}

	med, err := h.svc.ConsumeDose(r.Context(), id, req.Amount)
	if err != nil {
		if errors.Is(err, domainMed.ErrMedicineNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "medicine not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, med)
}

func (h *MedicineHandler) GetAlerts(w http.ResponseWriter, r *http.Request) {
	var fridgeTemp *float64
	if tempStr := r.URL.Query().Get("fridge_temp"); tempStr != "" {
		if t, err := strconv.ParseFloat(tempStr, 64); err == nil {
			fridgeTemp = &t
		}
	}

	alerts, err := h.svc.GetAlerts(r.Context(), fridgeTemp)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, alerts)
}

func (h *MedicineHandler) ParseCode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	if req.Code == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "code cannot be empty")
		return
	}

	result := h.svc.ParseCode(req.Code)
	writeJSON(w, http.StatusOK, result)
}

func (h *MedicineHandler) LookupAIFA(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query().Get("q")
	aic := r.URL.Query().Get("aic")

	results := h.svc.LookupAIFA(query, aic)
	writeJSON(w, http.StatusOK, results)
}


// GetPAODefault returns the remembered after-opening lifetime for a product name.
func (h *MedicineHandler) GetPAODefault(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if strings.TrimSpace(name) == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "medicine name is required")
		return
	}
	days, found, err := h.svc.GetPAODefault(r.Context(), name)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "PAO_DEFAULT_READ_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name": name, "pao_days": days, "found": found,
	})
}

// SavePAODefault stores a PAO value for future packages with the same normalized name.
func (h *MedicineHandler) SavePAODefault(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name    string `json:"name"`
		PaoDays int    `json:"pao_days"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "invalid PAO default payload")
		return
	}
	if strings.TrimSpace(req.Name) == "" || req.PaoDays < 0 {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "medicine name is required and pao_days cannot be negative")
		return
	}
	if err := h.svc.SavePAODefault(r.Context(), req.Name, req.PaoDays); err != nil {
		writeError(w, http.StatusInternalServerError, "PAO_DEFAULT_SAVE_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name": req.Name, "pao_days": req.PaoDays, "saved": true,
	})
}

// CreateBatch registers multiple independent packages of the same product.
func (h *MedicineHandler) CreateBatch(w http.ResponseWriter, r *http.Request) {
	var req appMed.CreateMedicineBatchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "invalid medicine package batch")
		return
	}
	if req.PackageCount < 1 || req.PackageCount > 30 {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "package_count must be between 1 and 30")
		return
	}
	items, err := h.svc.CreateMedicineBatch(r.Context(), req.Medicine, req.PackageCount)
	if err != nil {
		if errors.Is(err, domainMed.ErrInvalidMedicineName) ||
			errors.Is(err, domainMed.ErrInvalidExpiration) ||
			errors.Is(err, domainMed.ErrInvalidQuantity) ||
			errors.Is(err, domainMed.ErrInvalidPaoDays) ||
			errors.Is(err, domainMed.ErrInvalidOpenedAt) ||
			errors.Is(err, domainMed.ErrInvalidPackageNumber) ||
			errors.Is(err, domainMed.ErrInvalidThreshold) {
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "PACKAGE_BATCH_CREATE_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, items)
}

 
// WithTherapies attaches family medication schedules and user validation.
func (h *MedicineHandler) WithTherapies(repo domainMed.TherapyRepository, users user.UserRepository) *MedicineHandler {
	h.therapies = repo
	h.users = users
	return h
}

func (h *MedicineHandler) currentUser(w http.ResponseWriter, r *http.Request) *user.User {
	current := middleware.GetUser(r.Context())
	if current == nil {
		writeError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "authentication required")
	}
	return current
}

func (h *MedicineHandler) canManageTherapies(w http.ResponseWriter, r *http.Request) *user.User {
	current := h.currentUser(w, r)
	if current == nil { return nil }
	if current.Role != user.RoleAdmin && current.Role != user.RoleOperator {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "only an administrator or operator can manage medication therapies")
		return nil
	}
	return current
}

func (h *MedicineHandler) validateTherapyReferences(w http.ResponseWriter, r *http.Request, therapy *domainMed.Therapy) bool {
	medicine, err := h.svc.GetMedicine(r.Context(), therapy.MedicineID)
	if err != nil {
		if errors.Is(err, domainMed.ErrMedicineNotFound) {
			writeError(w, http.StatusNotFound, "MEDICINE_NOT_FOUND", "medicine not found")
		} else {
			writeError(w, http.StatusInternalServerError, "MEDICINE_LOOKUP_FAILED", "could not validate medicine")
		}
		return false
	}
	if therapy.DoseQuantity > 0 && therapy.DoseUnit != medicine.Unit {
		writeError(w, http.StatusBadRequest, "DOSE_UNIT_MISMATCH", "structured therapy dose unit must match the selected medicine package unit")
		return false
	}
	if h.users == nil {
		writeError(w, http.StatusServiceUnavailable, "FAMILY_DIRECTORY_UNAVAILABLE", "family directory is not available")
		return false
	}
	member, err := h.users.GetByID(r.Context(), therapy.AssignedUserID)
	if err != nil || member == nil || !member.Enabled || member.IsGuest {
		writeError(w, http.StatusBadRequest, "INVALID_ASSIGNEE", "assigned family member is not an active household account")
		return false
	}
	return true
}

func (h *MedicineHandler) ListTherapies(w http.ResponseWriter, r *http.Request) {
	if h.therapies == nil { writeError(w, http.StatusServiceUnavailable, "THERAPY_UNAVAILABLE", "medication therapies are not configured"); return }
	current := h.currentUser(w, r)
	if current == nil { return }
	items, err := h.therapies.ListTherapies(r.Context(), r.URL.Query().Get("medicine_id"))
	if err != nil { writeError(w, http.StatusInternalServerError, "THERAPY_LIST_FAILED", "could not list medication therapies"); return }
	if current.Role != user.RoleAdmin && current.Role != user.RoleOperator {
		visible := make([]*domainMed.Therapy, 0, len(items))
		for _, item := range items {
			if item != nil && item.AssignedUserID == current.ID {
				visible = append(visible, item)
			}
		}
		items = visible
	}
	writeJSON(w, http.StatusOK, items)
}

func (h *MedicineHandler) GetTherapy(w http.ResponseWriter, r *http.Request) {
	if h.therapies == nil { writeError(w, http.StatusServiceUnavailable, "THERAPY_UNAVAILABLE", "medication therapies are not configured"); return }
	current := h.currentUser(w, r)
	if current == nil { return }
	item, err := h.therapies.GetTherapy(r.Context(), chi.URLParam(r, "id"))
	if errors.Is(err, domainMed.ErrTherapyNotFound) { writeError(w, http.StatusNotFound, "THERAPY_NOT_FOUND", "therapy not found"); return }
	if err != nil { writeError(w, http.StatusInternalServerError, "THERAPY_READ_FAILED", "could not load medication therapy"); return }
	if current.Role != user.RoleAdmin && current.Role != user.RoleOperator && item.AssignedUserID != current.ID {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "only the assigned family member can view this medication therapy")
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *MedicineHandler) CreateTherapy(w http.ResponseWriter, r *http.Request) {
	if h.therapies == nil { writeError(w, http.StatusServiceUnavailable, "THERAPY_UNAVAILABLE", "medication therapies are not configured"); return }
	current := h.canManageTherapies(w, r)
	if current == nil { return }
	var therapy domainMed.Therapy
	if err := json.NewDecoder(r.Body).Decode(&therapy); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "malformed medication therapy")
		return
	}
	therapy.ID = "" // IDs are generated by the server.
	therapy.CreatedBy = current.ID
	therapy.Active = true
	if !h.validateTherapyReferences(w, r, &therapy) { return }
	if err := therapy.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}
	if err := h.therapies.SaveTherapy(r.Context(), &therapy); err != nil {
		writeError(w, http.StatusInternalServerError, "THERAPY_CREATE_FAILED", "could not save medication therapy")
		return
	}
	writeJSON(w, http.StatusCreated, therapy)
}

func (h *MedicineHandler) UpdateTherapy(w http.ResponseWriter, r *http.Request) {
	if h.therapies == nil { writeError(w, http.StatusServiceUnavailable, "THERAPY_UNAVAILABLE", "medication therapies are not configured"); return }
	current := h.canManageTherapies(w, r)
	if current == nil { return }
	id := chi.URLParam(r, "id")
	existing, err := h.therapies.GetTherapy(r.Context(), id)
	if errors.Is(err, domainMed.ErrTherapyNotFound) { writeError(w, http.StatusNotFound, "THERAPY_NOT_FOUND", "therapy not found"); return }
	if err != nil { writeError(w, http.StatusInternalServerError, "THERAPY_READ_FAILED", "could not load medication therapy"); return }
	var updated domainMed.Therapy
	if err := json.NewDecoder(r.Body).Decode(&updated); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "malformed medication therapy")
		return
	}
	updated.ID = existing.ID
	updated.CreatedBy = existing.CreatedBy
	updated.CreatedAt = existing.CreatedAt
	if !h.validateTherapyReferences(w, r, &updated) { return }
	if err := updated.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}
	if err := h.therapies.SaveTherapy(r.Context(), &updated); err != nil {
		writeError(w, http.StatusInternalServerError, "THERAPY_UPDATE_FAILED", "could not update medication therapy")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (h *MedicineHandler) DeleteTherapy(w http.ResponseWriter, r *http.Request) {
	if h.therapies == nil { writeError(w, http.StatusServiceUnavailable, "THERAPY_UNAVAILABLE", "medication therapies are not configured"); return }
	if h.canManageTherapies(w, r) == nil { return }
	id := chi.URLParam(r, "id")
	if err := h.therapies.DeleteTherapy(r.Context(), id); err != nil {
		if errors.Is(err, domainMed.ErrTherapyNotFound) { writeError(w, http.StatusNotFound, "THERAPY_NOT_FOUND", "therapy not found"); return }
		writeError(w, http.StatusInternalServerError, "THERAPY_DELETE_FAILED", "could not delete medication therapy")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"deleted": id})
}

func (h *MedicineHandler) ListTherapyIntakes(w http.ResponseWriter, r *http.Request) {
	if h.therapies == nil { writeError(w, http.StatusServiceUnavailable, "THERAPY_UNAVAILABLE", "medication therapies are not configured"); return }
	current := h.currentUser(w, r)
	if current == nil { return }
	therapy, err := h.therapies.GetTherapy(r.Context(), chi.URLParam(r, "id"))
	if errors.Is(err, domainMed.ErrTherapyNotFound) { writeError(w, http.StatusNotFound, "THERAPY_NOT_FOUND", "therapy not found"); return }
	if err != nil { writeError(w, http.StatusInternalServerError, "THERAPY_READ_FAILED", "could not load medication therapy"); return }
	if current.ID != therapy.AssignedUserID && current.Role != user.RoleAdmin && current.Role != user.RoleOperator {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "only the assigned family member can view dose history")
		return
	}
	items, err := h.therapies.ListIntakes(r.Context(), therapy.ID)
	if err != nil { writeError(w, http.StatusInternalServerError, "INTAKE_LIST_FAILED", "could not list medication intake history"); return }
	writeJSON(w, http.StatusOK, items)
}

func (h *MedicineHandler) HandleTherapyIntakeAction(w http.ResponseWriter, r *http.Request) {
	if h.therapies == nil { writeError(w, http.StatusServiceUnavailable, "THERAPY_UNAVAILABLE", "medication therapies are not configured"); return }
	current := h.currentUser(w, r)
	if current == nil { return }
	therapy, err := h.therapies.GetTherapy(r.Context(), chi.URLParam(r, "id"))
	if errors.Is(err, domainMed.ErrTherapyNotFound) { writeError(w, http.StatusNotFound, "THERAPY_NOT_FOUND", "therapy not found"); return }
	if err != nil { writeError(w, http.StatusInternalServerError, "THERAPY_READ_FAILED", "could not load medication therapy"); return }
	if current.ID != therapy.AssignedUserID {
		writeError(w, http.StatusForbidden, "NOT_ASSIGNED_RECIPIENT", "only the family member assigned to this therapy can confirm the dose")
		return
	}
	intakeID := chi.URLParam(r, "intakeID")
	intake, err := h.therapies.GetIntake(r.Context(), intakeID)
	if errors.Is(err, domainMed.ErrIntakeNotFound) { writeError(w, http.StatusNotFound, "INTAKE_NOT_FOUND", "scheduled intake not found"); return }
	if err != nil { writeError(w, http.StatusInternalServerError, "INTAKE_READ_FAILED", "could not load scheduled intake"); return }
	if intake.TherapyID != therapy.ID {
		writeError(w, http.StatusNotFound, "INTAKE_NOT_FOUND", "scheduled intake does not belong to this therapy")
		return
	}
	var req struct { Action string `json:"action"` }
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "malformed intake action")
		return
	}
	if req.Action != domainMed.IntakeTaken && req.Action != domainMed.IntakeNotTaken {
		writeError(w, http.StatusBadRequest, "INVALID_ACTION", "action must be taken or not_taken")
		return
	}
	if req.Action == domainMed.IntakeTaken && therapy.DoseQuantity <= 0 {
		writeError(w, http.StatusUnprocessableEntity, "DOSE_NOT_STRUCTURED", "edit this therapy and set a numeric dose with the same unit as the medicine package before confirming it as taken")
		return
	}
	atomicRepo, ok := h.therapies.(domainMed.AtomicTherapyInventoryRepository)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "ATOMIC_INVENTORY_UNAVAILABLE", "atomic medication inventory updates are not available")
		return
	}
	result, err := atomicRepo.ResolveIntakeWithInventory(
		r.Context(), therapy.ID, intake.ID, req.Action, current.ID,
		therapy.DoseQuantity, therapy.DoseUnit,
	)
	if errors.Is(err, domainMed.ErrIntakeAlreadyResolved) {
		writeError(w, http.StatusConflict, "INTAKE_ALREADY_RESOLVED", "this dose has already been confirmed")
		return
	}
	if errors.Is(err, domainMed.ErrInsufficientInventory) {
		writeError(w, http.StatusConflict, "INSUFFICIENT_MEDICINE_STOCK", "medicine inventory is insufficient; the dose was not recorded")
		return
	}
	if errors.Is(err, domainMed.ErrDoseUnitMismatch) {
		writeError(w, http.StatusUnprocessableEntity, "DOSE_UNIT_MISMATCH", "therapy dose unit no longer matches the medicine inventory unit")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTAKE_ACTION_FAILED", "could not atomically record medication intake and inventory")
		return
	}
	writeJSON(w, http.StatusOK, result)
}
