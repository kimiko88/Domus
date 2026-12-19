// Package handlers provides HTTP route handlers for state history and metrics.
package handlers

import (
	"net/http"
	"time"

	"github.com/domus-hub/domus/internal/domain/device"
	"github.com/domus-hub/domus/internal/domain/entity"
	"github.com/domus-hub/domus/internal/infrastructure/eventbus"
	"github.com/domus-hub/domus/internal/infrastructure/sqlite"
)

// BusMetricsProvider exposes event-bus counters (drops must be visible to
// operators, audit C06). Implemented by eventbus.MemoryBus.
type BusMetricsProvider interface {
	Metrics() eventbus.Metrics
}

// WSClientCounter exposes client connection count from the WebSocket hub.
type WSClientCounter interface {
	ClientCount() int
}

// SystemMetricsHandler reports hub operational and performance metrics.
type SystemMetricsHandler struct {
	startedAt     time.Time
	repos         *sqlite.Repositories
	wsCounter     WSClientCounter
	mqttConnected bool
	busMetrics    BusMetricsProvider
}

// WithBusMetrics attaches event-bus counters to the metrics response.
func (h *SystemMetricsHandler) WithBusMetrics(p BusMetricsProvider) *SystemMetricsHandler {
	h.busMetrics = p
	return h
}

// NewSystemMetricsHandler constructs a SystemMetricsHandler.
func NewSystemMetricsHandler(
	startedAt time.Time,
	repos *sqlite.Repositories,
	wsCounter WSClientCounter,
	mqttConnected bool,
) *SystemMetricsHandler {
	return &SystemMetricsHandler{
		startedAt:     startedAt,
		repos:         repos,
		wsCounter:     wsCounter,
		mqttConnected: mqttConnected,
	}
}

// ServeHTTP responds with a JSON snapshot of system metrics.
func (h *SystemMetricsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var entityCount int
	if h.repos != nil && h.repos.Entities != nil {
		if list, err := h.repos.Entities.List(ctx, entity.ListFilter{}); err == nil {
			entityCount = len(list)
		}
	}

	var deviceCount int
	if h.repos != nil && h.repos.Devices != nil {
		if list, err := h.repos.Devices.List(ctx, device.ListFilter{}); err == nil {
			deviceCount = len(list)
		}
	}

	var wsClients int
	if h.wsCounter != nil {
		wsClients = h.wsCounter.ClientCount()
	}

	uptimeSeconds := int64(time.Since(h.startedAt).Seconds())
	if uptimeSeconds < 0 {
		uptimeSeconds = 0
	}

	var dbSizeBytes int64
	if h.repos != nil {
		dbSizeBytes = h.repos.DatabaseSizeBytes(ctx)
	}

	resp := map[string]any{
		"status":         "ok",
		"uptime_s":       uptimeSeconds,
		"entity_count":   entityCount,
		"device_count":   deviceCount,
		"mqtt_connected": h.mqttConnected,
		"ws_clients":     wsClients,
		"db_size_bytes":  dbSizeBytes,
	}
	if h.busMetrics != nil {
		resp["event_bus"] = h.busMetrics.Metrics()
	}

	writeJSON(w, http.StatusOK, resp)
}
