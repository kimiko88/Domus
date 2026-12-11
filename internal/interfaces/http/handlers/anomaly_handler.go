// Package handlers provides HTTP route handlers for household anomaly detection.
package handlers

import (
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/domus-hub/domus/internal/application/anomaly"
	"github.com/domus-hub/domus/internal/domain/entity"
	"github.com/go-chi/chi/v5"
)

// AnomalyHandler provides HTTP endpoints for household anomaly detection,
// water micro-leak monitoring, appliance predictive health, and condensation/mold analysis.
type AnomalyHandler struct {
	svc *anomaly.Service
	entityRepo entity.Repository
	waterFlowEntityKey string
}

// NewAnomalyHandler constructs a new AnomalyHandler.
func NewAnomalyHandler(svc *anomaly.Service) *AnomalyHandler {
	return &AnomalyHandler{svc: svc}
}

// WithWaterFlowEntity connects leak monitoring to an explicitly configured real flow sensor.
func (h *AnomalyHandler) WithWaterFlowEntity(repo entity.Repository, entityKey string) *AnomalyHandler {
	h.entityRepo = repo
	h.waterFlowEntityKey = strings.TrimSpace(entityKey)
	return h
}

// RegisterRoutes registers all anomaly endpoints on the provided router.
func (h *AnomalyHandler) RegisterRoutes(r chi.Router) {
	r.Get("/", h.ListAlerts)
	r.Post("/{id}/acknowledge", h.AcknowledgeAlert)
	r.Get("/water", h.GetWaterStatus)
	r.Post("/water/ingest", h.IngestWaterFlow)
	r.Get("/mold", h.AssessMold)
	r.Get("/appliances", h.ListAppliances)
}

// ListAlerts handles GET /api/v1/anomalies.
func (h *AnomalyHandler) ListAlerts(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "anomaly service not configured")
		return
	}

	var ackPtr *bool
	ackQuery := r.URL.Query().Get("acknowledged")
	if ackQuery != "" {
		ackVal := ackQuery == "true" || ackQuery == "1"
		ackPtr = &ackVal
	}

	limit := 50
	if l := r.URL.Query().Get("limit"); l != "" {
		if parsed, err := strconv.Atoi(l); err == nil && parsed > 0 {
			limit = parsed
		}
	}

	alerts, err := h.svc.ListAlerts(r.Context(), ackPtr, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, alerts)
}

// AcknowledgeAlert handles POST /api/v1/anomalies/{id}/acknowledge.
func (h *AnomalyHandler) AcknowledgeAlert(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "anomaly service not configured")
		return
	}

	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "INVALID_ID", "alert ID is required")
		return
	}

	if err := h.svc.AcknowledgeAlert(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"id":           id,
		"acknowledged": true,
	})
}

// GetWaterStatus handles GET /api/v1/anomalies/water.
func (h *AnomalyHandler) GetWaterStatus(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UTC()
	if h.entityRepo == nil || h.waterFlowEntityKey == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"status": "not_configured",
			"message": "Configure DOMUS_WATER_FLOW_ENTITY with a sensor whose state is a live flow rate in L/min or m3/h.",
			"timestamp": now,
		})
		return
	}
	reading, err := anomaly.ReadWaterFlowEntity(r.Context(), h.entityRepo, h.waterFlowEntityKey, now, anomaly.DefaultWaterFlowMaxAge)
	if err != nil {
		status := "unavailable"
		if strings.Contains(err.Error(), "stale") { status = "stale" }
		writeJSON(w, http.StatusOK, map[string]any{
			"status": status,
			"entity_key": h.waterFlowEntityKey,
			"message": err.Error(),
			"timestamp": now,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "active",
		"entity_key": reading.EntityKey,
		"flow_l_min": reading.FlowLMin,
		"unit": reading.Unit,
		"last_seen_at": reading.LastUpdated,
		"timestamp": now,
	})
}

// IngestWaterFlow handles POST /api/v1/anomalies/water/ingest.
func (h *AnomalyHandler) IngestWaterFlow(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "anomaly service not configured")
		return
	}

	var req struct {
		MeterID   string  `json:"meter_id"`
		FlowLMin  float64 `json:"flow_l_min"`
		Timestamp string  `json:"timestamp,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.MeterID) == "" ||
		math.IsNaN(req.FlowLMin) || math.IsInf(req.FlowLMin, 0) || req.FlowLMin < 0 {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "meter_id and a finite non-negative flow_l_min are required")
		return
	}

	now := time.Now().UTC()
	if req.Timestamp != "" {
		t, err := time.Parse(time.RFC3339, req.Timestamp)
		if err != nil || t.After(now.Add(30*time.Second)) || now.Sub(t) > anomaly.DefaultWaterFlowMaxAge {
			writeError(w, http.StatusBadRequest, "INVALID_TIMESTAMP", "timestamp must be recent RFC3339 telemetry")
			return
		}
		now = t
	}

	alert := h.svc.CheckWaterFlow(req.MeterID, req.FlowLMin, now)
	resp := map[string]any{
		"meter_id":   req.MeterID,
		"flow_l_min": req.FlowLMin,
		"alert":      alert,
	}
	if alert != nil {
		writeJSON(w, http.StatusCreated, resp)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// AssessMold handles GET /api/v1/anomalies/mold.
func (h *AnomalyHandler) AssessMold(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "anomaly service not configured")
		return
	}

	ambient, err1 := strconv.ParseFloat(r.URL.Query().Get("ambient_c"), 64)
	rh, err2 := strconv.ParseFloat(r.URL.Query().Get("rh_pct"), 64)
	surface, err3 := strconv.ParseFloat(r.URL.Query().Get("surface_c"), 64)

	if err1 != nil || err2 != nil || err3 != nil {
		writeError(w, http.StatusBadRequest, "INVALID_PARAMS", "ambient_c, rh_pct, and surface_c query parameters are required")
		return
	}

	res := h.svc.AssessSurfaceMold(ambient, rh, surface, time.Now().UTC())
	writeJSON(w, http.StatusOK, res)
}

// ListAppliances handles GET /api/v1/anomalies/appliances.
func (h *AnomalyHandler) ListAppliances(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "anomaly service not configured")
		return
	}

	appliances, err := h.svc.ListAppliances(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, appliances)
}
