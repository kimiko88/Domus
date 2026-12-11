package handlers

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/domus-hub/domus/internal/plugins/tuya_local"
	"github.com/go-chi/chi/v5"
)

// TuyaLocalHandler exposes local LAN-first Tuya device inspection and direct local dispatch.
type TuyaLocalHandler struct {
	adapter *tuya_local.Adapter
}

// NewTuyaLocalHandler creates a new TuyaLocalHandler instance.
func NewTuyaLocalHandler(adapter *tuya_local.Adapter) *TuyaLocalHandler {
	return &TuyaLocalHandler{adapter: adapter}
}

// RegisterRoutes registers endpoints for Tuya Local LAN management and commands.
func (h *TuyaLocalHandler) RegisterRoutes(r chi.Router) {
	r.Get("/devices", h.ListDevices)
	r.Put("/devices/{deviceID}/mapping", h.UpdateTelemetryMapping)
	r.Post("/devices/{deviceID}/command", h.SendCommand)
}

func (h *TuyaLocalHandler) ListDevices(w http.ResponseWriter, r *http.Request) {
	if h.adapter == nil {
		writeJSON(w, http.StatusOK, map[string]any{"devices": []any{}})
		return
	}

	configs := h.adapter.GetConfiguredDevices()
	type item struct {
		DeviceID  string `json:"device_id"`
		Name      string `json:"name"`
		IP        string `json:"ip"`
		Version   string `json:"version"`
		Category  string `json:"category"`
		EntityKey string `json:"entity_key"`
		Connected bool   `json:"connected"`
		LocalActive bool `json:"local_active"`
		Online *bool `json:"online,omitempty"`
		TelemetryMapping *tuya_local.TelemetryMapping `json:"telemetry_mapping,omitempty"`
	}
	devices := make([]item, 0, len(configs))
	for _, c := range configs {
		var online *bool
		if value, known := h.adapter.DeviceOnlineStatus(r.Context(), c.DeviceID); known {
			online = &value
		}
		devices = append(devices, item{
			DeviceID:  c.DeviceID,
			Name:      c.Name,
			IP:        c.IP,
			Version:   c.Version,
			Category:  string(c.Category),
			EntityKey: c.EntityKey,
			Connected: h.adapter.IsDeviceConnected(c.DeviceID),
			LocalActive: h.adapter.IsDeviceConnected(c.DeviceID),
			Online: online,
			TelemetryMapping: c.TelemetryMapping,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": devices})
}


func (h *TuyaLocalHandler) UpdateTelemetryMapping(w http.ResponseWriter, r *http.Request) {
	if h.adapter == nil {
		writeError(w, http.StatusServiceUnavailable, "ADAPTER_NOT_INITIALIZED", "tuya local adapter is not available")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var mapping tuya_local.TelemetryMapping
	if err := decoder.Decode(&mapping); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_MAPPING", "invalid telemetry mapping payload")
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		writeError(w, http.StatusBadRequest, "INVALID_MAPPING", "unexpected trailing JSON content")
		return
	}
	deviceID := chi.URLParam(r, "deviceID")
	if err := h.adapter.UpdateTelemetryMapping(r.Context(), deviceID, mapping); err != nil {
		if errors.Is(err, tuya_local.ErrInvalidTelemetryMapping) {
			writeError(w, http.StatusBadRequest, "INVALID_MAPPING", err.Error())
			return
		}
		if errors.Is(err, tuya_local.ErrTelemetryMappingDeviceNotFound) {
			writeError(w, http.StatusNotFound, "DEVICE_NOT_CONFIGURED", "LocalTuya device is not configured")
			return
		}
		writeError(w, http.StatusInternalServerError, "MAPPING_SAVE_FAILED", "failed to save telemetry mapping")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "device_id": deviceID, "telemetry_mapping": mapping})
}

func (h *TuyaLocalHandler) SendCommand(w http.ResponseWriter, r *http.Request) {
	if h.adapter == nil {
		writeError(w, http.StatusServiceUnavailable, "ADAPTER_NOT_INITIALIZED", "tuya local adapter is not available")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	deviceID := chi.URLParam(r, "deviceID")
	var req struct {
		Command string         `json:"command"`
		Params  map[string]any `json:"params"`
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_PAYLOAD", "invalid command payload")
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		writeError(w, http.StatusBadRequest, "INVALID_PAYLOAD", "unexpected trailing JSON content")
		return
	}
	if req.Command == "" {
		req.Command = "turn_on"
	}

	deviceResponse, err := h.adapter.SendCommand(r.Context(), deviceID, req.Command, req.Params)
	if errors.Is(err, tuya_local.ErrStateNotReported) {
		writeJSON(w, http.StatusAccepted, map[string]any{
			"success": true, "acknowledged": true, "confirmed": false,
			"transport": "lan_local", "code": "TUYA_STATE_NOT_REPORTED",
			"message": "Il dispositivo ha accettato il comando; l'aggiornamento dello stato non è ancora arrivato.",
			"device_response": deviceResponse,
		})
		return
	}
	if err != nil {
		if deviceResponse != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{
				"success": false, "confirmed": false, "transport": "lan_local",
				"code": "TUYA_LOCAL_ERROR", "message": err.Error(), "device_response": deviceResponse,
			})
			return
		}
		writeError(w, http.StatusBadGateway, "TUYA_LOCAL_ERROR", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"success": true, "confirmed": true, "transport": "lan_local", "device_response": deviceResponse})
}
