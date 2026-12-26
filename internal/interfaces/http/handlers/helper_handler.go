package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	appHelper "github.com/domus-hub/domus/internal/application/helper"
	domainHelper "github.com/domus-hub/domus/internal/domain/helper"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// HelperHandler exposes REST endpoints for User Helpers.
type HelperHandler struct {
	svc *appHelper.Service
}

// NewHelperHandler constructs a new HelperHandler.
func NewHelperHandler(svc *appHelper.Service) *HelperHandler {
	return &HelperHandler{svc: svc}
}

// List handles GET /api/v1/helpers.
func (h *HelperHandler) List(w http.ResponseWriter, r *http.Request) {
	domainFilter := r.URL.Query().Get("domain")
	helpers, err := h.svc.List(r.Context(), domainFilter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	if helpers == nil {
		helpers = []*domainHelper.Helper{}
	}
	writeJSON(w, http.StatusOK, helpers)
}

// CreateHelperRequest defines payload for helper creation.
type CreateHelperRequest struct {
	Name        string  `json:"name"`
	Domain      string  `json:"domain"` // "input_boolean", "input_number", "timer"
	EntityKey   string  `json:"entity_key,omitempty"`
	Icon        string  `json:"icon,omitempty"`
	Min         float64 `json:"min,omitempty"`
	Max         float64 `json:"max,omitempty"`
	Step        float64 `json:"step,omitempty"`
	InitialVal  float64 `json:"initial_val,omitempty"`
	Unit        string  `json:"unit,omitempty"`
	DurationSec int     `json:"duration_sec,omitempty"`
	TRVEntityKey string `json:"trv_entity_key,omitempty"`
	RoomTempSensorKey string `json:"room_temp_sensor_key,omitempty"`
	WindowSensorKey string `json:"window_sensor_key,omitempty"`
	TargetTemperature float64 `json:"target_temperature,omitempty"`
	DeltaFactor float64 `json:"delta_factor,omitempty"`
}

// Create handles POST /api/v1/helpers.
func (h *HelperHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req CreateHelperRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "malformed request payload")
		return
	}

	id := uuid.NewString()
	var newHelper *domainHelper.Helper

	switch req.Domain {
	case domainHelper.DomainInputBoolean:
		newHelper = domainHelper.NewInputBoolean(id, req.Name, req.EntityKey, req.Icon, false)
	case domainHelper.DomainInputNumber:
		newHelper = domainHelper.NewInputNumber(id, req.Name, req.EntityKey, req.Min, req.Max, req.Step, req.InitialVal, req.Unit)
	case domainHelper.DomainTimer:
		newHelper = domainHelper.NewTimer(id, req.Name, req.EntityKey, req.DurationSec)
	case domainHelper.DomainClimateCompensator:
		newHelper = domainHelper.NewClimateCompensator(id, req.Name, req.EntityKey, req.TRVEntityKey,
			req.RoomTempSensorKey, req.WindowSensorKey, req.TargetTemperature, req.DeltaFactor)
	default:
		writeError(w, http.StatusBadRequest, "INVALID_DOMAIN", "domain must be input_boolean, input_number, timer, or climate_room_compensator")
		return
	}

	if err := h.svc.Create(r.Context(), newHelper); err != nil {
		if errors.Is(err, domainHelper.ErrInvalidName) || errors.Is(err, domainHelper.ErrInvalidDomain) ||
			errors.Is(err, domainHelper.ErrInvalidConfig) {
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, newHelper)
}

// Get handles GET /api/v1/helpers/{id}.
func (h *HelperHandler) Get(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	hlp, err := h.svc.GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, domainHelper.ErrHelperNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "helper not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, hlp)
}

// Update handles PUT /api/v1/helpers/{id}. Only configuration fields are editable;
// runtime state, entity key, identifier and creation timestamp are preserved.
func (h *HelperHandler) Update(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	existing, err := h.svc.GetByID(r.Context(), id)
	if errors.Is(err, domainHelper.ErrHelperNotFound) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "helper not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	var req CreateHelperRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "malformed request payload")
		return
	}
	if req.Domain != "" && req.Domain != existing.Domain {
		writeError(w, http.StatusBadRequest, "INVALID_DOMAIN", "helper domain cannot be changed")
		return
	}
	updated := *existing
	updated.Name = req.Name
	switch existing.Domain {
	case domainHelper.DomainInputBoolean:
		var cfg domainHelper.InputBooleanConfig
		if err := json.Unmarshal([]byte(existing.ConfigJSON), &cfg); err != nil {
			writeError(w, http.StatusInternalServerError, "INVALID_CONFIG", err.Error()); return
		}
		if req.Icon != "" { cfg.Icon = req.Icon }
		config, _ := json.Marshal(cfg)
		updated.ConfigJSON = string(config)
	case domainHelper.DomainInputNumber:
		if req.Max < req.Min || req.Step <= 0 {
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "input_number requires max >= min and step > 0"); return
		}
		config, _ := json.Marshal(domainHelper.InputNumberConfig{Min:req.Min, Max:req.Max, Step:req.Step, Unit:req.Unit})
		updated.ConfigJSON = string(config)
		value, _ := strconv.ParseFloat(existing.State, 64)
		if value < req.Min { value = req.Min }
		if value > req.Max { value = req.Max }
		updated.State = strconv.FormatFloat(value, 'f', 2, 64)
	case domainHelper.DomainTimer:
		if req.DurationSec <= 0 {
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "timer duration must be positive"); return
		}
		var cfg domainHelper.TimerConfig
		if err := json.Unmarshal([]byte(existing.ConfigJSON), &cfg); err != nil {
			writeError(w, http.StatusInternalServerError, "INVALID_CONFIG", err.Error()); return
		}
		cfg.DurationSeconds = req.DurationSec
		if cfg.Status != "active" { cfg.RemainingSeconds = req.DurationSec }
		config, _ := json.Marshal(cfg)
		updated.ConfigJSON = string(config)
	case domainHelper.DomainClimateCompensator:
		var cfg domainHelper.ClimateCompensatorConfig
		if err := json.Unmarshal([]byte(existing.ConfigJSON), &cfg); err != nil {
			writeError(w, http.StatusInternalServerError, "INVALID_CONFIG", err.Error()); return
		}
		if req.TRVEntityKey != "" { cfg.TargetTRVKey = req.TRVEntityKey }
		if req.RoomTempSensorKey != "" { cfg.RoomSensorKey = req.RoomTempSensorKey }
		cfg.WindowSensorKey = req.WindowSensorKey
		if req.TargetTemperature > 0 { cfg.TargetTemperature = req.TargetTemperature }
		if req.DeltaFactor > 0 { cfg.CalibrationFactor = req.DeltaFactor }
		cfg.CompensatedSetpoint = domainHelper.CalculateCompensatedSetpoint(
			cfg.TargetTemperature, cfg.CurrentRoomTemp, cfg.CalibrationFactor, cfg.WindowOpen)
		updated.State = strconv.FormatFloat(cfg.CompensatedSetpoint, 'f', 1, 64)
		config, _ := json.Marshal(cfg)
		updated.ConfigJSON = string(config)
	default:
		writeError(w, http.StatusBadRequest, "INVALID_DOMAIN", "unsupported helper domain")
		return
	}
	if err := h.svc.Update(r.Context(), id, &updated); err != nil {
		if errors.Is(err, domainHelper.ErrHelperNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "helper not found")
			return
		}
		if errors.Is(err, domainHelper.ErrInvalidName) || errors.Is(err, domainHelper.ErrInvalidDomain) ||
			errors.Is(err, domainHelper.ErrInvalidConfig) {
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	saved, err := h.svc.GetByID(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

// Delete handles DELETE /api/v1/helpers/{id}.
func (h *HelperHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.svc.Delete(r.Context(), id); err != nil {
		if errors.Is(err, domainHelper.ErrHelperNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "helper not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

// ActionRequest defines an operation on a helper.
type ActionRequest struct {
	Action string         `json:"action"` // "turn_on", "turn_off", "toggle", "set_value", "start", "pause", "cancel"
	Params map[string]any `json:"params,omitempty"`
}

// Action handles POST /api/v1/helpers/{id}/action.
func (h *HelperHandler) Action(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	hlp, err := h.svc.GetByID(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "helper not found")
		return
	}

	var req ActionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "malformed request payload")
		return
	}

	if err := h.svc.ExecuteAction(r.Context(), hlp.EntityKey, req.Action, req.Params); err != nil {
		writeError(w, http.StatusBadRequest, "ACTION_FAILED", err.Error())
		return
	}

	updated, _ := h.svc.GetByID(r.Context(), id)
	writeJSON(w, http.StatusOK, updated)
}
