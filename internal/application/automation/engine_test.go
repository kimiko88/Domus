// Package automation_test provides integration tests for the automation engine runner.
package automation_test

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	appauto "github.com/domus-hub/domus/internal/application/automation"
	"github.com/domus-hub/domus/internal/domain/automation"
	"github.com/domus-hub/domus/internal/domain/device"
	"github.com/domus-hub/domus/internal/domain/entity"
	"github.com/domus-hub/domus/internal/domain/events"
	"github.com/domus-hub/domus/internal/domain/integration"
	"github.com/domus-hub/domus/internal/infrastructure/config"
	"github.com/domus-hub/domus/internal/infrastructure/eventbus"
	"github.com/domus-hub/domus/internal/infrastructure/sqlite"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupEngineTest(t *testing.T) (
	*sqlite.Repositories,
	*eventbus.MemoryBus,
	*appauto.Engine,
	func(),
) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "engine_test.db")

	db, err := sqlite.Open(config.DatabaseConfig{
		Path:          dbPath,
		WALMode:       true,
		BusyTimeoutMs: 5000,
		MaxOpenConns:  1,
	})
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, sqlite.Migrate(ctx, db))

	repos := sqlite.NewRepositories(db)
	bus := eventbus.NewMemoryBus(eventbus.Config{BufferSize: 64, Workers: 2})

	engine := appauto.NewEngine(repos.Automations, repos.Entities, bus)

	cleanup := func() {
		_ = engine.Stop(context.Background())
		bus.Close()
		db.Close()
	}

	return repos, bus, engine, cleanup
}

func TestEngine_ExecutionFlow(t *testing.T) {
	repos, bus, engine, cleanup := setupEngineTest(t)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	now := time.Now().UTC()
	in := &integration.Integration{ID: "in1", Type: "test", Name: "Test", Status: "connected", CreatedAt: now, UpdatedAt: now}
	require.NoError(t, repos.Integrations.Create(ctx, in))
	dev := &device.Device{ID: "dev1", IntegrationID: "in1", ExternalID: "d1", Name: "D1", Online: true, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, repos.Devices.Create(ctx, dev))

	// Motion sensor entity
	sensorEnt := &entity.Entity{
		ID:        uuid.NewString(),
		DeviceID:  dev.ID,
		EntityKey: "binary_sensor.hallway_motion",
		Domain:    "binary_sensor",
		Name:      "Hallway Motion",
		State:     `{"state":false}`,
		Available: true,
	}
	require.NoError(t, repos.Entities.Create(ctx, sensorEnt))

	// Light entity
	lightEnt := &entity.Entity{
		ID:        uuid.NewString(),
		DeviceID:  dev.ID,
		EntityKey: "light.hallway",
		Domain:    "light",
		Name:      "Hallway Light",
		Writable:  true,
		State:     `{"state":"OFF"}`,
		Available: true,
	}
	require.NoError(t, repos.Entities.Create(ctx, lightEnt))

	// Create Automation: When motion == true, turn on light
	auto := &automation.Automation{
		ID:      uuid.NewString(),
		Name:    "Motion Light Auto",
		Enabled: true,
		Triggers: []automation.Trigger{
			{
				Platform:  "state",
				EntityKey: "binary_sensor.hallway_motion",
				To:        "true",
			},
		},
		Actions: []automation.Action{
			{
				Type:            "service",
				Service:         "turn_on",
				TargetEntityKey: "light.hallway",
				Params:          map[string]any{"brightness": 150},
			},
		},
		ExecutionMode: "single",
	}
	require.NoError(t, repos.Automations.Create(ctx, auto))

	// Channel to capture CommandRequested on event bus
	cmdChan := make(chan events.Event, 5)
	unsubCmd := bus.Subscribe(events.CommandRequested, func(c context.Context, e events.Event) error {
		cmdChan <- e
		return nil
	})
	defer unsubCmd()

	// Channel to capture AutomationRunCompleted
	runCompletedChan := make(chan events.Event, 5)
	unsubRun := bus.Subscribe(events.AutomationRunCompleted, func(c context.Context, e events.Event) error {
		runCompletedChan <- e
		return nil
	})
	defer unsubRun()

	require.NoError(t, engine.Start(ctx))

	// Trigger by publishing EntityStateChanged
	err := bus.Publish(ctx, events.Event{
		ID:         uuid.NewString(),
		Type:       events.EntityStateChanged,
		OccurredAt: time.Now().UTC(),
		Source:     "test",
		Payload: map[string]any{
			"entity_key": "binary_sensor.hallway_motion",
			"state":      `{"state":true}`,
		},
	})
	require.NoError(t, err)

	// Verify CommandRequested was emitted
	select {
	case cmdEvt := <-cmdChan:
		payload := cmdEvt.Payload.(map[string]any)
		assert.Equal(t, "light.hallway", payload["entity_key"])
		assert.Equal(t, "turn_on", payload["service"])
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for CommandRequested")
	}

	// Verify AutomationRunCompleted was emitted
	select {
	case runEvt := <-runCompletedChan:
		payload := runEvt.Payload.(map[string]any)
		assert.Equal(t, auto.ID, payload["automation_id"])
		assert.Equal(t, "completed", payload["status"])
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for AutomationRunCompleted")
	}

	// Verify run was recorded in SQLite
	runs, err := repos.Automations.ListRuns(ctx, auto.ID, 5)
	require.NoError(t, err)
	require.Len(t, runs, 1)
	assert.Equal(t, automation.RunStatusCompleted, runs[0].Status)
}

func TestEngine_Cooldown(t *testing.T) {
	repos, bus, engine, cleanup := setupEngineTest(t)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	auto := &automation.Automation{
		ID:              uuid.NewString(),
		Name:            "Cooldown Auto",
		Enabled:         true,
		CooldownSeconds: 60, // 60 seconds cooldown
		Triggers: []automation.Trigger{
			{Platform: "event", EventType: "test.trigger"},
		},
		Actions: []automation.Action{
			{Type: "event", EventType: "test.action_fired"},
		},
		ExecutionMode: "single",
	}
	require.NoError(t, repos.Automations.Create(ctx, auto))

	actionFiredCount := 0
	unsub := bus.Subscribe("test.action_fired", func(c context.Context, e events.Event) error {
		actionFiredCount++
		return nil
	})
	defer unsub()

	require.NoError(t, engine.Start(ctx))

	// First trigger -> should execute
	_ = bus.Publish(ctx, events.Event{Type: "test.trigger", OccurredAt: time.Now()})
	time.Sleep(100 * time.Millisecond)
	assert.Equal(t, 1, actionFiredCount)

	// Second immediate trigger -> blocked by cooldown
	_ = bus.Publish(ctx, events.Event{Type: "test.trigger", OccurredAt: time.Now()})
	time.Sleep(100 * time.Millisecond)
	assert.Equal(t, 1, actionFiredCount, "Second execution must be blocked by cooldown")
}

func TestEngine_TriggerIDAndChoose(t *testing.T) {
	repos, bus, engine, cleanup := setupEngineTest(t)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Automation with multiple triggers and choose action branching
	auto := &automation.Automation{
		ID:      uuid.NewString(),
		Name:    "Multi Trigger Choose Auto",
		Enabled: true,
		Triggers: []automation.Trigger{
			{
				ID:        "motion",
				Platform:  "state",
				EntityKey: "sensor.pir",
				To:        "on",
			},
			{
				ID:        "timeout",
				Platform:  "state",
				EntityKey: "sensor.pir",
				To:        "off",
			},
		},
		Actions: []automation.Action{
			{
				Type: "choose",
				Choose: []automation.ChooseBranch{
					{
						Conditions: []automation.Condition{
							{Condition: "trigger", TriggerID: "motion"},
						},
						Sequence: []automation.Action{
							{Type: "event", EventType: "light.turned_on"},
						},
					},
					{
						Conditions: []automation.Condition{
							{Condition: "trigger", TriggerID: "timeout"},
						},
						Sequence: []automation.Action{
							{Type: "event", EventType: "light.turned_off"},
						},
					},
				},
			},
		},
		ExecutionMode: "parallel",
	}
	require.NoError(t, repos.Automations.Create(ctx, auto))

	var fired []string
	bus.Subscribe("light.turned_on", func(c context.Context, e events.Event) error {
		fired = append(fired, "on")
		return nil
	})
	bus.Subscribe("light.turned_off", func(c context.Context, e events.Event) error {
		fired = append(fired, "off")
		return nil
	})

	require.NoError(t, engine.Start(ctx))

	// 1. Fire motion trigger
	_ = bus.Publish(ctx, events.Event{
		ID:         uuid.NewString(),
		Type:       events.EntityStateChanged,
		OccurredAt: time.Now(),
		Payload: map[string]any{
			"entity_key": "sensor.pir",
			"state":      "on",
		},
	})
	time.Sleep(100 * time.Millisecond)

	// 2. Fire timeout trigger
	_ = bus.Publish(ctx, events.Event{
		ID:         uuid.NewString(),
		Type:       events.EntityStateChanged,
		OccurredAt: time.Now(),
		Payload: map[string]any{
			"entity_key": "sensor.pir",
			"state":      "off",
		},
	})
	time.Sleep(100 * time.Millisecond)

	assert.Contains(t, fired, "on")
	assert.Contains(t, fired, "off")
}

func TestEngine_RestartMode(t *testing.T) {
	repos, bus, engine, cleanup := setupEngineTest(t)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	auto := &automation.Automation{
		ID:            uuid.NewString(),
		Name:          "Restart Delay Auto",
		Enabled:       true,
		ExecutionMode: "restart",
		Triggers: []automation.Trigger{
			{Platform: "event", EventType: "sensor.motion"},
		},
		Actions: []automation.Action{
			{Type: "delay", DelayMs: 250},
			{Type: "event", EventType: "light.off_after_delay"},
		},
	}
	require.NoError(t, repos.Automations.Create(ctx, auto))

	// MemoryBus delivers published events on background workers. Use a channel
	// rather than sharing a counter with the dispatcher goroutines.
	offEvents := make(chan struct{}, 2)
	unsub := bus.Subscribe("light.off_after_delay", func(_ context.Context, _ events.Event) error {
		select {
		case offEvents <- struct{}{}:
		default:
		}
		return nil
	})
	defer unsub()

	require.NoError(t, engine.Start(ctx))

	// Trigger #1 and wait until its run record exists before sending #2. This
	// guarantees the second trigger actually exercises cancellation of a run
	// that has started, rather than racing the event-bus dispatcher.
	require.NoError(t, bus.Publish(ctx, events.Event{Type: "sensor.motion", OccurredAt: time.Now()}))
	firstRunDeadline := time.Now().Add(2 * time.Second)
	firstRunStarted := false
	for time.Now().Before(firstRunDeadline) {
		runs, err := repos.Automations.ListRuns(ctx, auto.ID, 10)
		require.NoError(t, err)
		for _, run := range runs {
			if run.Status == automation.RunStatusRunning {
				firstRunStarted = true
				break
			}
		}
		if firstRunStarted {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	require.True(t, firstRunStarted, "first automation run did not start")
	// Allow the first run to enter its delay action before restarting it.
	time.Sleep(50 * time.Millisecond)

	// Trigger #2 must cancel the first delay and start a fresh 250ms delay.
	require.NoError(t, bus.Publish(ctx, events.Event{Type: "sensor.motion", OccurredAt: time.Now()}))

	// Verify the execution records, which is independent of the asynchronous
	// delivery latency of the event subscriber.
	secondRunDeadline := time.Now().Add(3 * time.Second)
	var failedRun, completedRun bool
	for time.Now().Before(secondRunDeadline) {
		runs, err := repos.Automations.ListRuns(ctx, auto.ID, 10)
		require.NoError(t, err)
		failedRun, completedRun = false, false
		for _, run := range runs {
			failedRun = failedRun || run.Status == automation.RunStatusFailed
			completedRun = completedRun || run.Status == automation.RunStatusCompleted
		}
		if len(runs) == 2 && failedRun && completedRun {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	require.True(t, failedRun, "the first run should be cancelled by restart")
	require.True(t, completedRun, "the second run should complete")
	runs, err := repos.Automations.ListRuns(ctx, auto.ID, 10)
	require.NoError(t, err)
	require.Len(t, runs, 2, "each trigger should create exactly one run")

	// Wait for the action event through the event bus, then ensure the canceled
	// run did not emit a second one.
	select {
	case <-offEvents:
	case <-ctx.Done():
		t.Fatal("timed out waiting for the restarted run to emit its event")
	}
	select {
	case <-offEvents:
		t.Fatal("the canceled run emitted an event after restart")
	case <-time.After(750 * time.Millisecond):
	}
}

func TestEngine_DailyTimeTriggerDispatchesThermostatSetpoint(t *testing.T) {
	repos, bus, engine, cleanup := setupEngineTest(t)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	triggerAt := time.Now().Add(2 * time.Second).Format("15:04:05")
	auto := &automation.Automation{
		ID: uuid.NewString(), Name: "Timed thermostat program", Enabled: true, ExecutionMode: "single",
		Triggers: []automation.Trigger{{ID: "daily", Platform: "time", At: triggerAt}},
		Conditions: []automation.Condition{},
		Actions: []automation.Action{{
			Type: "service", Service: "set_temperature", TargetEntityKey: "climate.living_room",
			Params: map[string]any{"temperature": 21.5},
		}},
	}
	require.NoError(t, repos.Automations.Create(ctx, auto))

	commands := make(chan events.Event, 1)
	unsub := bus.Subscribe(events.CommandRequested, func(_ context.Context, evt events.Event) error {
		select { case commands <- evt: default: }
		return nil
	})
	defer unsub()
	require.NoError(t, engine.Start(ctx))

	select {
	case evt := <-commands:
		payload := evt.Payload.(map[string]any)
		assert.Equal(t, "climate.living_room", payload["entity_key"])
		assert.Equal(t, "set_temperature", payload["service"])
		assert.Equal(t, 21.5, payload["params"].(map[string]any)["temperature"])
	case <-ctx.Done():
		t.Fatal("timed out waiting for daily time trigger to dispatch thermostat setpoint")
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		runs, err := repos.Automations.ListRuns(ctx, auto.ID, 1)
		require.NoError(t, err)
		if len(runs) == 1 && runs[0].Status == automation.RunStatusCompleted {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("scheduled thermostat automation did not complete")
}

func TestEngine_SingleModeAllowsOnlyOneConcurrentRun(t *testing.T) {
	repos, bus, engine, cleanup := setupEngineTest(t)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	auto := &automation.Automation{
		ID: uuid.NewString(), Name: "Single execution guard", Enabled: true,
		ExecutionMode: "single",
		Triggers: []automation.Trigger{{Platform: "event", EventType: "single.guard"}},
		Actions: []automation.Action{
			{Type: "delay", DelayMs: 1000},
			{Type: "event", EventType: "single.guard.completed"},
		},
	}
	require.NoError(t, repos.Automations.Create(ctx, auto))

	completed := make(chan struct{}, 16)
	unsub := bus.Subscribe("single.guard.completed", func(_ context.Context, _ events.Event) error {
		completed <- struct{}{}
		return nil
	})
	defer unsub()
	require.NoError(t, engine.Start(ctx))

	for i := 0; i < 12; i++ {
		require.NoError(t, bus.Publish(ctx, events.Event{Type: "single.guard", OccurredAt: time.Now()}))
	}
	select {
	case <-completed:
	case <-ctx.Done():
		t.Fatal("single automation did not complete")
	}
	select {
	case <-completed:
		t.Fatal("single execution mode ran more than once concurrently")
	case <-time.After(500 * time.Millisecond):
	}
}

func TestEngine_UnknownActionMarksRunFailed(t *testing.T) {
	repos, bus, engine, cleanup := setupEngineTest(t)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	auto := &automation.Automation{
		ID: uuid.NewString(), Name: "Invalid action must fail", Enabled: true,
		ExecutionMode: "single",
		Triggers: []automation.Trigger{{Platform: "event", EventType: "invalid.action.trigger"}},
		Actions: []automation.Action{{Type: "set_temperatur"}},
	}
	require.NoError(t, repos.Automations.Create(ctx, auto))
	require.NoError(t, engine.Start(ctx))
	require.NoError(t, bus.Publish(ctx, events.Event{Type: "invalid.action.trigger", OccurredAt: time.Now()}))

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		runs, err := repos.Automations.ListRuns(ctx, auto.ID, 1)
		require.NoError(t, err)
		if len(runs) == 1 && runs[0].Status == automation.RunStatusFailed {
			assert.Contains(t, runs[0].Log, "unsupported automation action type")
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("invalid automation action did not mark the run as failed")
}


func TestEngine_StopCancelsActiveAndQueuedRuns(t *testing.T) {
	repos, bus, engine, cleanup := setupEngineTest(t)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	auto := &automation.Automation{
		ID: uuid.NewString(), Name: "Queued cancellation", Enabled: true,
		ExecutionMode: "queued",
		Triggers: []automation.Trigger{{Platform: "event", EventType: "queued.cancel"}},
		Actions: []automation.Action{{Type: "delay", DelayMs: 10000}},
	}
	require.NoError(t, repos.Automations.Create(ctx, auto))
	require.NoError(t, engine.Start(ctx))

	require.NoError(t, bus.Publish(ctx, events.Event{Type: "queued.cancel", OccurredAt: time.Now()}))
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		runs, err := repos.Automations.ListRuns(ctx, auto.ID, 10)
		require.NoError(t, err)
		if len(runs) == 1 && runs[0].Status == automation.RunStatusRunning {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	runs, err := repos.Automations.ListRuns(ctx, auto.ID, 10)
	require.NoError(t, err)
	require.Len(t, runs, 1)
	require.Equal(t, automation.RunStatusRunning, runs[0].Status)

	// This invocation must remain queued behind the first one.
	require.NoError(t, bus.Publish(ctx, events.Event{Type: "queued.cancel", OccurredAt: time.Now()}))
	stopCtx, stopCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer stopCancel()
	require.NoError(t, engine.Stop(stopCtx))

	runs, err = repos.Automations.ListRuns(ctx, auto.ID, 10)
	require.NoError(t, err)
	require.Len(t, runs, 1, "queued invocation must not start after shutdown")
	require.Equal(t, automation.RunStatusFailed, runs[0].Status)
	assert.Contains(t, runs[0].Log, "Execution cancelled")
}


func TestEngine_ClimateProfileAppliesAndRestoresTemporarySetpoint(t *testing.T) {
	repos, bus, engine, cleanup := setupEngineTest(t)
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	now := time.Now().UTC()
	in := &integration.Integration{ID: "climate-integration", Type: "test", Name: "Climate", Status: "connected", CreatedAt: now, UpdatedAt: now}
	require.NoError(t, repos.Integrations.Create(ctx, in))
	dev := &device.Device{ID: "climate-device", IntegrationID: in.ID, ExternalID: "climate", Name: "Climate", Online: true, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, repos.Devices.Create(ctx, dev))
	thermostat := &entity.Entity{
		ID: uuid.NewString(), DeviceID: dev.ID, EntityKey: "climate.living_room",
		Domain: "climate", Name: "Living room", Writable: true, Available: true,
		State: `{"state":"heat"}`, Attributes: `{"target_temperature":20,"min_temp":5,"max_temp":30}`,
	}
	require.NoError(t, repos.Entities.Create(ctx, thermostat))

	var commands []float64
	var commandMu sync.Mutex
	unsub := bus.Subscribe(events.CommandRequested, func(_ context.Context, event events.Event) error {
		payload, ok := event.Payload.(map[string]any)
		if !ok { return nil }
		params, ok := payload["params"].(map[string]any)
		if !ok { return nil }
		if temperature, ok := params["temperature"].(float64); ok {
			commandMu.Lock(); commands = append(commands, temperature); commandMu.Unlock()
		}
		return nil
	})
	defer unsub()

	auto := &automation.Automation{
		ID: uuid.NewString(), Name: "Temporary eco profile", Enabled: true,
		Triggers: []automation.Trigger{{Platform:"event", EventType:"climate.profile.test"}},
		Actions: []automation.Action{{Type:"climate_profile", TargetEntityKey:"climate.living_room", Profile:"eco", DurationMinutes:1, Temperature:ptrFloat(18)}},
	}
	// The temporary profile publishes immediately; engine cleanup cancels its
	// one-minute timer so the integration test remains fast.
	require.NoError(t, repos.Automations.Create(ctx, auto))
	require.NoError(t, engine.Start(ctx))
	require.NoError(t, bus.Publish(ctx, events.Event{Type:"climate.profile.test", OccurredAt:time.Now()}))
	deadline:=time.Now().Add(2*time.Second)
	for time.Now().Before(deadline) {
		commandMu.Lock(); count:=len(commands); commandMu.Unlock()
		if count>0 { break }
		time.Sleep(20*time.Millisecond)
	}
	commandMu.Lock()
	require.NotEmpty(t, commands)
	assert.Equal(t, 18.0, commands[0])
	commandMu.Unlock()

	// Stopping the engine cancels the timer and restores the setpoint that was
	// active before the temporary profile.
	require.NoError(t, engine.Stop(ctx))
	restoreDeadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(restoreDeadline) {
		commandMu.Lock()
		restored := len(commands) >= 2
		commandMu.Unlock()
		if restored { break }
		time.Sleep(20 * time.Millisecond)
	}
	commandMu.Lock()
	require.GreaterOrEqual(t, len(commands), 2, "shutdown should publish the previous setpoint")
	assert.Equal(t, 20.0, commands[1])
	commandMu.Unlock()
}

func ptrFloat(v float64) *float64 { return &v }


func TestEngine_ForSecondsRequiresStableStateAndFromTransition(t *testing.T) {
	repos, bus, engine, cleanup := setupEngineTest(t)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()

	fired := make(chan struct{}, 2)
	unsub := bus.Subscribe("test.stable_state_fired", func(_ context.Context, _ events.Event) error {
		select {
		case fired <- struct{}{}:
		default:
		}
		return nil
	})
	defer unsub()

	auto := &automation.Automation{
		ID: "stable-state-trigger",
		Name: "Stable state trigger",
		Enabled: true,
		Triggers: []automation.Trigger{{
			ID: "door-open",
			Platform: "state",
			EntityKey: "binary_sensor.front_door",
			From: "off",
			To: "on",
			ForSeconds: 1,
		}},
		Actions: []automation.Action{{Type: "event", EventType: "test.stable_state_fired"}},
		ExecutionMode: "single",
	}
	require.NoError(t, repos.Automations.Create(ctx, auto))
	require.NoError(t, engine.Start(ctx))

	publish := func(state string) {
		t.Helper()
		require.NoError(t, bus.Publish(ctx, events.Event{
			ID: uuid.NewString(),
			Type: events.EntityStateChanged,
			OccurredAt: time.Now().UTC(),
			Payload: map[string]any{
				"entity_key": "binary_sensor.front_door",
				"state": state,
			},
		}))
	}

	publish("off")
	time.Sleep(100 * time.Millisecond)
	publish("on")
	time.Sleep(250 * time.Millisecond)
	publish("off") // Returning to the prior state must cancel the pending run.
	time.Sleep(1100 * time.Millisecond)
	select {
	case <-fired:
		t.Fatal("automation fired although the target state did not remain stable")
	default:
	}

	publish("on")
	select {
	case <-fired:
	case <-ctx.Done():
		t.Fatal("automation did not fire after the state remained stable for for_seconds")
	}
}
