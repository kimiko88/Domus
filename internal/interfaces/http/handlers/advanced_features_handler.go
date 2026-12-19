// Package handlers provides HTTP route handlers for energy load shedding, presence tracking, and solar calculations.
package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/domus-hub/domus/internal/application/automation"
	"github.com/domus-hub/domus/internal/application/energy"
	"github.com/domus-hub/domus/internal/application/presence"
	"github.com/domus-hub/domus/internal/domain/entity"
	"github.com/domus-hub/domus/internal/infrastructure/sqlite"
	domusmw "github.com/domus-hub/domus/internal/interfaces/http/middleware"
	"github.com/domus-hub/domus/internal/plugins/homekit"
	"github.com/domus-hub/domus/internal/plugins/matter"
	"github.com/domus-hub/domus/internal/plugins/ocpp"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

type tariffScheduleStore interface {
	Get(context.Context, string) ([]byte, error)
	Save(context.Context, string, string, []byte) error
}

// AdvancedFeaturesHandler handles HTTP endpoints for load shedding, dynamic tariffs, presence, sun calculation,
// OCPP smart EV charging, presence simulation, and commute tracking.
type AdvancedFeaturesHandler struct {
	energyCtrl     *energy.Controller
	tariffOpt      *energy.TariffOptimizer
	tariffStore    tariffScheduleStore
	tariffLoadedDate string
	presence       *presence.Service
	sun            *automation.SunEngine
	entityRepo     entity.Repository
	bessOpt        *energy.BESSArbitrageOptimizer
	ocppCtrl       *ocpp.Controller
	ocppCentral    *ocpp.CentralSystem
	matterAdapter  *matter.Adapter
	vacationMu     sync.Mutex
	vacationSim    *presence.VacationSimulator
	commuteTracker *presence.CommuteTracker
	wallboxRepo    *sqlite.WallboxRepository
	vacationRepo   *sqlite.VacationRepository
	commuteRepo    *sqlite.CommuteRepository
}

// NewAdvancedFeaturesHandler constructs a new AdvancedFeaturesHandler.
func NewAdvancedFeaturesHandler(energyCtrl *energy.Controller, presenceSvc *presence.Service, sunEngine *automation.SunEngine) *AdvancedFeaturesHandler {
	return &AdvancedFeaturesHandler{
		energyCtrl: energyCtrl,
		presence:   presenceSvc,
		sun:        sunEngine,
	}
}

// WithMatterAdapter attaches the real chip-tool commissioning and command adapter.
func (h *AdvancedFeaturesHandler) WithMatterAdapter(adapter *matter.Adapter) *AdvancedFeaturesHandler {
	h.matterAdapter = adapter
	return h
}

// WithOCPPController attaches the OCPP EV smart charging controller.
func (h *AdvancedFeaturesHandler) WithOCPPController(ctrl *ocpp.Controller) *AdvancedFeaturesHandler {
	h.ocppCtrl = ctrl
	return h
}

// WithOCPPCentralSystem exposes authenticated live station connections.
func (h *AdvancedFeaturesHandler) WithOCPPCentralSystem(central *ocpp.CentralSystem) *AdvancedFeaturesHandler {
	h.ocppCentral = central
	return h
}

// GetOCPPStatus reports listener readiness and connected, enrolled charge points.
func (h *AdvancedFeaturesHandler) GetOCPPStatus(w http.ResponseWriter, r *http.Request) {
	if h.ocppCentral == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"enabled": false, "status": "not_configured",
			"connected_charge_points": []string{},
		})
		return
	}
	connected := h.ocppCentral.ConnectedChargePoints()
	status := "listening"
	if len(connected) > 0 { status = "connected" }
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled": true, "status": status,
		"connected_charge_points": connected,
	})
}

// WithVacationSimulator attaches the persistent smart presence habit replay simulator.
func (h *AdvancedFeaturesHandler) WithVacationSimulator(sim *presence.VacationSimulator) *AdvancedFeaturesHandler {
	h.vacationMu.Lock()
	defer h.vacationMu.Unlock()
	h.vacationSim = sim
	if h.vacationSim != nil && h.vacationRepo != nil {
		h.vacationSim.WithActionStore(h.vacationRepo)
	}
	return h
}

// WithCommuteTracker attaches the dynamic commute and ETA tracking service.
func (h *AdvancedFeaturesHandler) WithCommuteTracker(tracker *presence.CommuteTracker) *AdvancedFeaturesHandler {
	h.commuteTracker = tracker
	return h
}

// WithBESSOptimizer attaches the battery energy storage optimizer.
func (h *AdvancedFeaturesHandler) WithBESSOptimizer(opt *energy.BESSArbitrageOptimizer) *AdvancedFeaturesHandler {
	h.bessOpt = opt
	return h
}

// WithTariffOptimizer attaches the dynamic energy tariff optimizer.
func (h *AdvancedFeaturesHandler) WithTariffOptimizer(opt *energy.TariffOptimizer) *AdvancedFeaturesHandler {
	h.tariffOpt = opt
	return h
}

// WithTariffScheduleStore attaches persistent storage for provider-imported daily tariffs.
func (h *AdvancedFeaturesHandler) WithTariffScheduleStore(store tariffScheduleStore) *AdvancedFeaturesHandler {
	h.tariffStore = store
	return h
}

func (h *AdvancedFeaturesHandler) ensureTariffSchedule(ctx context.Context) error {
	if h.tariffOpt == nil { h.tariffOpt = energy.NewTariffOptimizer(energy.MarketPUN, nil) }
	if h.tariffStore == nil { return nil }
	date := time.Now().Format("2006-01-02")
	if h.tariffLoadedDate == date { return nil }
	payload, err := h.tariffStore.Get(ctx, date)
	if errors.Is(err, sql.ErrNoRows) { h.tariffLoadedDate = date; return nil }
	if err != nil { return fmt.Errorf("load stored tariff schedule: %w", err) }
	var schedule energy.DailyTariffSchedule
	if err := json.Unmarshal(payload, &schedule); err != nil { return fmt.Errorf("decode stored tariff schedule: %w", err) }
	if schedule.Date != date { return nil }
	if err := h.tariffOpt.SetTariffSchedule(&schedule); err != nil { return fmt.Errorf("restore stored tariff schedule: %w", err) }
	h.tariffLoadedDate = date
	return nil
}

// WithEntityRepository attaches the entity repository to calculate real power and energy flow.
func (h *AdvancedFeaturesHandler) WithEntityRepository(repo entity.Repository) *AdvancedFeaturesHandler {
	h.entityRepo = repo
	return h
}

// WithWallboxRepository attaches the SQLite Wallbox persistence repository.
func (h *AdvancedFeaturesHandler) WithWallboxRepository(repo *sqlite.WallboxRepository) *AdvancedFeaturesHandler {
	h.wallboxRepo = repo
	return h
}

// WithVacationRepository attaches the SQLite Vacation simulator persistence repository.
func (h *AdvancedFeaturesHandler) WithVacationRepository(repo *sqlite.VacationRepository) *AdvancedFeaturesHandler {
	h.vacationMu.Lock()
	defer h.vacationMu.Unlock()
	h.vacationRepo = repo
	if h.vacationSim != nil && repo != nil {
		h.vacationSim.WithActionStore(repo)
	}
	return h
}

// WithCommuteRepository attaches the SQLite Commute tracker persistence repository.
func (h *AdvancedFeaturesHandler) WithCommuteRepository(repo *sqlite.CommuteRepository) *AdvancedFeaturesHandler {
	h.commuteRepo = repo
	return h
}

// GetLoadSheddingStatus handles GET /api/v1/energy/load-shedding.
func (h *AdvancedFeaturesHandler) GetLoadSheddingStatus(w http.ResponseWriter, r *http.Request) {
	if h.energyCtrl == nil {
		writeError(w, http.StatusNotFound, "NOT_CONFIGURED", "load shedding controller is not initialized")
		return
	}
	writeJSON(w, http.StatusOK, h.energyCtrl.GetStatus())
}

// UpdateLoadShedding handles PUT /api/v1/energy/load-shedding.
func (h *AdvancedFeaturesHandler) UpdateLoadShedding(w http.ResponseWriter, r *http.Request) {
	if h.energyCtrl == nil {
		writeError(w, http.StatusNotFound, "NOT_CONFIGURED", "load shedding controller is not initialized")
		return
	}

	var cfg energy.LoadSheddingConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "malformed request payload")
		return
	}

	if err := h.energyCtrl.UpdateConfig(cfg); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_CONFIG", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, h.energyCtrl.GetStatus())
}

type gpsPayload struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

// UpdateGPS handles POST /api/v1/presence/gps.
func (h *AdvancedFeaturesHandler) UpdateGPS(w http.ResponseWriter, r *http.Request) {
	if h.presence == nil {
		writeError(w, http.StatusNotFound, "NOT_CONFIGURED", "presence service is not initialized")
		return
	}

	u := domusmw.GetUser(r.Context())
	if u == nil {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return
	}

	var req gpsPayload
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "malformed request payload")
		return
	}
	if !presence.ValidCoordinates(req.Latitude, req.Longitude) {
		writeError(w, http.StatusBadRequest, "INVALID_COORDINATES", "latitude must be between -90 and 90 and longitude between -180 and 180")
		return
	}

	state := h.presence.UpdateGPS(r.Context(), u.ID, req.Latitude, req.Longitude, time.Now().UTC())
	writeJSON(w, http.StatusOK, map[string]any{
		"user_id": u.ID,
		"state":   string(state),
	})
}

// UpdateRoomPresence handles authenticated room-level mmWave presence telemetry.
func (h *AdvancedFeaturesHandler) UpdateRoomPresence(w http.ResponseWriter, r *http.Request) {
	if h.presence == nil {
		writeError(w, http.StatusNotFound, "NOT_CONFIGURED", "presence service is not initialized")
		return
	}
	u := domusmw.GetUser(r.Context())
	if u == nil {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return
	}
	var req struct {
		Room     string `json:"room"`
		SubState string `json:"sub_state"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "malformed request payload")
		return
	}
	req.Room = strings.TrimSpace(req.Room)
	req.SubState = strings.ToLower(strings.TrimSpace(req.SubState))
	if req.Room == "" || len(req.Room) > 64 {
		writeError(w, http.StatusBadRequest, "INVALID_ROOM", "room must contain between 1 and 64 characters")
		return
	}
	switch req.SubState {
	case "moving", "stationary", "sleeping", "occupied", "present", "detected", "on", "clear", "cleared", "away", "vacant", "none", "off":
	default:
		writeError(w, http.StatusBadRequest, "INVALID_SUB_STATE", "unsupported room presence state")
		return
	}

	now := time.Now().UTC()
	h.presence.UpdateRoomSensor(r.Context(), u.ID, req.Room, req.SubState, now)
	person, _ := h.presence.GetPersonState(u.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"user_id":       u.ID,
		"state":         string(person.State),
		"room_zone":     person.RoomZone,
		"sub_state":     person.SubState,
		"room_occupied": person.RoomOccupied,
		"last_seen_at":  person.LastSeenAt,
	})
}

// GetPresenceStatus handles GET /api/v1/presence/status.
func (h *AdvancedFeaturesHandler) GetPresenceStatus(w http.ResponseWriter, r *http.Request) {
	if h.presence == nil {
		writeError(w, http.StatusNotFound, "NOT_CONFIGURED", "presence service is not initialized")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"anyone_home": h.presence.IsAnyoneHome(),
	})
}

// GetSunPosition handles GET /api/v1/system/sun.
func (h *AdvancedFeaturesHandler) GetSunPosition(w http.ResponseWriter, r *http.Request) {
	engine := h.sun
	if engine == nil {
		writeError(w, http.StatusServiceUnavailable, "NOT_CONFIGURED", "home coordinates are not configured")
		return
	}

	targetTime := time.Now().UTC()
	if qTime := r.URL.Query().Get("time"); qTime != "" {
		if parsed, err := time.Parse(time.RFC3339, qTime); err == nil {
			targetTime = parsed
		}
	}

	pos := engine.Calculate(targetTime)
	writeJSON(w, http.StatusOK, pos)
}

// GetEnergyFlow handles GET /api/v1/energy/flow.
func (h *AdvancedFeaturesHandler) GetEnergyFlow(w http.ResponseWriter, r *http.Request) {
	var solar, grid, battery, soc float64
	available := map[string]bool{
		"solar":      false,
		"grid":       false,
		"battery":    false,
		"battery_soc": false,
	}
	if h.energyCtrl != nil {
		st := h.energyCtrl.GetStatus()
		if p, ok := st["current_power_watts"].(float64); ok && !math.IsNaN(p) && !math.IsInf(p, 0) {
			grid = p
			available["grid"] = true
		}
	}

	if h.entityRepo != nil {
		entities, err := h.entityRepo.List(r.Context(), entity.ListFilter{})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "ENERGY_FLOW_READ_FAILED", "could not read energy sensor states")
			return
		}
		for _, ent := range entities {
			k := strings.ToLower(ent.EntityKey)
			val, err := strconv.ParseFloat(strings.TrimSpace(ent.State), 64)
			if err != nil || math.IsNaN(val) || math.IsInf(val, 0) {
				continue
			}
			switch {
			case strings.Contains(k, "solar") || strings.Contains(k, "pv_power") || strings.Contains(k, "photovoltaic"):
				solar += val
				available["solar"] = true
			case strings.Contains(k, "grid_power") || strings.Contains(k, "main_power"):
				grid = val
				available["grid"] = true
			case strings.Contains(k, "battery_power"):
				battery = val
				available["battery"] = true
			case strings.Contains(k, "battery_soc") || strings.Contains(k, "battery_level"):
				soc = val
				available["battery_soc"] = true
			}
		}
	}

	if !available["solar"] && !available["grid"] && !available["battery"] && !available["battery_soc"] {
		writeError(w, http.StatusServiceUnavailable, "ENERGY_SENSORS_UNAVAILABLE", "no live energy sensor values are available")
		return
	}

	flow := energy.ComputeSankeyFlow(solar, grid, battery, soc)
	writeJSON(w, http.StatusOK, map[string]any{
		"solar_watts":              flow.SolarWatts,
		"grid_watts":               flow.GridWatts,
		"battery_watts":            flow.BatteryWatts,
		"battery_soc":              flow.BatterySoC,
		"house_consumption_watts":  flow.HouseConsumptionWatts,
		"solar_to_house_watts":     flow.SolarToHouseWatts,
		"solar_to_battery_watts":   flow.SolarToBatteryWatts,
		"solar_to_grid_watts":      flow.SolarToGridWatts,
		"battery_to_house_watts":   flow.BatteryToHouseWatts,
		"grid_to_house_watts":      flow.GridToHouseWatts,
		"grid_to_battery_watts":    flow.GridToBatteryWatts,
		"available_fields":         available,
	})
}
// GetTariffs handles GET /api/v1/energy/tariffs.
func (h *AdvancedFeaturesHandler) GetTariffs(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UTC()
	cfg := energy.DefaultTariffConfig()
	slot, price := energy.GetCurrentElectricityPrice(now, cfg)

	writeJSON(w, http.StatusOK, map[string]any{
		"current_slot":  slot,
		"current_price": price,
		"currency":      cfg.Currency,
		"tariffs":       cfg,
		"timestamp":     now,
		"source":        "default_reference",
	})
}

// GetHomeKitPairing handles GET /api/v1/hardware/homekit.
func (h *AdvancedFeaturesHandler) GetHomeKitPairing(w http.ResponseWriter, r *http.Request) {
	// Do not expose setup credentials or claim pairing information until an
	// actual HAP transport, mDNS advertisement and persistent pairing store exist.
	writeError(w, http.StatusServiceUnavailable, "HOMEKIT_UNAVAILABLE", homekit.ErrHomeKitTransportUnavailable.Error())
}

// CommissionMatterRequest defines body for Matter commissioning.
type CommissionMatterRequest struct {
	Code string `json:"code"` // QR string ("MT:...") or manual pin (11/21 digits)
}

// CommissionMatter handles POST /api/v1/hardware/matter/commission.
func (h *AdvancedFeaturesHandler) CommissionMatter(w http.ResponseWriter, r *http.Request) {
	// Validate the request independently of infrastructure readiness. Invalid
	// client input is always a 400, even when the Matter stack is unavailable.
	var req CommissionMatterRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "malformed request payload")
		return
	}
	req.Code = strings.TrimSpace(req.Code)
	if req.Code == "" {
		writeError(w, http.StatusBadRequest, "MISSING_CODE", "qr or manual pairing code is required")
		return
	}
	if h.matterAdapter == nil {
		writeError(w, http.StatusServiceUnavailable, "MATTER_UNAVAILABLE", matter.ErrMatterStackUnavailable.Error())
		return
	}
	if err := h.matterAdapter.HealthCheck(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "MATTER_UNAVAILABLE", err.Error())
		return
	}
	node, err := h.matterAdapter.CommissionDevice(r.Context(), req.Code, "")
	if err != nil {
		if errors.Is(err, matter.ErrMatterStackUnavailable) {
			writeError(w, http.StatusServiceUnavailable, "MATTER_UNAVAILABLE", err.Error())
			return
		}
		writeError(w, http.StatusBadGateway, "MATTER_COMMISSIONING_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"status": "commissioned",
		"node": node.Snapshot(),
	})
}

// GetDynamicTariffs handles GET /api/v1/energy/dynamic-tariffs.
func (h *AdvancedFeaturesHandler) GetDynamicTariffs(w http.ResponseWriter, r *http.Request) {
	if err := h.ensureTariffSchedule(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "TARIFF_STORAGE_FAILED", "could not load the saved tariff schedule")
		return
	}
	schedule := h.tariffOpt.GetSchedule()
	writeJSON(w, http.StatusOK, map[string]any{
		"schedule": schedule,
		"current_tariff": h.tariffOpt.GetCurrentHourTariff(),
		"flexible_loads": h.tariffOpt.GetFlexibleLoads(),
		"source_label_verified": false,
		"automatic_control_enabled": schedule != nil && !schedule.IsEstimate && schedule.Date == time.Now().Format("2006-01-02"),
	})
}

// ImportTariffSchedule stores a complete daily curve supplied by an energy provider
// or explicitly imported by an administrator. The source label is user-supplied
// and is not independently verified by Domus.
func (h *AdvancedFeaturesHandler) ImportTariffSchedule(w http.ResponseWriter, r *http.Request) {
    if h.tariffStore == nil {
        writeError(w,http.StatusServiceUnavailable,"TARIFF_STORAGE_UNAVAILABLE","persistent tariff schedule storage is not configured")
        return
    }
    r.Body = http.MaxBytesReader(w,r.Body,64*1024)
    var schedule energy.DailyTariffSchedule
    if err := json.NewDecoder(r.Body).Decode(&schedule); err != nil {
        writeError(w,http.StatusBadRequest,"INVALID_JSON","provide a valid daily tariff schedule")
        return
    }
    schedule.Source = strings.TrimSpace(schedule.Source)
    if schedule.Source == "" || strings.EqualFold(schedule.Source,"synthetic_estimate") || strings.Contains(strings.ToLower(schedule.Source),"synthetic") {
        writeError(w,http.StatusBadRequest,"TARIFF_SOURCE_REQUIRED","a non-synthetic source label is required")
        return
    }
    if schedule.Currency == "" { schedule.Currency = "EUR" }
    if schedule.Currency != "EUR" {
        writeError(w,http.StatusBadRequest,"UNSUPPORTED_CURRENCY","tariff prices must be expressed in EUR")
        return
    }
    switch schedule.Market {
    case energy.MarketPUN, energy.MarketNordPool, energy.MarketOctopusAgile, energy.MarketCustomSlots:
    default:
        writeError(w,http.StatusBadRequest,"INVALID_MARKET","unsupported tariff market")
        return
    }
    date, err := time.ParseInLocation("2006-01-02",schedule.Date,time.Local)
    if err != nil {
        writeError(w,http.StatusBadRequest,"INVALID_DATE","date must use YYYY-MM-DD")
        return
    }
    if len(schedule.HourlyPrices) != 24 {
        writeError(w,http.StatusBadRequest,"INCOMPLETE_TARIFF","exactly 24 hourly prices are required")
        return
    }
    schedule.IsEstimate = false
    schedule.UpdatedAt = time.Now().UTC()
    candidate := energy.NewTariffOptimizer(schedule.Market,nil)
    if err := candidate.SetTariffSchedule(&schedule); err != nil {
        writeError(w,http.StatusUnprocessableEntity,"INVALID_TARIFF",err.Error())
        return
    }
    normalized := candidate.GetSchedule()
    payload, err := json.Marshal(normalized)
    if err != nil {
        writeError(w,http.StatusInternalServerError,"TARIFF_ENCODING_FAILED","could not encode normalized tariff schedule")
        return
    }
    dateKey := date.Format("2006-01-02")
    if err := h.tariffStore.Save(r.Context(),dateKey,normalized.Source,payload); err != nil {
        writeError(w,http.StatusInternalServerError,"TARIFF_STORAGE_FAILED","could not persist tariff schedule")
        return
    }
    if h.tariffOpt == nil { h.tariffOpt = energy.NewTariffOptimizer(normalized.Market,nil) }
    if err := h.tariffOpt.SetTariffSchedule(normalized); err != nil {
        writeError(w,http.StatusInternalServerError,"TARIFF_APPLY_FAILED","saved tariff schedule could not be activated")
        return
    }
    h.tariffLoadedDate = dateKey
    writeJSON(w,http.StatusOK,map[string]any{
        "status":"imported",
        "schedule":h.tariffOpt.GetSchedule(),
        "source_label_verified":false,
        "message":"The source label is recorded as provided; Domus has not independently verified the supplier data.",
    })
}

// UpdateFlexibleLoad handles PUT /api/v1/energy/flexible-loads.
func (h *AdvancedFeaturesHandler) UpdateFlexibleLoad(w http.ResponseWriter, r *http.Request) {
	if err := h.ensureTariffSchedule(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "TARIFF_STORAGE_FAILED", "could not load the saved tariff schedule")
		return
	}

	var rule energy.FlexibleLoadRule
	if err := json.NewDecoder(r.Body).Decode(&rule); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "malformed request payload")
		return
	}

	h.tariffOpt.SetFlexibleLoad(rule)
	writeJSON(w, http.StatusOK, map[string]any{
		"status":         "updated",
		"flexible_loads": h.tariffOpt.GetFlexibleLoads(),
	})
}

// EvaluateTariffs handles POST /api/v1/energy/evaluate-tariffs.
func (h *AdvancedFeaturesHandler) EvaluateTariffs(w http.ResponseWriter, r *http.Request) {
	if err := h.ensureTariffSchedule(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "TARIFF_STORAGE_FAILED", "could not load the saved tariff schedule")
		return
	}

	decisions := h.tariffOpt.EvaluateCurrentHour(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"status":    "evaluated",
		"decisions": decisions,
	})
}

// GetBESSSchedule handles GET /api/v1/energy/bess/schedule.
func (h *AdvancedFeaturesHandler) GetBESSSchedule(w http.ResponseWriter, r *http.Request) {
	if err := h.ensureTariffSchedule(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "TARIFF_STORAGE_FAILED", "could not load the saved tariff schedule")
		return
	}
	if h.bessOpt == nil {
		h.bessOpt = energy.NewBESSArbitrageOptimizer(energy.BESSConfig{}, h.tariffOpt, nil)
	}
	writeJSON(w, http.StatusOK, h.bessOpt.GetSchedule())
}

// OptimizeBESS handles POST /api/v1/energy/bess/optimize.
func (h *AdvancedFeaturesHandler) OptimizeBESS(w http.ResponseWriter, r *http.Request) {
	if err := h.ensureTariffSchedule(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "TARIFF_STORAGE_FAILED", "could not load the saved tariff schedule")
		return
	}
	if h.bessOpt == nil {
		h.bessOpt = energy.NewBESSArbitrageOptimizer(energy.BESSConfig{}, h.tariffOpt, nil)
	}

	var req struct {
		CurrentSoC *float64 `json:"current_soc"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "malformed request payload")
		return
	}
	if req.CurrentSoC == nil || math.IsNaN(*req.CurrentSoC) || math.IsInf(*req.CurrentSoC, 0) || *req.CurrentSoC < 0 || *req.CurrentSoC > 100 {
		writeError(w, http.StatusBadRequest, "INVALID_BATTERY_SOC", "current_soc must be provided as a live percentage between 0 and 100")
		return
	}

	sched := h.bessOpt.ComputeSchedule(time.Now().UTC(), *req.CurrentSoC)
	writeJSON(w, http.StatusOK, sched)
}
// UpdateBESSConfig handles PUT /api/v1/energy/bess/config.
func (h *AdvancedFeaturesHandler) UpdateBESSConfig(w http.ResponseWriter, r *http.Request) {
	if h.bessOpt == nil {
		h.bessOpt = energy.NewBESSArbitrageOptimizer(energy.BESSConfig{}, h.tariffOpt, nil)
	}

	var cfg energy.BESSConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "malformed request payload")
		return
	}

	sched := h.bessOpt.UpdateConfig(cfg)
	writeJSON(w, http.StatusOK, map[string]any{
		"status":   "updated",
		"config":   h.bessOpt.GetConfig(),
		"schedule": sched,
	})
}

// --- OCPP Wallbox Smart Solar Charging ---

// GetWallboxStatus handles GET /api/v1/energy/wallbox.
const wallboxTelemetryMaxAge = 90 * time.Second

func isWallboxTelemetryFresh(telem ocpp.WallboxTelemetry, now time.Time) bool {
	return !telem.LastSeenAt.IsZero() && now.Sub(telem.LastSeenAt) >= 0 && now.Sub(telem.LastSeenAt) <= wallboxTelemetryMaxAge
}

func (h *AdvancedFeaturesHandler) GetWallboxStatus(w http.ResponseWriter, r *http.Request) {
	cpID := strings.TrimSpace(r.URL.Query().Get("charge_point_id"))
	if cpID == "" {
		cpID = "domus_wallbox_1"
	}

	var telem ocpp.WallboxTelemetry
	var result ocpp.DynamicModulationResult
	var exists bool

	if h.ocppCtrl != nil {
		telem, result, exists = h.ocppCtrl.GetStatus(cpID)
	}
	if !exists && h.wallboxRepo != nil {
		storedTelem, storedMode, err := h.wallboxRepo.GetChargePoint(r.Context(), cpID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusInternalServerError, "WALLBOX_STATUS_FAILED", "could not load stored wallbox telemetry")
			return
		}
		if storedTelem != nil {
			telem = *storedTelem
			exists = true
			result = ocpp.DynamicModulationResult{
				ChargePointID: cpID,
				Mode:          storedMode,
				TargetAmps:    storedTelem.OfferedAmps,
				Timestamp:     storedTelem.LastSeenAt,
			}
		}
	}

	if !exists {
		writeError(w, http.StatusServiceUnavailable, "WALLBOX_NOT_CONNECTED", "no telemetry has been received from this charge point")
		return
	}

	connected := h.ocppCentral != nil && h.ocppCentral.IsConnected(cpID)
	writeJSON(w, http.StatusOK, map[string]any{
		"charge_point_id": cpID,
		"connected": connected,
		"telemetry": telem,
		"modulation": result,
		"telemetry_stale": !isWallboxTelemetryFresh(telem, time.Now().UTC()),
	})
}

// SetWallboxMode handles POST /api/v1/energy/wallbox/mode.
func (h *AdvancedFeaturesHandler) SetWallboxMode(w http.ResponseWriter, r *http.Request) {
	if h.ocppCtrl == nil {
		writeError(w, http.StatusServiceUnavailable, "WALLBOX_NOT_CONFIGURED", "OCPP wallbox controller is not configured")
		return
	}

	var req struct {
		Mode          string `json:"mode"`
		ChargePointID string `json:"charge_point_id,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Mode == "" {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "mode is required")
		return
	}
	if req.ChargePointID == "" {
		req.ChargePointID = "domus_wallbox_1"
	}

	switch ocpp.ChargingMode(req.Mode) {
	case ocpp.ModeSolarOnly, ocpp.ModeSolarOptimized, ocpp.ModeFastCharging, ocpp.ModeScheduledNight:
	default:
		writeError(w, http.StatusBadRequest, "INVALID_CHARGING_MODE", "unsupported wallbox charging mode")
		return
	}

	if telem, _, exists := h.ocppCtrl.GetStatus(req.ChargePointID); !exists || !isWallboxTelemetryFresh(telem, time.Now().UTC()) {
		writeError(w, http.StatusServiceUnavailable, "WALLBOX_TELEMETRY_STALE", "recent telemetry is required before changing wallbox mode")
		return
	}

	h.ocppCtrl.SetMode(ocpp.ChargingMode(req.Mode))
	if h.wallboxRepo != nil {
		telem, _, exists := h.ocppCtrl.GetStatus(req.ChargePointID)
		if exists {
			if err := h.wallboxRepo.SaveChargePoint(r.Context(), telem, ocpp.ChargingMode(req.Mode)); err != nil {
				writeError(w, http.StatusInternalServerError, "WALLBOX_MODE_SAVE_FAILED", "charging mode could not be persisted")
				return
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status":          "updated",
		"mode":            req.Mode,
		"charge_point_id": req.ChargePointID,
	})
}

// CalculateOptimalWallboxCurrent handles POST /api/v1/energy/wallbox/modulate.
func (h *AdvancedFeaturesHandler) CalculateOptimalWallboxCurrent(w http.ResponseWriter, r *http.Request) {
	if h.ocppCtrl == nil {
		writeError(w, http.StatusServiceUnavailable, "WALLBOX_NOT_CONFIGURED", "OCPP wallbox controller is not configured")
		return
	}

	var req struct {
		ChargePointID string  `json:"charge_point_id"`
		SolarSurplusW float64 `json:"solar_surplus_w"`
		HouseLoadW    float64 `json:"house_load_w"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "malformed request payload")
		return
	}
	if req.ChargePointID == "" {
		req.ChargePointID = "domus_wallbox_1"
	}
	if telem, _, exists := h.ocppCtrl.GetStatus(req.ChargePointID); !exists || !isWallboxTelemetryFresh(telem, time.Now().UTC()) {
		writeError(w, http.StatusServiceUnavailable, "WALLBOX_TELEMETRY_STALE", "recent telemetry is required before wallbox modulation")
		return
	}

	res, err := h.ocppCtrl.CalculateOptimalCurrent(r.Context(), req.ChargePointID, req.SolarSurplusW, req.HouseLoadW, time.Now().UTC())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "MODULATION_FAILED", err.Error())
		return
	}

	if h.wallboxRepo != nil {
		telem, _, exists := h.ocppCtrl.GetStatus(req.ChargePointID)
		if exists {
			telem.OfferedAmps = res.TargetAmps
			if telem.LastSeenAt.IsZero() {
				telem.LastSeenAt = res.Timestamp
			}
			if err := h.wallboxRepo.SaveChargePoint(r.Context(), telem, res.Mode); err != nil {
				writeError(w, http.StatusInternalServerError, "WALLBOX_STATE_SAVE_FAILED", "calculated charging state could not be persisted")
				return
			}
		}
	}

	writeJSON(w, http.StatusOK, res)
}

// --- Vacation Presence Simulator ---

type vacationActionRequest struct {
	ID           string         `json:"id"`
	EntityID     string         `json:"entity_id"`
	Command      string         `json:"command"`
	TypicalTime  string         `json:"typical_time"`
	TimeOfDaySec *int           `json:"time_of_day_s,omitempty"`
	JitterMin    *int           `json:"jitter_min,omitempty"`
	DaysOfWeek   []time.Weekday `json:"days_of_week,omitempty"`
}

type vacationActionResponse struct {
	ID           string         `json:"id"`
	EntityID     string         `json:"entity_id"`
	Command      string         `json:"command"`
	TypicalTime  string         `json:"typical_time"`
	TimeOfDaySec int            `json:"time_of_day_s"`
	JitterMin    int            `json:"jitter_min"`
	DaysOfWeek   []time.Weekday `json:"days_of_week,omitempty"`
	LastExecuted time.Time      `json:"last_executed,omitempty"`
}

func toVacationActionResponse(act presence.SimulatedAction) vacationActionResponse {
	hour := act.TimeOfDaySec / 3600
	minute := (act.TimeOfDaySec % 3600) / 60
	return vacationActionResponse{
		ID: act.ID, EntityID: act.EntityID, Command: act.Command,
		TypicalTime: fmt.Sprintf("%02d:%02d", hour, minute),
		TimeOfDaySec: act.TimeOfDaySec, JitterMin: act.JitterMin,
		DaysOfWeek: append([]time.Weekday(nil), act.DaysOfWeek...), LastExecuted: act.LastExecuted,
	}
}

func (h *AdvancedFeaturesHandler) ensureVacationSimulator() (*presence.VacationSimulator, error) {
	h.vacationMu.Lock()
	defer h.vacationMu.Unlock()
	if h.vacationSim != nil {
		return h.vacationSim, nil
	}

	enabled, jitterMinutes := false, 15
	if h.vacationRepo != nil {
		var err error
		enabled, jitterMinutes, err = h.vacationRepo.GetConfig(context.Background())
		if err != nil {
			return nil, fmt.Errorf("load vacation configuration: %w", err)
		}
	}
	sim := presence.NewVacationSimulator(nil, presence.VacationSimulatorConfig{
		Enabled: enabled, JitterMinutes: jitterMinutes,
	})
	if h.vacationRepo != nil {
		actions, err := h.vacationRepo.ListActions(context.Background())
		if err != nil {
			return nil, fmt.Errorf("load vacation actions: %w", err)
		}
		sim.WithActionStore(h.vacationRepo)
		for _, action := range actions {
			if err := sim.RegisterAction(action); err != nil {
				return nil, fmt.Errorf("load vacation action %s: %w", action.ID, err)
			}
		}
	}
	h.vacationSim = sim
	return h.vacationSim, nil
}

// GetVacationMode handles GET /api/v1/presence/vacation.
func (h *AdvancedFeaturesHandler) GetVacationMode(w http.ResponseWriter, r *http.Request) {
	enabled, jitterMinutes := false, 15
	if h.vacationRepo != nil {
		var err error
		enabled, jitterMinutes, err = h.vacationRepo.GetConfig(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, "PERSISTENCE_FAILED", "could not load vacation settings")
			return
		}
	} else if h.vacationSim != nil {
		enabled = h.vacationSim.IsEnabled()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled": enabled, "jitter_minutes": jitterMinutes,
	})
}

// SetVacationMode handles POST /api/v1/presence/vacation.
func (h *AdvancedFeaturesHandler) SetVacationMode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "malformed request payload")
		return
	}
	sim, err := h.ensureVacationSimulator()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "PERSISTENCE_FAILED", "could not initialize vacation mode")
		return
	}
	jitterMinutes := 15
	if h.vacationRepo != nil {
		_, configuredJitter, configErr := h.vacationRepo.GetConfig(r.Context())
		if configErr != nil {
			writeError(w, http.StatusInternalServerError, "PERSISTENCE_FAILED", "could not load vacation settings")
			return
		}
		jitterMinutes = configuredJitter
		if err := h.vacationRepo.SetConfig(r.Context(), req.Enabled, jitterMinutes); err != nil {
			writeError(w, http.StatusInternalServerError, "PERSISTENCE_FAILED", "could not save vacation settings")
			return
		}
	}
	sim.SetVacationMode(req.Enabled)
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled": req.Enabled, "jitter_minutes": jitterMinutes, "status": "updated",
	})
}

// ListVacationActions handles GET /api/v1/presence/vacation/actions.
func (h *AdvancedFeaturesHandler) ListVacationActions(w http.ResponseWriter, r *http.Request) {
	sim, err := h.ensureVacationSimulator()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "PERSISTENCE_FAILED", "could not load vacation actions")
		return
	}
	actions := sim.ListActions()
	response := make([]vacationActionResponse, 0, len(actions))
	for _, action := range actions {
		response = append(response, toVacationActionResponse(action))
	}
	writeJSON(w, http.StatusOK, response)
}

// RegisterVacationAction handles POST /api/v1/presence/vacation/actions.
func (h *AdvancedFeaturesHandler) RegisterVacationAction(w http.ResponseWriter, r *http.Request) {
	var req vacationActionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "malformed vacation action")
		return
	}

	act := presence.SimulatedAction{
		// Routine IDs are server-owned. A client cannot overwrite another saved
		// routine by supplying an existing ID in a create request.
		ID: uuid.NewString(), EntityID: req.EntityID, Command: req.Command,
		JitterMin: -1, DaysOfWeek: req.DaysOfWeek,
	}
	if req.JitterMin != nil {
		act.JitterMin = *req.JitterMin
	}
	switch {
	case strings.TrimSpace(req.TypicalTime) != "":
		parsed, err := time.Parse("15:04", strings.TrimSpace(req.TypicalTime))
		if err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_TIME", "typical_time must use HH:MM")
			return
		}
		act.TimeOfDaySec = parsed.Hour()*3600 + parsed.Minute()*60
	case req.TimeOfDaySec != nil:
		act.TimeOfDaySec = *req.TimeOfDaySec
	default:
		writeError(w, http.StatusBadRequest, "INVALID_TIME", "typical_time or time_of_day_s is required")
		return
	}
	sim, err := h.ensureVacationSimulator()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "PERSISTENCE_FAILED", "could not initialize vacation simulator")
		return
	}
	act.EntityID = strings.TrimSpace(act.EntityID)
	act.Command = strings.ToLower(strings.TrimSpace(act.Command))
	if err := presence.ValidateSimulatedAction(act); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_ACTION", "entity, command, time, jitter or weekdays are invalid")
		return
	}
	if err := sim.RegisterAction(act); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_ACTION", "vacation action could not be registered")
		return
	}
	if h.vacationRepo != nil {
		if err := h.vacationRepo.SaveAction(r.Context(), act); err != nil {
			sim.RemoveAction(act.ID)
			writeError(w, http.StatusInternalServerError, "PERSISTENCE_FAILED", "could not save vacation action")
			return
		}
	}
	writeJSON(w, http.StatusCreated, toVacationActionResponse(act))
}

// DeleteVacationAction handles DELETE /api/v1/presence/vacation/actions/{id}.
func (h *AdvancedFeaturesHandler) DeleteVacationAction(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(chi.URLParam(r, "id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "INVALID_ID", "action id is required")
		return
	}
	sim, err := h.ensureVacationSimulator()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "PERSISTENCE_FAILED", "could not initialize vacation simulator")
		return
	}
	if h.vacationRepo != nil {
		if err := h.vacationRepo.DeleteAction(r.Context(), id); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				writeError(w, http.StatusNotFound, "NOT_FOUND", "vacation action was not found")
				return
			}
			writeError(w, http.StatusInternalServerError, "PERSISTENCE_FAILED", "could not delete vacation action")
			return
		}
	}
	if !sim.RemoveAction(id) && h.vacationRepo == nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "vacation action was not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Commute Tracker & Early ETA Conditioning ---

// UpdateCommuteLocation handles POST /api/v1/presence/commute.
func (h *AdvancedFeaturesHandler) UpdateCommuteLocation(w http.ResponseWriter, r *http.Request) {
	if h.commuteTracker == nil {
		writeError(w, http.StatusServiceUnavailable, "NOT_CONFIGURED", "home coordinates and commute tracking are not configured")
		return
	}
	u := domusmw.GetUser(r.Context())
	if u == nil {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return
	}

	var req struct {
		Latitude  float64 `json:"latitude"`
		Longitude float64 `json:"longitude"`
		SpeedKmh  float64 `json:"speed_kmh"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "malformed request payload")
		return
	}
	if !presence.ValidCoordinates(req.Latitude, req.Longitude) {
		writeError(w, http.StatusBadRequest, "INVALID_COORDINATES", "latitude and longitude are outside valid WGS84 ranges")
		return
	}
	if req.SpeedKmh < 0 || req.SpeedKmh > 300 {
		writeError(w, http.StatusBadRequest, "INVALID_SPEED", "speed_kmh must be between 0 and 300")
		return
	}

	// Never accept a caller-supplied user_id: location telemetry belongs to
	// the authenticated session identity.
	status := h.commuteTracker.UpdateLocation(r.Context(), u.ID, req.Latitude, req.Longitude, req.SpeedKmh, time.Now().UTC())
	if h.commuteRepo != nil {
		if err := h.commuteRepo.SaveLocation(r.Context(), status); err != nil {
			writeError(w, http.StatusInternalServerError, "PERSISTENCE_FAILED", "could not persist commute location")
			return
		}
	}
	writeJSON(w, http.StatusOK, status)
}

// GetCommuteStatus handles GET /api/v1/presence/commute/{userId}.
func (h *AdvancedFeaturesHandler) GetCommuteStatus(w http.ResponseWriter, r *http.Request) {
	userID := chi.URLParam(r, "userId")
	if userID == "" {
		writeError(w, http.StatusBadRequest, "INVALID_ID", "userId is required")
		return
	}
	u := domusmw.GetUser(r.Context())
	if u == nil {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return
	}
	if userID != u.ID && u.Role != "admin" {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "you can only view your own commute status")
		return
	}

	if h.commuteRepo != nil {
		if stored, err := h.commuteRepo.GetLocation(r.Context(), userID); err == nil && stored != nil {
			writeJSON(w, http.StatusOK, stored)
			return
		} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusInternalServerError, "PERSISTENCE_FAILED", "could not load commute status")
			return
		}
	}
	if h.commuteTracker != nil {
		if status, ok := h.commuteTracker.GetStatus(userID); ok {
			writeJSON(w, http.StatusOK, status)
			return
		}
	}
	writeError(w, http.StatusNotFound, "NOT_FOUND", "no commute telemetry is available for this user")
}

