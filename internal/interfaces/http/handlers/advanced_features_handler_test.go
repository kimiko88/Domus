package handlers

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/domus-hub/domus/internal/application/automation"
	"github.com/domus-hub/domus/internal/application/energy"
	"github.com/domus-hub/domus/internal/application/presence"
	"github.com/domus-hub/domus/internal/domain/entity"
	"github.com/domus-hub/domus/internal/domain/user"
	"github.com/go-chi/chi/v5"
	domusmw "github.com/domus-hub/domus/internal/interfaces/http/middleware"
	"github.com/domus-hub/domus/internal/plugins/ocpp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAdvancedFeaturesHandler_LoadShedding(t *testing.T) {
	cfg := energy.LoadSheddingConfig{
		Enabled:          true,
		MeterEntityKey:   "sensor.power",
		MaxPowerWatts:    3300.0,
		OverloadDuration: 60,
		RecoveryWatts:    2500.0,
		RecoveryDelaySec: 120,
		PriorityLoads:    []string{"switch.ac", "switch.water_heater"},
	}
	energyCtrl := energy.NewController(cfg, nil)

	t.Run("nil controller returns 404", func(t *testing.T) {
		h := NewAdvancedFeaturesHandler(nil, nil, nil)
		req := httptest.NewRequest(http.MethodGet, "/api/v1/energy/load-shedding", nil)
		rr := httptest.NewRecorder()
		h.GetLoadSheddingStatus(rr, req)
		assert.Equal(t, http.StatusNotFound, rr.Code)

		req = httptest.NewRequest(http.MethodPut, "/api/v1/energy/load-shedding", bytes.NewReader([]byte("{}")))
		rr = httptest.NewRecorder()
		h.UpdateLoadShedding(rr, req)
		assert.Equal(t, http.StatusNotFound, rr.Code)
	})

	t.Run("valid controller returns status and updates config", func(t *testing.T) {
		h := NewAdvancedFeaturesHandler(energyCtrl, nil, nil)

		// Get status
		req := httptest.NewRequest(http.MethodGet, "/api/v1/energy/load-shedding", nil)
		rr := httptest.NewRecorder()
		h.GetLoadSheddingStatus(rr, req)
		assert.Equal(t, http.StatusOK, rr.Code)

		var st map[string]any
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &st))
		assert.True(t, st["enabled"].(bool))
		assert.Equal(t, 3300.0, st["max_power_watts"])

		// Update config
		newCfgBody, _ := json.Marshal(map[string]any{
			"enabled":         false,
			"max_power_watts": 4500.0,
		})
		req = httptest.NewRequest(http.MethodPut, "/api/v1/energy/load-shedding", bytes.NewReader(newCfgBody))
		rr = httptest.NewRecorder()
		h.UpdateLoadShedding(rr, req)
		assert.Equal(t, http.StatusOK, rr.Code)
	})
}

func TestAdvancedFeaturesHandler_Presence(t *testing.T) {
	geofence := presence.HomeGeofence{
		Latitude:  45.4642,
		Longitude: 9.1900,
		RadiusM:   150.0,
	}
	presenceSvc := presence.NewService(geofence, nil)

	t.Run("nil presence returns 404", func(t *testing.T) {
		h := NewAdvancedFeaturesHandler(nil, nil, nil)
		req := httptest.NewRequest(http.MethodGet, "/api/v1/presence", nil)
		rr := httptest.NewRecorder()
		h.GetPresenceStatus(rr, req)
		assert.Equal(t, http.StatusNotFound, rr.Code)

		req = httptest.NewRequest(http.MethodPost, "/api/v1/presence/gps", bytes.NewReader([]byte("{}")))
		rr = httptest.NewRecorder()
		h.UpdateGPS(rr, req)
		assert.Equal(t, http.StatusNotFound, rr.Code)
	})

	t.Run("valid presence GPS update requires user auth", func(t *testing.T) {
		h := NewAdvancedFeaturesHandler(nil, presenceSvc, nil)

		// Unauthenticated returns 401
		gpsBody, _ := json.Marshal(map[string]any{
			"latitude":  45.4642,
			"longitude": 9.1900,
		})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/presence/gps", bytes.NewReader(gpsBody))
		rr := httptest.NewRecorder()
		h.UpdateGPS(rr, req)
		assert.Equal(t, http.StatusUnauthorized, rr.Code)

		// Authenticated returns 200
		testUser := &user.User{ID: "user-mario", Username: "mario", Role: user.RoleOperator}
		reqWithAuth := req.WithContext(domusmw.WithUser(req.Context(), testUser))
		reqWithAuth.Body = io.NopCloser(bytes.NewReader(gpsBody))
		rr = httptest.NewRecorder()
		h.UpdateGPS(rr, reqWithAuth)
		assert.Equal(t, http.StatusOK, rr.Code)

		var resp map[string]any
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
		assert.Equal(t, "user-mario", resp["user_id"])
		assert.NotEmpty(t, resp["state"])

		// Get Presence status
		req = httptest.NewRequest(http.MethodGet, "/api/v1/presence/status", nil)
		rr = httptest.NewRecorder()
		h.GetPresenceStatus(rr, req)
		assert.Equal(t, http.StatusOK, rr.Code)
	})
}

func TestAdvancedFeaturesHandler_SunPosition(t *testing.T) {
	t.Run("nil sun engine returns not configured instead of inventing a location", func(t *testing.T) {
		h := NewAdvancedFeaturesHandler(nil, nil, nil)
		req := httptest.NewRequest(http.MethodGet, "/api/v1/system/sun", nil)
		rr := httptest.NewRecorder()
		h.GetSunPosition(rr, req)
		assert.Equal(t, http.StatusServiceUnavailable, rr.Code)
	})

	t.Run("explicit sun engine returns calculated coordinates", func(t *testing.T) {
		sunEngine := automation.NewSunEngine(45.4642, 9.1900)
		h := NewAdvancedFeaturesHandler(nil, nil, sunEngine)

		req := httptest.NewRequest(http.MethodGet, "/api/v1/system/sun", nil)
		rr := httptest.NewRecorder()
		h.GetSunPosition(rr, req)
		assert.Equal(t, http.StatusOK, rr.Code)

		var pos automation.SunPosition
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &pos))
		assert.NotZero(t, pos.Sunrise)
	})
}

type mockEntityRepo struct {
	entities []*entity.Entity
}

func (m *mockEntityRepo) Create(ctx context.Context, e *entity.Entity) error { return nil }
func (m *mockEntityRepo) GetByID(ctx context.Context, id string) (*entity.Entity, error) {
	return nil, nil
}
func (m *mockEntityRepo) GetByKey(ctx context.Context, key string) (*entity.Entity, error) {
	return nil, nil
}
func (m *mockEntityRepo) List(ctx context.Context, filter entity.ListFilter) ([]*entity.Entity, error) {
	return m.entities, nil
}
func (m *mockEntityRepo) Update(ctx context.Context, e *entity.Entity) error { return nil }
func (m *mockEntityRepo) UpdateState(ctx context.Context, id string, stateJSON, attributesJSON string, available bool, at time.Time) error {
	return nil
}
func (m *mockEntityRepo) Delete(ctx context.Context, id string) error { return nil }

func TestAdvancedFeaturesHandler_EnergyFlow(t *testing.T) {
	t.Run("nil entity repo reports unavailable flow", func(t *testing.T) {
		h := NewAdvancedFeaturesHandler(nil, nil, nil)
		req := httptest.NewRequest(http.MethodGet, "/api/v1/energy/flow", nil)
		rr := httptest.NewRecorder()
		h.GetEnergyFlow(rr, req)
		assert.Equal(t, http.StatusServiceUnavailable, rr.Code)
		var resp map[string]any
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
		assert.Equal(t, "ENERGY_SENSORS_UNAVAILABLE", resp["code"])
	})

	t.Run("computes flow from registered database entities", func(t *testing.T) {
		repo := &mockEntityRepo{
			entities: []*entity.Entity{
				{
					ID:        "ent_solar",
					EntityKey: "sensor.pv_solar_power",
					State:     "3200",
				},
				{
					ID:        "ent_grid",
					EntityKey: "sensor.grid_power",
					State:     "-500",
				},
				{
					ID:        "ent_battery_pwr",
					EntityKey: "sensor.battery_power",
					State:     "-1200",
				},
				{
					ID:        "ent_battery_soc",
					EntityKey: "sensor.battery_soc",
					State:     "85",
				},
			},
		}

		h := NewAdvancedFeaturesHandler(nil, nil, nil).WithEntityRepository(repo)
		req := httptest.NewRequest(http.MethodGet, "/api/v1/energy/flow", nil)
		rr := httptest.NewRecorder()
		h.GetEnergyFlow(rr, req)
		assert.Equal(t, http.StatusOK, rr.Code)

		var flow energy.SankeyFlow
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &flow))
		assert.Equal(t, 3200.0, flow.SolarWatts)
		assert.Equal(t, -500.0, flow.GridWatts)
		assert.Equal(t, -1200.0, flow.BatteryWatts)
		assert.Equal(t, 85.0, flow.BatterySoC)
		assert.Equal(t, 1500.0, flow.HouseConsumptionWatts)
		assert.Equal(t, 500.0, flow.SolarToGridWatts)
		var flowResp map[string]any
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &flowResp))
		available := flowResp["available_fields"].(map[string]any)
		assert.Equal(t, true, available["solar"])
		assert.Equal(t, true, available["grid"])
		assert.Equal(t, true, available["battery"])
		assert.Equal(t, true, available["battery_soc"])
	})

	t.Run("malformed numeric states do not create a zeroed flow", func(t *testing.T) {
		repo := &mockEntityRepo{entities: []*entity.Entity{
			{ID: "ent_bad", EntityKey: "sensor.solar_power", State: "NaN"},
		}}
		h := NewAdvancedFeaturesHandler(nil, nil, nil).WithEntityRepository(repo)
		req := httptest.NewRequest(http.MethodGet, "/api/v1/energy/flow", nil)
		rr := httptest.NewRecorder()
		h.GetEnergyFlow(rr, req)
		assert.Equal(t, http.StatusServiceUnavailable, rr.Code)
	})
}

func TestAdvancedFeaturesHandler_DynamicTariffsAndFlexibleLoads(t *testing.T) {
	h := NewAdvancedFeaturesHandler(nil, nil, nil)

	// 1. GetTariffs
	req := httptest.NewRequest(http.MethodGet, "/api/v1/energy/tariffs", nil)
	rr := httptest.NewRecorder()
	h.GetTariffs(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)

	var tariffsResp map[string]any
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &tariffsResp))
	assert.NotEmpty(t, tariffsResp["current_slot"])
	assert.NotNil(t, tariffsResp["tariffs"])

	// 2. GetDynamicTariffs
	req = httptest.NewRequest(http.MethodGet, "/api/v1/energy/dynamic-tariffs", nil)
	rr = httptest.NewRecorder()
	h.GetDynamicTariffs(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)

	var dynResp map[string]any
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &dynResp))
	assert.NotNil(t, dynResp["schedule"])
	assert.NotNil(t, dynResp["current_tariff"])
	assert.NotNil(t, dynResp["flexible_loads"])

	// 3. UpdateFlexibleLoad
	newLoad := energy.FlexibleLoadRule{
		EntityKey:     "switch.ev_charger",
		Name:          "Wallbox EV",
		RequiredHours: 3,
		MaxPriceKWh:   0.14,
		AutoSchedule:  true,
	}
	rawLoad, _ := json.Marshal(newLoad)
	req = httptest.NewRequest(http.MethodPut, "/api/v1/energy/flexible-loads", bytes.NewReader(rawLoad))
	rr = httptest.NewRecorder()
	h.UpdateFlexibleLoad(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)

	// 4. EvaluateTariffs
	req = httptest.NewRequest(http.MethodPost, "/api/v1/energy/evaluate-tariffs", nil)
	rr = httptest.NewRecorder()
	h.EvaluateTariffs(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)
}

func TestAdvancedFeaturesHandler_HomeKitAndMatter(t *testing.T) {
	h := NewAdvancedFeaturesHandler(nil, nil, nil)

	// HomeKit is explicitly unavailable until the HAP transport is real. The
	// endpoint must not leak the old static setup PIN or a pairing URI.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/hardware/homekit", nil)
	rr := httptest.NewRecorder()
	h.GetHomeKitPairing(rr, req)
	assert.Equal(t, http.StatusServiceUnavailable, rr.Code)
	var hkResp map[string]any
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &hkResp))
	assert.Equal(t, "HOMEKIT_UNAVAILABLE", hkResp["code"])
	assert.NotContains(t, hkResp, "setup_code")
	assert.NotContains(t, hkResp, "setup_uri")

	// Missing Matter code remains a malformed request.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/hardware/matter/commission", bytes.NewReader([]byte(`{"code":""}`)))
	rr = httptest.NewRecorder()
	h.CommissionMatter(rr, req)
	assert.Equal(t, http.StatusBadRequest, rr.Code)

	// A syntactically valid pairing code cannot be commissioned without the
	// real controller; the API reports unavailable rather than fake success.
	body, _ := json.Marshal(map[string]string{"code": "34970112332"})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/hardware/matter/commission", bytes.NewReader(body))
	rr = httptest.NewRecorder()
	h.CommissionMatter(rr, req)
	assert.Equal(t, http.StatusServiceUnavailable, rr.Code)
	var matterResp map[string]any
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &matterResp))
	assert.Equal(t, "MATTER_UNAVAILABLE", matterResp["code"])
	assert.NotEqual(t, "commissioning_started", matterResp["status"])
}
func TestAdvancedFeaturesHandler_BESSArbitrage(t *testing.T) {
	tariffOpt := energy.NewTariffOptimizer(energy.MarketPUN, nil)
	bessOpt := energy.NewBESSArbitrageOptimizer(energy.BESSConfig{
		CapacityKWh:            12.0,
		MaxChargePowerKW:       3.5,
		MaxDischargePowerKW:    3.5,
		NegativePriceArbitrage: true,
		PeakShavingEnabled:     true,
	}, tariffOpt, nil)

	h := NewAdvancedFeaturesHandler(nil, nil, nil).WithBESSOptimizer(bessOpt).WithTariffOptimizer(tariffOpt)

	// 1. Get Schedule
	req := httptest.NewRequest(http.MethodGet, "/api/v1/energy/bess/schedule", nil)
	rr := httptest.NewRecorder()
	h.GetBESSSchedule(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)

	var sched energy.BESSSchedule
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &sched))
	assert.Equal(t, 24, len(sched.HourlyPlan))

	// 2. Optimize BESS
	body, _ := json.Marshal(map[string]float64{"current_soc": 72.5})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/energy/bess/optimize", bytes.NewReader(body))
	rr = httptest.NewRecorder()
	h.OptimizeBESS(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)

	var optSched energy.BESSSchedule
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &optSched))
	assert.Equal(t, 72.5, optSched.CurrentSoC)

	// A fully discharged battery is valid; omitted/out-of-range states are not.
	body, _ = json.Marshal(map[string]float64{"current_soc": 0})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/energy/bess/optimize", bytes.NewReader(body))
	rr = httptest.NewRecorder()
	h.OptimizeBESS(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)

	req = httptest.NewRequest(http.MethodPost, "/api/v1/energy/bess/optimize", bytes.NewReader([]byte(`{}`)))
	rr = httptest.NewRecorder()
	h.OptimizeBESS(rr, req)
	assert.Equal(t, http.StatusBadRequest, rr.Code)

	req = httptest.NewRequest(http.MethodPost, "/api/v1/energy/bess/optimize", bytes.NewReader([]byte(`{"current_soc":101}`)))
	rr = httptest.NewRecorder()
	h.OptimizeBESS(rr, req)
	assert.Equal(t, http.StatusBadRequest, rr.Code)

	// 3. Update BESS Config
	cfgBody, _ := json.Marshal(energy.BESSConfig{
		CapacityKWh:         15.0,
		MaxChargePowerKW:    4.0,
		MaxDischargePowerKW: 4.0,
		MinReserveSoC:       20.0,
		MaxTargetSoC:        90.0,
	})
	req = httptest.NewRequest(http.MethodPut, "/api/v1/energy/bess/config", bytes.NewReader(cfgBody))
	rr = httptest.NewRecorder()
	h.UpdateBESSConfig(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)

	var updateResp map[string]any
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &updateResp))
	assert.Equal(t, "updated", updateResp["status"])
}

func TestAdvancedFeaturesHandler_WallboxOCPP(t *testing.T) {
	ocppCtrl := ocpp.NewController(nil, ocpp.ControllerConfig{
		GridVoltage:      230,
		MaxContractWatts: 6000,
		DefaultMode:      ocpp.ModeSolarOptimized,
	})
	now := time.Now().UTC()
	ocppCtrl.UpdateWallboxTelemetry("domus_wb_test", ocpp.StatusAvailable, 0, 0, 72.5, 12000, now)

	h := NewAdvancedFeaturesHandler(nil, nil, nil).WithOCPPController(ocppCtrl)

	// 1. Get status only after a real telemetry update.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/energy/wallbox?charge_point_id=domus_wb_test", nil)
	rr := httptest.NewRecorder()
	h.GetWallboxStatus(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)

	var statusResp map[string]any
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &statusResp))
	assert.Equal(t, "domus_wb_test", statusResp["charge_point_id"])

	// 2. Set a supported charging mode on the enrolled charge point.
	modeBody, _ := json.Marshal(map[string]string{
		"mode": "solar_only",
		"charge_point_id": "domus_wb_test",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/energy/wallbox/mode", bytes.NewReader(modeBody))
	rr = httptest.NewRecorder()
	h.SetWallboxMode(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)

	// 3. Modulate current only for the registered charge point.
	modBody, _ := json.Marshal(map[string]any{
		"charge_point_id": "domus_wb_test",
		"solar_surplus_w": 2800.0,
		"house_load_w":    650.0,
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/energy/wallbox/modulate", bytes.NewReader(modBody))
	rr = httptest.NewRecorder()
	h.CalculateOptimalWallboxCurrent(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)

	var modResp ocpp.DynamicModulationResult
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &modResp))
	assert.Equal(t, ocpp.ModeSolarOnly, modResp.Mode)
	assert.Greater(t, modResp.TargetAmps, 0.0)
}

func TestAdvancedFeaturesHandler_WallboxRequiresRealControllerAndTelemetry(t *testing.T) {
	h := NewAdvancedFeaturesHandler(nil, nil, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/energy/wallbox", nil)
	rr := httptest.NewRecorder()
	h.GetWallboxStatus(rr, req)
	assert.Equal(t, http.StatusServiceUnavailable, rr.Code)

	req = httptest.NewRequest(http.MethodPost, "/api/v1/energy/wallbox/mode", bytes.NewBufferString(`{"mode":"solar_only"}`))
	rr = httptest.NewRecorder()
	h.SetWallboxMode(rr, req)
	assert.Equal(t, http.StatusServiceUnavailable, rr.Code)

	req = httptest.NewRequest(http.MethodPost, "/api/v1/energy/wallbox/modulate", bytes.NewBufferString(`{"charge_point_id":"domus_wb_test","solar_surplus_w":2800,"house_load_w":650}`))
	rr = httptest.NewRecorder()
	h.CalculateOptimalWallboxCurrent(rr, req)
	assert.Equal(t, http.StatusServiceUnavailable, rr.Code)

	controller := ocpp.NewController(nil, ocpp.ControllerConfig{
		GridVoltage: 230, MaxContractWatts: 6000, DefaultMode: ocpp.ModeSolarOptimized,
	})
	h = NewAdvancedFeaturesHandler(nil, nil, nil).WithOCPPController(controller)

	req = httptest.NewRequest(http.MethodGet, "/api/v1/energy/wallbox?charge_point_id=domus_wb_test", nil)
	rr = httptest.NewRecorder()
	h.GetWallboxStatus(rr, req)
	assert.Equal(t, http.StatusServiceUnavailable, rr.Code)

	req = httptest.NewRequest(http.MethodPost, "/api/v1/energy/wallbox/mode", bytes.NewBufferString(`{"mode":"invalid","charge_point_id":"domus_wb_test"}`))
	rr = httptest.NewRecorder()
	h.SetWallboxMode(rr, req)
	assert.Equal(t, http.StatusBadRequest, rr.Code)
}

func TestAdvancedFeaturesHandler_VacationRoutineCRUDUsesLocalTimeContract(t *testing.T) {
	simulator := presence.NewVacationSimulator(nil, presence.VacationSimulatorConfig{
		Enabled: true, JitterMinutes: 15,
	})
	h := NewAdvancedFeaturesHandler(nil, nil, nil).WithVacationSimulator(simulator)

	body := []byte(`{"id":"preexisting-routine","entity_id":"light.living_room","command":"turn_on","typical_time":"20:30","jitter_min":0,"days_of_week":[2,4]}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/presence/vacation/actions", bytes.NewReader(body))
	rr := httptest.NewRecorder()
	h.RegisterVacationAction(rr, req)
	require.Equal(t, http.StatusCreated, rr.Code)

	var created vacationActionResponse
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &created))
	require.NotEmpty(t, created.ID)
	require.NotEqual(t, "preexisting-routine", created.ID, "routine IDs must be generated by the server")
	require.Equal(t, "20:30", created.TypicalTime)
	require.Equal(t, 20*60*60+30*60, created.TimeOfDaySec)
	require.Equal(t, 0, created.JitterMin)
	require.Equal(t, []time.Weekday{time.Tuesday, time.Thursday}, created.DaysOfWeek)

	req = httptest.NewRequest(http.MethodGet, "/api/v1/presence/vacation/actions", nil)
	rr = httptest.NewRecorder()
	h.ListVacationActions(rr, req)
	require.Equal(t, http.StatusOK, rr.Code)
	var listed []vacationActionResponse
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &listed))
	require.Len(t, listed, 1)
	require.Equal(t, created.ID, listed[0].ID)

	router := chi.NewRouter()
	router.Delete("/api/v1/presence/vacation/actions/{id}", h.DeleteVacationAction)
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/presence/vacation/actions/"+created.ID, nil)
	rr = httptest.NewRecorder()
	router.ServeHTTP(rr, req)
	require.Equal(t, http.StatusNoContent, rr.Code)

	req = httptest.NewRequest(http.MethodGet, "/api/v1/presence/vacation/actions", nil)
	rr = httptest.NewRecorder()
	h.ListVacationActions(rr, req)
	require.Equal(t, http.StatusOK, rr.Code)
	listed = nil
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &listed))
	require.Empty(t, listed)
}

func TestAdvancedFeaturesHandler_VacationRoutineRejectsInvalidTimeAndCommand(t *testing.T) {
	simulator := presence.NewVacationSimulator(nil, presence.VacationSimulatorConfig{Enabled: true})
	h := NewAdvancedFeaturesHandler(nil, nil, nil).WithVacationSimulator(simulator)

	for _, body := range []string{
		`{"entity_id":"light.living_room","command":"turn_on","typical_time":"25:90"}`,
		`{"entity_id":"lock.front_door","command":"unlock","typical_time":"20:30"}`,
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/presence/vacation/actions", strings.NewReader(body))
		rr := httptest.NewRecorder()
		h.RegisterVacationAction(rr, req)
		require.Equal(t, http.StatusBadRequest, rr.Code)
	}
	require.Empty(t, simulator.ListActions())
}

func TestAdvancedFeaturesHandler_VacationPresenceSimulator(t *testing.T) {
	vacationSim := presence.NewVacationSimulator(nil, presence.VacationSimulatorConfig{
		Enabled:       false,
		JitterMinutes: 15,
	})

	h := NewAdvancedFeaturesHandler(nil, nil, nil).WithVacationSimulator(vacationSim)

	// 1. Get Vacation Mode -> disabled
	req := httptest.NewRequest(http.MethodGet, "/api/v1/presence/vacation", nil)
	rr := httptest.NewRecorder()
	h.GetVacationMode(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)

	var vacResp map[string]any
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &vacResp))
	assert.Equal(t, false, vacResp["enabled"])

	// 2. Enable Vacation Mode -> enabled
	enableBody, _ := json.Marshal(map[string]bool{"enabled": true})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/presence/vacation", bytes.NewReader(enableBody))
	rr = httptest.NewRecorder()
	h.SetVacationMode(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)

	// 3. Register Simulated Action
	actBody, _ := json.Marshal(presence.SimulatedAction{
		EntityID:     "light.living_room",
		Command:      "turn_on",
		TimeOfDaySec: 73800, // 20:30
		JitterMin:    15,
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/presence/vacation/actions", bytes.NewReader(actBody))
	rr = httptest.NewRecorder()
	h.RegisterVacationAction(rr, req)
	assert.Equal(t, http.StatusCreated, rr.Code)
}

func TestAdvancedFeaturesHandler_CommuteTracker(t *testing.T) {
	tracker := presence.NewCommuteTracker(nil, presence.CommuteConfig{
		HomeLatitude:  41.9028,
		HomeLongitude: 12.4964,
	})

	h := NewAdvancedFeaturesHandler(nil, nil, nil).WithCommuteTracker(tracker)

	// Update Commute Location
	locBody, _ := json.Marshal(map[string]any{
		"user_id":   "attacker-selected-user",
		"latitude":  41.9250,
		"longitude": 12.5150,
		"speed_kmh": 50.0,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/presence/commute", bytes.NewReader(locBody))
	rr := httptest.NewRecorder()
	h.UpdateCommuteLocation(rr, req)
	assert.Equal(t, http.StatusUnauthorized, rr.Code)

	// The stored identity comes from the session, never from the request body.
	testUser := &user.User{ID: "user_alice", Username: "alice", Role: user.RoleOperator}
	req = httptest.NewRequest(http.MethodPost, "/api/v1/presence/commute", bytes.NewReader(locBody))
	req = req.WithContext(domusmw.WithUser(req.Context(), testUser))
	rr = httptest.NewRecorder()
	h.UpdateCommuteLocation(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)

	var commuteResp presence.CommuteStatus
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &commuteResp))
	assert.Equal(t, "user_alice", commuteResp.UserID)
	assert.Greater(t, commuteResp.DistanceMeters, 0.0)
	assert.Greater(t, commuteResp.MinutesToHome, 0.0)
}



func TestAdvancedFeaturesHandler_RoomPresenceRequiresIdentityAndFusesSensorState(t *testing.T) {
	svc := presence.NewService(presence.HomeGeofence{Latitude: 45.0, Longitude: 9.0, RadiusM: 100}, nil)
	h := NewAdvancedFeaturesHandler(nil, svc, nil)
	body := []byte(`{"room":"living_room","sub_state":"stationary"}`)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/presence/room", bytes.NewReader(body))
	rr := httptest.NewRecorder()
	h.UpdateRoomPresence(rr, req)
	assert.Equal(t, http.StatusUnauthorized, rr.Code)

	testUser := &user.User{ID: "user-1", Username: "member", Role: user.RoleViewer}
	req = httptest.NewRequest(http.MethodPost, "/api/v1/presence/room", bytes.NewReader(body))
	req = req.WithContext(domusmw.WithUser(req.Context(), testUser))
	rr = httptest.NewRecorder()
	h.UpdateRoomPresence(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)
	person, ok := svc.GetPersonState("user-1")
	require.True(t, ok)
	assert.Equal(t, presence.StateJustArrived, person.State)
	assert.True(t, person.RoomOccupied)

	clearBody := []byte(`{"room":"living_room","sub_state":"clear"}`)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/presence/room", bytes.NewReader(clearBody))
	req = req.WithContext(domusmw.WithUser(req.Context(), testUser))
	rr = httptest.NewRecorder()
	h.UpdateRoomPresence(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)
	person, _ = svc.GetPersonState("user-1")
	assert.False(t, person.RoomOccupied)
	assert.Equal(t, presence.StateJustLeft, person.State)
}


type memoryTariffScheduleStore struct { byDate map[string][]byte; source string }
func (m *memoryTariffScheduleStore) Get(_ context.Context,date string) ([]byte,error) {
    value,ok:=m.byDate[date]
    if !ok { return nil,sql.ErrNoRows }
    return value,nil
}
func (m *memoryTariffScheduleStore) Save(_ context.Context,date,source string,payload []byte) error {
    if m.byDate==nil { m.byDate=make(map[string][]byte) }
    m.byDate[date]=append([]byte(nil),payload...)
    m.source=source
    return nil
}

func TestAdvancedFeaturesHandler_ImportTariffSchedulePersistsCompleteSourceCurve(t *testing.T) {
    store:=&memoryTariffScheduleStore{}
    h:=NewAdvancedFeaturesHandler(nil,nil,nil).WithTariffScheduleStore(store)
    prices:=make([]energy.HourlyTariff,24)
    for hour:=0;hour<24;hour++ { prices[hour]=energy.HourlyTariff{Hour:hour,PricePerKWh:0.14+float64(hour)*0.001} }
    schedule:=energy.DailyTariffSchedule{Date:time.Now().Format("2006-01-02"),Market:energy.MarketCustomSlots,Currency:"EUR",Source:"supplier-csv-import",HourlyPrices:prices}
    body,err:=json.Marshal(schedule)
    require.NoError(t,err)
    req:=httptest.NewRequest(http.MethodPost,"/api/v1/energy/tariffs/import",bytes.NewReader(body))
    rr:=httptest.NewRecorder()
    h.ImportTariffSchedule(rr,req)
    require.Equal(t,http.StatusOK,rr.Code,rr.Body.String())
    assert.Equal(t,"supplier-csv-import",store.source)
    assert.NotEmpty(t,store.byDate[schedule.Date])
    assert.Contains(t,rr.Body.String(),"\"source_label_verified\":false")
    require.NotNil(t,h.tariffOpt)
    assert.False(t,h.tariffOpt.GetSchedule().IsEstimate)
}

func TestAdvancedFeaturesHandler_ImportTariffScheduleRejectsSyntheticOrIncompleteData(t *testing.T) {
    store:=&memoryTariffScheduleStore{}
    h:=NewAdvancedFeaturesHandler(nil,nil,nil).WithTariffScheduleStore(store)
    schedule:=energy.DailyTariffSchedule{Date:time.Now().Format("2006-01-02"),Market:energy.MarketCustomSlots,Currency:"EUR",Source:"synthetic_estimate",HourlyPrices:[]energy.HourlyTariff{{Hour:0,PricePerKWh:0.1}}}
    body,_:=json.Marshal(schedule)
    req:=httptest.NewRequest(http.MethodPost,"/api/v1/energy/tariffs/import",bytes.NewReader(body))
    rr:=httptest.NewRecorder()
    h.ImportTariffSchedule(rr,req)
    assert.Equal(t,http.StatusBadRequest,rr.Code)
    assert.Empty(t,store.byDate)
}
