package climate_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"testing"
	"time"

	appclimate "github.com/domus-hub/domus/internal/application/climate"
	appweather "github.com/domus-hub/domus/internal/application/weather"
	domclimate "github.com/domus-hub/domus/internal/domain/climate"
	"github.com/domus-hub/domus/internal/domain/entity"
	"github.com/domus-hub/domus/internal/domain/events"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mockPredictiveRepo struct {
	zones       map[string]*domclimate.PredictiveZoneConfig
	evaluations map[string][]*domclimate.PredictiveEvaluation
	profiles    map[string]*domclimate.ThermalProfile
}

func newMockPredictiveRepo() *mockPredictiveRepo {
	return &mockPredictiveRepo{
		zones:       make(map[string]*domclimate.PredictiveZoneConfig),
		evaluations: make(map[string][]*domclimate.PredictiveEvaluation),
		profiles:    make(map[string]*domclimate.ThermalProfile),
	}
}

func (m *mockPredictiveRepo) Save(ctx context.Context, cfg *domclimate.PredictiveZoneConfig) error {
	if cfg.ID == "" {
		cfg.ID = "pzone_mock"
	}
	m.zones[cfg.ID] = cfg
	return nil
}

func (m *mockPredictiveRepo) GetByID(ctx context.Context, id string) (*domclimate.PredictiveZoneConfig, error) {
	z, exists := m.zones[id]
	if !exists {
		return nil, domclimate.ErrPredictiveZoneNotFound
	}
	return z, nil
}

func (m *mockPredictiveRepo) List(ctx context.Context) ([]*domclimate.PredictiveZoneConfig, error) {
	var list []*domclimate.PredictiveZoneConfig
	for _, z := range m.zones {
		list = append(list, z)
	}
	return list, nil
}

func (m *mockPredictiveRepo) Delete(ctx context.Context, id string) error {
	delete(m.zones, id)
	delete(m.profiles, id)
	return nil
}

func (m *mockPredictiveRepo) SaveEvaluation(ctx context.Context, eval *domclimate.PredictiveEvaluation) error {
	m.evaluations[eval.ZoneID] = append(m.evaluations[eval.ZoneID], eval)
	return nil
}

func (m *mockPredictiveRepo) GetLatestEvaluations(ctx context.Context) ([]*domclimate.PredictiveEvaluation, error) {
	var res []*domclimate.PredictiveEvaluation
	for _, list := range m.evaluations {
		if len(list) > 0 {
			res = append(res, list[len(list)-1])
		}
	}
	return res, nil
}

func (m *mockPredictiveRepo) GetZoneEvaluations(ctx context.Context, zoneID string, limit int) ([]*domclimate.PredictiveEvaluation, error) {
	return m.evaluations[zoneID], nil
}

func (m *mockPredictiveRepo) SaveProfile(ctx context.Context, profile *domclimate.ThermalProfile) error {
	m.profiles[profile.ZoneID] = profile
	return nil
}

func (m *mockPredictiveRepo) GetProfile(ctx context.Context, zoneID string) (*domclimate.ThermalProfile, error) {
	p, exists := m.profiles[zoneID]
	if !exists {
		return nil, domclimate.ErrThermalProfileNotFound
	}
	return p, nil
}

func (m *mockPredictiveRepo) ListProfiles(ctx context.Context) ([]*domclimate.ThermalProfile, error) {
	var list []*domclimate.ThermalProfile
	for _, p := range m.profiles {
		list = append(list, p)
	}
	return list, nil
}

type mockClimateEntityRepo struct {
	items map[string]*entity.Entity
}

func (m *mockClimateEntityRepo) Create(_ context.Context, item *entity.Entity) error {
	m.items[item.ID] = item
	return nil
}
func (m *mockClimateEntityRepo) GetByID(_ context.Context, id string) (*entity.Entity, error) {
	if item := m.items[id]; item != nil {
		return item, nil
	}
	return nil, entity.ErrEntityNotFound
}
func (m *mockClimateEntityRepo) GetByKey(_ context.Context, key string) (*entity.Entity, error) {
	for _, item := range m.items {
		if item.EntityKey == key {
			return item, nil
		}
	}
	return nil, entity.ErrEntityNotFound
}
func (m *mockClimateEntityRepo) List(_ context.Context, _ entity.ListFilter) ([]*entity.Entity, error) {
	items := make([]*entity.Entity, 0, len(m.items))
	for _, item := range m.items {
		items = append(items, item)
	}
	return items, nil
}
func (m *mockClimateEntityRepo) Update(_ context.Context, item *entity.Entity) error {
	m.items[item.ID] = item
	return nil
}
func (m *mockClimateEntityRepo) UpdateState(_ context.Context, id, state, attributes string, available bool, at time.Time) error {
	item := m.items[id]
	if item == nil {
		return entity.ErrEntityNotFound
	}
	item.State, item.Attributes, item.Available, item.LastUpdatedAt = state, attributes, available, at
	return nil
}
func (m *mockClimateEntityRepo) Delete(_ context.Context, id string) error {
	delete(m.items, id)
	return nil
}

type mockEventBus struct {
	published  []events.Event
	publishErr error
}

func (b *mockEventBus) Publish(ctx context.Context, event events.Event) error {
	if b.publishErr != nil {
		return b.publishErr
	}
	b.published = append(b.published, event)
	return nil
}

func (b *mockEventBus) Subscribe(eventType events.EventType, handler events.Handler) func() {
	return func() {}
}

func (b *mockEventBus) SubscribeAll(handler events.Handler) func() {
	return func() {}
}

func TestPredictiveService_LifecycleAndEvaluation(t *testing.T) {
	ctx := context.Background()
	repo := newMockPredictiveRepo()
	bus := &mockEventBus{}
	weatherCli := appweather.NewClient()

	entities := &mockClimateEntityRepo{items: map[string]*entity.Entity{
		"sensor-studio": {
			ID: "sensor-studio", EntityKey: "sensor.studio_temp", Domain: "sensor",
			State: "19.5", Available: true, UnitOfMeasurement: "°C",
		},
		"climate-studio": {
			ID: "climate-studio", EntityKey: "climate.termostato_studio", Domain: "climate",
			State: "auto", Available: true, Attributes: `{"min_temp":5,"max_temp":30}`,
		},
	}}
	svc := appclimate.NewPredictiveService(repo, entities, weatherCli, bus, nil)

	// 1. Save Zone
	zone := &domclimate.PredictiveZoneConfig{
		ID:                   "zone_test_live",
		Name:                 "Studio Termico",
		TRVEntityKey:         "climate.termostato_studio",
		TempSensorKey:        "sensor.studio_temp",
		PressureSensorKey:    "sensor.studio_pressione",
		TargetTemperature:    21.0,
		Orientation:          domclimate.OrientationSouth,
		WindowAreaSqm:        3.5,
		EmitterType:          domclimate.EmitterRadiator,
		ThermalInertiaHours:  2.0,
		PreheatEnabled:       true,
		SolarCutoffEnabled:   true,
		PressureBoostEnabled: true,
		Enabled:              true,
	}

	if err := svc.SaveZone(ctx, zone); err != nil {
		t.Fatalf("failed to save zone: %v", err)
	}

	// 2. Add pressure samples to simulate a cold front drop (-2.0 hPa/h)
	now := time.Now().UTC()
	svc.RecordPressureSample("sensor.studio_pressione", 1015.0, now.Add(-2*time.Hour))
	svc.RecordPressureSample("sensor.studio_pressione", 1011.0, now)

	trend := svc.CalculatePressureTrend("sensor.studio_pressione")
	if trend != -2.0 {
		t.Errorf("expected pressure trend -2.0, got %f", trend)
	}

	// 3. Evaluate Zone
	eval, err := svc.EvaluateZone(ctx, "zone_test_live")
	if err != nil {
		t.Fatalf("failed to evaluate zone: %v", err)
	}

	if eval.ZoneID != "zone_test_live" {
		t.Errorf("expected zone ID zone_test_live, got %s", eval.ZoneID)
	}
	if !eval.ColdFrontDetected {
		t.Errorf("expected cold front detected due to -2.0 trend")
	}

	// Verify command was published on event bus to adjust TRV
	if len(bus.published) == 0 {
		t.Errorf("expected command event dispatched on bus")
	} else {
		lastEvt := bus.published[len(bus.published)-1]
		if lastEvt.Type != events.CommandRequested {
			t.Errorf("expected CommandRequested, got %s", lastEvt.Type)
		}
	}

	// 4. Status Check
	status, err := svc.GetDashboardStatus(ctx)
	if err != nil {
		t.Fatalf("failed to get dashboard status: %v", err)
	}
	if status.TotalZones != 1 || status.EnabledZones != 1 {
		t.Errorf("unexpected status zone count: %+v", status)
	}
	if !status.ColdFrontActive {
		t.Errorf("expected ColdFrontActive to be true")
	}
}

func TestPredictiveService_ThermalProfileAndOptimalStartStop(t *testing.T) {
	ctx := context.Background()
	repo := newMockPredictiveRepo()
	bus := &mockEventBus{}
	weatherCli := appweather.NewClient()

	entities := &mockClimateEntityRepo{items: map[string]*entity.Entity{
		"sensor-camera": {
			ID: "sensor-camera", EntityKey: "sensor.camera_temp", Domain: "sensor",
			State: "19.0", Available: true, UnitOfMeasurement: "°C",
		},
	}}
	svc := appclimate.NewPredictiveService(repo, entities, weatherCli, bus, nil)

	zone := &domclimate.PredictiveZoneConfig{
		ID:                  "zone_floor_test",
		Name:                "Camera Matrimoniale",
		TRVEntityKey:        "climate.valvola_camera",
		TempSensorKey:       "sensor.camera_temp",
		TargetTemperature:   21.0,
		Orientation:         domclimate.OrientationSouth,
		WindowAreaSqm:       5.0,
		EmitterType:         domclimate.EmitterFloorRadiant,
		ThermalInertiaHours: 4.0,
		Enabled:             true,
	}
	if err := svc.SaveZone(ctx, zone); err != nil {
		t.Fatalf("failed to save zone: %v", err)
	}

	// 1. Get initial profile (should create default for Radiant Floor: 0.6 °C/h, 0.15 °C/h cool)
	profile, err := svc.GetZoneProfile(ctx, "zone_floor_test")
	if err != nil {
		t.Fatalf("failed to get zone profile: %v", err)
	}
	if profile.ZoneID != "zone_floor_test" || profile.HeatRatePerHr != 0.6 || profile.CoolRatePerHr != 0.15 {
		t.Errorf("unexpected default profile: %+v", profile)
	}

	// 2. Train from heating cycle (60 mins, rose from 19.0 to 20.2 -> observed 1.2 °C/h)
	trainedProfile, err := svc.TrainFromCycle(ctx, domclimate.ThermalCycleObservation{
		ZoneID:          "zone_floor_test",
		CycleType:       "heating",
		StartTemp:       19.0,
		EndTemp:         20.2,
		DurationMinutes: 60,
		ObservedAt:      time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("failed to train from cycle: %v", err)
	}
	if trainedProfile.SamplesCount != 1 {
		t.Errorf("expected 1 sample, got %d", trainedProfile.SamplesCount)
	}
	if trainedProfile.HeatRatePerHr <= 0.6 {
		t.Errorf("expected heat rate to increase from 0.6, got %f", trainedProfile.HeatRatePerHr)
	}

	// 3. Optimal Start (target time in 3 hours)
	targetTime := time.Now().UTC().Add(3 * time.Hour)
	preheatRec, err := svc.CalculateOptimalStart(ctx, "zone_floor_test", targetTime, 21.0)
	if err != nil {
		t.Fatalf("failed to calculate optimal start: %v", err)
	}
	if preheatRec.PreheatMinutes <= 0 {
		t.Errorf("expected positive preheat minutes, got %d", preheatRec.PreheatMinutes)
	}
	if preheatRec.StartTime.After(targetTime) {
		t.Errorf("start time must be before target time")
	}
	if preheatRec.Reason == "" {
		t.Errorf("expected non-empty reason")
	}

	// 4. Optimal Coast-Down (departure time in 4 hours).
	// Coast-down is only recommended when the room is already at comfort temperature.
	entities.items["sensor-camera"].State = "21.0"
	departureTime := time.Now().UTC().Add(4 * time.Hour)
	coastRec, err := svc.CalculateCoastDown(ctx, "zone_floor_test", departureTime)
	if err != nil {
		t.Fatalf("failed to calculate coast down: %v", err)
	}
	if coastRec.CoastDownMinutes < 15 || coastRec.CoastDownMinutes > 120 {
		t.Errorf("expected coast down between 15 and 120 mins, got %d", coastRec.CoastDownMinutes)
	}
	if coastRec.EnergySavedKwh <= 0 {
		t.Errorf("expected positive energy saved, got %f", coastRec.EnergySavedKwh)
	}
	if coastRec.StopTime.After(departureTime) {
		t.Errorf("stop time must be before departure time")
	}
}

func TestPredictiveService_DoesNotDispatchWhenConfiguredTemperatureSensorIsUnavailable(t *testing.T) {
	ctx := context.Background()
	repo := newMockPredictiveRepo()
	bus := &mockEventBus{}
	entities := &mockClimateEntityRepo{items: map[string]*entity.Entity{
		"sensor-room": {
			ID: "sensor-room", EntityKey: "sensor.room_temperature", Domain: "sensor",
			State: "19.5", Available: false,
		},
	}}
	svc := appclimate.NewPredictiveService(repo, entities, appweather.NewClient(), bus, nil)
	zone := &domclimate.PredictiveZoneConfig{
		ID: "zone-unavailable-sensor", Name: "Room",
		TRVEntityKey: "climate.room", TempSensorKey: "sensor.room_temperature",
		TargetTemperature: 21, EmitterType: domclimate.EmitterRadiator, Enabled: true,
	}
	require.NoError(t, svc.SaveZone(ctx, zone))

	_, err := svc.EvaluateZone(ctx, zone.ID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "is unavailable")
	assert.Empty(t, bus.published, "predictive control must not use a fabricated fallback temperature")
}

func TestPredictiveService_ConvertsFahrenheitSensorToCelsius(t *testing.T) {
	ctx := context.Background()
	repo := newMockPredictiveRepo()
	bus := &mockEventBus{}
	entities := &mockClimateEntityRepo{items: map[string]*entity.Entity{
		"sensor-room": {
			ID: "sensor-room", EntityKey: "sensor.room_temperature", Domain: "sensor",
			State: "68", Available: true, UnitOfMeasurement: "°F",
		},
		"climate-room": {
			ID: "climate-room", EntityKey: "climate.room", Domain: "climate",
			State: "heat", Available: true, Attributes: `{"min_temp":41,"max_temp":86}`,
		},
	}}
	svc := appclimate.NewPredictiveService(repo, entities, appweather.NewClient(), bus, nil)
	zone := &domclimate.PredictiveZoneConfig{
		ID: "fahrenheit-zone", Name: "Room", TRVEntityKey: "climate.room",
		TempSensorKey: "sensor.room_temperature", TargetTemperature: 21,
		EmitterType: domclimate.EmitterRadiator, Enabled: true,
	}
	require.NoError(t, svc.SaveZone(ctx, zone))
	eval, err := svc.EvaluateZone(ctx, zone.ID)
	require.NoError(t, err)
	assert.InDelta(t, 20.0, eval.CurrentTemp, 0.01)
	require.Len(t, bus.published, 1)
	params := bus.published[0].Payload.(map[string]any)["params"].(map[string]any)
	assert.InDelta(t, eval.CalculatedSetpoint, params["temperature"], 0.01)
}

func TestPredictiveService_RefusesCommandWhenConfiguredWindowSensorIsUnavailable(t *testing.T) {
	ctx := context.Background()
	repo := newMockPredictiveRepo()
	bus := &mockEventBus{}
	entities := &mockClimateEntityRepo{items: map[string]*entity.Entity{
		"sensor-room": {
			ID: "sensor-room", EntityKey: "sensor.room_temperature", Domain: "sensor",
			State: "19.5", Available: true, UnitOfMeasurement: "°C",
		},
		"window-room": {
			ID: "window-room", EntityKey: "binary_sensor.window", Domain: "binary_sensor",
			State: "off", Available: false,
		},
		"climate-room": {
			ID: "climate-room", EntityKey: "climate.room", Domain: "climate",
			State: "heat", Available: true,
		},
	}}
	svc := appclimate.NewPredictiveService(repo, entities, appweather.NewClient(), bus, nil)
	zone := &domclimate.PredictiveZoneConfig{
		ID: "window-zone", Name: "Room", TRVEntityKey: "climate.room",
		TempSensorKey: "sensor.room_temperature", WindowSensorKey: "binary_sensor.window",
		TargetTemperature: 21, EmitterType: domclimate.EmitterRadiator, Enabled: true,
	}
	require.NoError(t, svc.SaveZone(ctx, zone))
	_, err := svc.EvaluateZone(ctx, zone.ID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "window sensor")
	assert.Empty(t, bus.published)
}

func TestPredictiveService_PropagatesCommandDispatchFailure(t *testing.T) {
	ctx := context.Background()
	repo := newMockPredictiveRepo()
	bus := &mockEventBus{publishErr: errors.New("event bus unavailable")}
	entities := &mockClimateEntityRepo{items: map[string]*entity.Entity{
		"sensor-room": {
			ID: "sensor-room", EntityKey: "sensor.room_temperature", Domain: "sensor",
			State: "19.5", Available: true, UnitOfMeasurement: "°C",
		},
		"climate-room": {
			ID: "climate-room", EntityKey: "climate.room", Domain: "climate",
			State: "heat", Available: true,
		},
	}}
	svc := appclimate.NewPredictiveService(repo, entities, appweather.NewClient(), bus, nil)
	zone := &domclimate.PredictiveZoneConfig{
		ID: "dispatch-error-zone", Name: "Room", TRVEntityKey: "climate.room",
		TempSensorKey: "sensor.room_temperature", TargetTemperature: 21,
		EmitterType: domclimate.EmitterRadiator, Enabled: true,
	}
	require.NoError(t, svc.SaveZone(ctx, zone))
	_, err := svc.EvaluateZone(ctx, zone.ID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "event bus unavailable")
}

func TestPredictiveService_SkipsRedundantThermostatSetpoint(t *testing.T) {
	ctx := context.Background()
	repo := newMockPredictiveRepo()
	bus := &mockEventBus{}
	zone := &domclimate.PredictiveZoneConfig{
		ID: "no-op-zone", Name: "Room", TRVEntityKey: "climate.room",
		TempSensorKey: "sensor.room_temperature", TargetTemperature: 21,
		EmitterType: domclimate.EmitterRadiator, Enabled: true,
	}
	expected := domclimate.EvaluateZone(zone, 19.5, 50, 1013.25, 0, false, nil).CalculatedSetpoint
	entities := &mockClimateEntityRepo{items: map[string]*entity.Entity{
		"sensor-room": {
			ID: "sensor-room", EntityKey: "sensor.room_temperature", Domain: "sensor",
			State: "19.5", Available: true, UnitOfMeasurement: "°C",
		},
		"climate-room": {
			ID: "climate-room", EntityKey: "climate.room", Domain: "climate",
			State: "heat", Available: true,
			Attributes: fmt.Sprintf(`{"min_temp":5,"max_temp":35,"target_temperature":%.1f}`, expected),
		},
	}}
	svc := appclimate.NewPredictiveService(repo, entities, appweather.NewClient(), bus, nil)
	require.NoError(t, svc.SaveZone(ctx, zone))
	eval, err := svc.EvaluateZone(ctx, zone.ID)
	require.NoError(t, err)
	assert.InDelta(t, expected, eval.CalculatedSetpoint, 0.01)
	assert.Empty(t, bus.published, "unchanged setpoint should not produce a redundant device command")
}

func TestPredictiveService_RejectsNonClimateTarget(t *testing.T) {
	ctx := context.Background()
	repo := newMockPredictiveRepo()
	bus := &mockEventBus{}
	entities := &mockClimateEntityRepo{items: map[string]*entity.Entity{
		"sensor-room": {
			ID: "sensor-room", EntityKey: "sensor.room_temperature", Domain: "sensor",
			State: "19.5", Available: true, UnitOfMeasurement: "°C",
		},
		"switch-room": {
			ID: "switch-room", EntityKey: "switch.heater", Domain: "switch",
			State: "off", Available: true,
		},
	}}
	svc := appclimate.NewPredictiveService(repo, entities, appweather.NewClient(), bus, nil)
	zone := &domclimate.PredictiveZoneConfig{
		ID: "invalid-target-zone", Name: "Room", TRVEntityKey: "switch.heater",
		TempSensorKey: "sensor.room_temperature", TargetTemperature: 21,
		EmitterType: domclimate.EmitterRadiator, Enabled: true,
	}
	require.NoError(t, svc.SaveZone(ctx, zone))
	_, err := svc.EvaluateZone(ctx, zone.ID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not a climate entity")
	assert.Empty(t, bus.published)
}

func TestPredictiveService_AppliesAwaySetpointWhenPresenceIsOff(t *testing.T) {
	ctx := context.Background()
	repo := newMockPredictiveRepo()
	bus := &mockEventBus{}
	entities := &mockClimateEntityRepo{items: map[string]*entity.Entity{
		"room-temp": {
			ID: "room-temp", EntityKey: "sensor.room_temperature", Domain: "sensor",
			State: "19.5", Available: true, UnitOfMeasurement: "°C",
		},
		"presence": {
			ID: "presence", EntityKey: "binary_sensor.room_presence", Domain: "binary_sensor",
			State: "off", Available: true,
		},
		"thermostat": {
			ID: "thermostat", EntityKey: "climate.room", Domain: "climate",
			State: "heat", Available: true, Attributes: `{"min_temp":5,"max_temp":30}`,
		},
	}}
	svc := appclimate.NewPredictiveService(repo, entities, appweather.NewClient(), bus, nil)
	zone := &domclimate.PredictiveZoneConfig{
		ID: "presence-zone", Name: "Room", TRVEntityKey: "climate.room",
		TempSensorKey: "sensor.room_temperature", PresenceSensorKey: "binary_sensor.room_presence",
		TargetTemperature: 21, AwayTemperature: 16.5, Enabled: true,
	}
	require.NoError(t, svc.SaveZone(ctx, zone))

	eval, err := svc.EvaluateZone(ctx, zone.ID)
	require.NoError(t, err)
	assert.Equal(t, "eco", eval.Mode)
	assert.Equal(t, 16.5, eval.TargetTemp)
	assert.Equal(t, 16.5, eval.CalculatedSetpoint)
}

func TestPredictiveService_UnknownWindowStateFailsClosed(t *testing.T) {
	ctx := context.Background()
	repo := newMockPredictiveRepo()
	bus := &mockEventBus{}
	entities := &mockClimateEntityRepo{items: map[string]*entity.Entity{
		"room-temp": {
			ID: "room-temp", EntityKey: "sensor.room_temp", Domain: "sensor",
			State: "19.5", Available: true, UnitOfMeasurement: "°C",
		},
		"window": {
			ID: "window", EntityKey: "binary_sensor.window", Domain: "binary_sensor",
			State: "unknown", Available: true,
		},
		"thermostat": {
			ID: "thermostat", EntityKey: "climate.room", Domain: "climate",
			State: "heat", Available: true, Attributes: `{"min_temp":5,"max_temp":30,"target_temperature":20}`,
		},
	}}
	svc := appclimate.NewPredictiveService(repo, entities, nil, bus, nil)
	zone := &domclimate.PredictiveZoneConfig{
		ID: "window-unknown", Name: "Camera", TRVEntityKey: "climate.room",
		TempSensorKey: "sensor.room_temp", WindowSensorKey: "binary_sensor.window",
		TargetTemperature: 21, WindowAreaSqm: 2, ThermalInertiaHours: 2, Enabled: true,
	}
	require.NoError(t, svc.SaveZone(ctx, zone))

	_, err := svc.EvaluateZone(ctx, zone.ID)
	require.ErrorContains(t, err, "unrecognized state")
	assert.Empty(t, bus.published, "an unknown window state must never dispatch a heating command")
}

func TestPredictiveService_RejectsInvalidThermalTrainingSamples(t *testing.T) {
	ctx := context.Background()
	repo := newMockPredictiveRepo()
	zone := &domclimate.PredictiveZoneConfig{
		ID: "training-zone", Name: "Camera", TRVEntityKey: "climate.room",
		TempSensorKey: "sensor.room_temp", TargetTemperature: 21,
		WindowAreaSqm: 2, ThermalInertiaHours: 2,
	}
	require.NoError(t, repo.Save(ctx, zone))
	svc := appclimate.NewPredictiveService(repo, nil, nil, &mockEventBus{}, nil)

	valid := domclimate.ThermalCycleObservation{
		ZoneID: zone.ID, CycleType: "heating", StartTemp: 19, EndTemp: 20,
		AvgOutdoorTemp: 8, SolarRadiation: 200, DurationMinutes: 60,
		ObservedAt: time.Now().UTC(),
	}
	cases := []struct {
		name string
		edit func(*domclimate.ThermalCycleObservation)
	}{
		{name: "unknown cycle", edit: func(o *domclimate.ThermalCycleObservation) { o.CycleType = "idle" }},
		{name: "too short", edit: func(o *domclimate.ThermalCycleObservation) { o.DurationMinutes = 5 }},
		{name: "wrong direction", edit: func(o *domclimate.ThermalCycleObservation) { o.EndTemp = 18 }},
		{name: "implausible rate", edit: func(o *domclimate.ThermalCycleObservation) { o.EndTemp = 35 }},
		{name: "non finite reading", edit: func(o *domclimate.ThermalCycleObservation) { o.EndTemp = math.NaN() }},
		{name: "future timestamp", edit: func(o *domclimate.ThermalCycleObservation) { o.ObservedAt = time.Now().Add(time.Hour) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			observation := valid
			tc.edit(&observation)
			_, err := svc.TrainFromCycle(ctx, observation)
			require.Error(t, err)
			assert.Empty(t, repo.profiles, "invalid observations must not create or update a learned profile")
		})
	}
}

func TestPredictiveService_OptimalStartRequiresLiveTemperatureSensor(t *testing.T) {
	ctx := context.Background()
	repo := newMockPredictiveRepo()
	zone := &domclimate.PredictiveZoneConfig{
		ID: "no-live-temp", Name: "Camera", TRVEntityKey: "climate.room",
		TempSensorKey: "sensor.missing", TargetTemperature: 21,
		WindowAreaSqm: 2, ThermalInertiaHours: 2,
	}
	require.NoError(t, repo.Save(ctx, zone))
	svc := appclimate.NewPredictiveService(repo, nil, nil, nil, nil)

	_, err := svc.CalculateOptimalStart(ctx, zone.ID, time.Now().Add(time.Hour), 21)
	require.ErrorContains(t, err, "temperature sensor is required")
	_, err = svc.CalculateCoastDown(ctx, zone.ID, time.Now().Add(time.Hour))
	require.ErrorContains(t, err, "temperature sensor is required")
}

func TestPredictiveService_OptimalStartConvertsFahrenheitSensor(t *testing.T) {
	ctx := context.Background()
	repo := newMockPredictiveRepo()
	zone := &domclimate.PredictiveZoneConfig{
		ID: "fahrenheit-zone", Name: "Camera", TRVEntityKey: "climate.room",
		TempSensorKey: "sensor.room_temp", TargetTemperature: 21,
		WindowAreaSqm: 2, ThermalInertiaHours: 2,
	}
	require.NoError(t, repo.Save(ctx, zone))
	entities := &mockClimateEntityRepo{items: map[string]*entity.Entity{
		"room-temp": {
			ID: "room-temp", EntityKey: "sensor.room_temp", Domain: "sensor",
			State: "68", Available: true, UnitOfMeasurement: "°F",
		},
	}}
	svc := appclimate.NewPredictiveService(repo, entities, nil, nil, nil)

	recommendation, err := svc.CalculateOptimalStart(ctx, zone.ID, time.Now().Add(time.Hour), 21)
	require.NoError(t, err)
	assert.InDelta(t, 20.0, recommendation.CurrentTemp, 0.01)
}
