package safety_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/domus-hub/domus/internal/application/safety"
	"github.com/domus-hub/domus/internal/domain/events"
)

type mockActuator struct {
	mu           sync.Mutex
	delay        time.Duration
	failValves   map[string]bool
	closedValves map[string]bool
	openedValves map[string]bool
	closeCount   int64
}

func newMockActuator(delay time.Duration) *mockActuator {
	return &mockActuator{
		delay:        delay,
		failValves:   make(map[string]bool),
		closedValves: make(map[string]bool),
		openedValves: make(map[string]bool),
	}
}

func (m *mockActuator) CloseValve(ctx context.Context, valveID string) error {
	if m.delay > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(m.delay):
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	atomic.AddInt64(&m.closeCount, 1)

	if m.failValves[valveID] {
		return errors.New("hardware bus communication timeout")
	}
	m.closedValves[valveID] = true
	return nil
}

func (m *mockActuator) OpenValve(ctx context.Context, valveID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.openedValves[valveID] = true
	return nil
}

type mockBus struct {
	events []events.Event
	mu     sync.Mutex
}

func (b *mockBus) Publish(ctx context.Context, e events.Event) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.events = append(b.events, e)
	return nil
}

func (b *mockBus) Subscribe(eventType events.EventType, handler events.Handler) func() {
	return func() {}
}

func (b *mockBus) SubscribeAll(handler events.Handler) func() {
	return func() {}
}

func (b *mockBus) Close() error {
	return nil
}

func TestSafeStop_SelectiveShutoffWithDirectActuator(t *testing.T) {
	bus := &mockBus{}
	svc := safety.NewService(bus)
	defer svc.Stop()

	// Hardware actuators simulating real relays responding in 8ms
	actuator := newMockActuator(8 * time.Millisecond)

	// Register 2 water valves and 1 gas valve
	_ = svc.RegisterValve(safety.ValveRegistration{
		ID:        "valve.water_main",
		Type:      safety.ValveWater,
		Name:      "Main Water Supply",
		Location:  "Basement",
		Actuator:  actuator,
		TimeoutMs: 35,
	})
	_ = svc.RegisterValve(safety.ValveRegistration{
		ID:        "valve.water_secondary",
		Type:      safety.ValveWater,
		Name:      "Garden Line",
		Location:  "Outdoors",
		Actuator:  actuator,
		TimeoutMs: 35,
	})
	_ = svc.RegisterValve(safety.ValveRegistration{
		ID:        "valve.gas_main",
		Type:      safety.ValveGas,
		Name:      "Main Methane Meter",
		Location:  "Utility Closet",
		Actuator:  actuator,
		TimeoutMs: 35,
	})

	// 1. Water leak detected
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	alert := safety.EmergencyAlert{
		ID:           "alert-water-01",
		Hazard:       safety.HazardWaterLeak,
		SourceSensor: "sensor.kitchen_flood",
		Location:     "Kitchen",
		Severity:     "critical",
	}

	result, err := svc.TriggerSafeStop(ctx, alert)
	if err != nil {
		t.Fatalf("unexpected TriggerSafeStop error: %v", err)
	}

	// Mock actuators answer in ~8ms; no sub-50ms product guarantee is claimed.
	if result.DurationMs >= 1000.0 {
		t.Errorf("expected mock actuation to complete promptly, got %.2fms", result.DurationMs)
	}
	if result.Confirmation != "actuator_acknowledged" || result.Simulated {
		t.Errorf("expected acknowledged, non-simulated closure, got %+v", result)
	}
	if !result.Success {
		t.Errorf("expected success, got errors: %v", result.ValvesFailed)
	}
	if len(result.ValvesClosed) != 2 {
		t.Fatalf("expected 2 water valves closed, got %d", len(result.ValvesClosed))
	}

	// Gas valve must NOT have been actuated
	actuator.mu.Lock()
	if actuator.closedValves["valve.gas_main"] {
		t.Errorf("gas valve should not close on water leak")
	}
	if !actuator.closedValves["valve.water_main"] || !actuator.closedValves["valve.water_secondary"] {
		t.Errorf("water valves must be closed")
	}
	actuator.mu.Unlock()

	// Verify latch state
	status := svc.Status()
	if !status.IsLatched {
		t.Errorf("expected safe-stop to be latched")
	}
	if status.ActiveAlert == nil || status.ActiveAlert.ID != "alert-water-01" {
		t.Errorf("expected active alert in status")
	}

	// Reset latch
	if err := svc.ResetEmergency(ctx, "operator-alice", "leak fixed and confirmed dry"); err != nil {
		t.Fatalf("failed to reset emergency: %v", err)
	}

	if svc.Status().IsLatched {
		t.Errorf("expected latch to be cleared after reset")
	}
}

func TestSafeStop_GasLeakClosesGasValves(t *testing.T) {
	bus := &mockBus{}
	svc := safety.NewService(bus)
	defer svc.Stop()

	actuator := newMockActuator(5 * time.Millisecond)

	_ = svc.RegisterValve(safety.ValveRegistration{
		ID:       "valve.water_main",
		Type:     safety.ValveWater,
		Actuator: actuator,
	})
	_ = svc.RegisterValve(safety.ValveRegistration{
		ID:       "valve.gas_main",
		Type:     safety.ValveGas,
		Actuator: actuator,
	})
	_ = svc.RegisterValve(safety.ValveRegistration{
		ID:       "valve.master_safety",
		Type:     safety.ValveGeneral,
		Actuator: actuator,
	})

	ctx := context.Background()
	alert := safety.EmergencyAlert{
		Hazard:       safety.HazardGasLeak,
		SourceSensor: "sensor.boiler_ch4",
	}

	res, err := svc.TriggerSafeStop(ctx, alert)
	if err != nil {
		t.Fatalf("TriggerSafeStop failed: %v", err)
	}

	if len(res.ValvesClosed) != 2 {
		t.Fatalf("expected 2 valves closed (gas + general), got %d: %v", len(res.ValvesClosed), res.ValvesClosed)
	}

	actuator.mu.Lock()
	if actuator.closedValves["valve.water_main"] {
		t.Errorf("water valve should not be closed on gas leak")
	}
	if !actuator.closedValves["valve.gas_main"] {
		t.Errorf("gas valve must be closed on gas leak")
	}
	if !actuator.closedValves["valve.master_safety"] {
		t.Errorf("general safety valve must be closed on gas leak")
	}
	actuator.mu.Unlock()
}

func TestSafeStop_PartialHardwareFailureIsolation(t *testing.T) {
	bus := &mockBus{}
	svc := safety.NewService(bus)
	defer svc.Stop()

	actuator := newMockActuator(5 * time.Millisecond)
	actuator.failValves["valve.broken"] = true

	_ = svc.RegisterValve(safety.ValveRegistration{
		ID:       "valve.healthy",
		Type:     safety.ValveWater,
		Actuator: actuator,
	})
	_ = svc.RegisterValve(safety.ValveRegistration{
		ID:       "valve.broken",
		Type:     safety.ValveWater,
		Actuator: actuator,
	})

	ctx := context.Background()
	res, err := svc.TriggerSafeStop(ctx, safety.EmergencyAlert{
		Hazard: safety.HazardWaterLeak,
	})
	if err != nil {
		t.Fatalf("TriggerSafeStop failed: %v", err)
	}

	if res.Success {
		t.Errorf("expected failure when broken valve fails")
	}
	if len(res.ValvesClosed) != 1 || res.ValvesClosed[0] != "valve.healthy" {
		t.Errorf("healthy valve should have closed regardless: %v", res.ValvesClosed)
	}
	if _, ok := res.ValvesFailed["valve.broken"]; !ok {
		t.Errorf("broken valve should be reported in ValvesFailed")
	}
}

func TestSafeStop_FastChannel(t *testing.T) {
	bus := &mockBus{}
	svc := safety.NewService(bus)
	defer svc.Stop()

	actuator := newMockActuator(2 * time.Millisecond)
	_ = svc.RegisterValve(safety.ValveRegistration{
		ID:       "valve.water_fast",
		Type:     safety.ValveWater,
		Actuator: actuator,
	})

	fastCh := svc.FastChannel()
	fastCh <- safety.EmergencyAlert{
		ID:     "fast-alert-01",
		Hazard: safety.HazardWaterLeak,
	}

	// Allow fast channel worker to process
	time.Sleep(50 * time.Millisecond)

	status := svc.Status()
	if !status.IsLatched {
		t.Errorf("expected system to be latched after fast channel alert")
	}
	if status.ActiveAlert == nil || status.ActiveAlert.ID != "fast-alert-01" {
		t.Errorf("expected fast-alert-01 to be active")
	}
}

func collectEmergencyNotifications(bus *mockBus) []events.Event {
	bus.mu.Lock()
	defer bus.mu.Unlock()
	result := make([]events.Event, 0)
	for _, event := range bus.events {
		if event.Type == events.NotificationCreated && event.Source == "safety.escalation" {
			result = append(result, event)
		}
	}
	return result
}

func waitForEmergencyNotifications(t *testing.T, bus *mockBus, expected int) []events.Event {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		notifications := collectEmergencyNotifications(bus)
		if len(notifications) >= expected {
			return notifications
		}
		time.Sleep(2 * time.Millisecond)
	}
	return collectEmergencyNotifications(bus)
}

func emergencyNotificationPayload(t *testing.T, event events.Event) map[string]any {
	t.Helper()
	payload, ok := event.Payload.(map[string]any)
	if !ok {
		t.Fatalf("emergency notification payload must be map[string]any, got %T: %#v", event.Payload, event.Payload)
	}
	return payload
}

func TestSafeStop_EscalatesFamilyNotificationsUntilReset(t *testing.T) {
	bus := &mockBus{}
	svc := safety.NewService(bus).WithEscalationDelays(10*time.Millisecond, 15*time.Millisecond)
	defer svc.Stop()

	_, err := svc.TriggerSafeStop(context.Background(), safety.EmergencyAlert{
		ID: "alert-escalation-1", Hazard: safety.HazardGasLeak,
		SourceSensor: "sensor.gas", Location: "Locale tecnico", Severity: "critical",
	})
	if err != nil {
		t.Fatalf("TriggerSafeStop failed: %v", err)
	}

	notifications := waitForEmergencyNotifications(t, bus, 3)
	if len(notifications) != 3 {
		t.Fatalf("expected initial and two escalation notifications, got %d", len(notifications))
	}
	first := emergencyNotificationPayload(t, notifications[0])
	if first["broadcast_family"] != true || first["emergency_id"] != "alert-escalation-1" {
		t.Fatalf("initial emergency notice was not addressed to the family: %#v", first)
	}
	if first["escalated"] != false {
		t.Fatalf("first emergency notice must not be marked as an escalation: %#v", first)
	}
	for i := 1; i < len(notifications); i++ {
		payload := emergencyNotificationPayload(t, notifications[i])
		if payload["escalated"] != true {
			t.Fatalf("notice %d must be an escalation: %#v", i, payload)
		}
		if payload["emergency_id"] != "alert-escalation-1" {
			t.Fatalf("escalation was attached to the wrong incident: %#v", payload)
		}
	}

	if err := svc.ResetEmergency(context.Background(), "operator", "incident checked"); err != nil {
		t.Fatalf("ResetEmergency failed: %v", err)
	}
}

func TestSafeStop_ResetStopsPendingEscalations(t *testing.T) {
	bus := &mockBus{}
	svc := safety.NewService(bus).WithEscalationDelays(80 * time.Millisecond)
	defer svc.Stop()

	_, err := svc.TriggerSafeStop(context.Background(), safety.EmergencyAlert{
		ID: "alert-escalation-reset", Hazard: safety.HazardWaterLeak,
		SourceSensor: "sensor.water", Location: "Cucina", Severity: "critical",
	})
	if err != nil {
		t.Fatalf("TriggerSafeStop failed: %v", err)
	}
	notifications := waitForEmergencyNotifications(t, bus, 1)
	if len(notifications) != 1 {
		t.Fatalf("expected initial emergency notice, got %d", len(notifications))
	}
	if err := svc.ResetEmergency(context.Background(), "operator", "area verified safe"); err != nil {
		t.Fatalf("ResetEmergency failed: %v", err)
	}
	time.Sleep(120 * time.Millisecond)
	notifications = collectEmergencyNotifications(bus)
	if len(notifications) != 1 {
		t.Fatalf("expected no escalation after reset, got %d notifications", len(notifications))
	}
}

func TestSafeStop_NoActuatorFailsClosed(t *testing.T) {
	bus := &mockBus{}
	svc := safety.NewService(bus)
	defer svc.Stop()

	// Registration without a real actuator/entity binding is rejected.
	if err := svc.RegisterValve(safety.ValveRegistration{ID: "valve.unbound", Type: safety.ValveWater}); err == nil {
		t.Fatal("registering a valve without actuator/entity_key must fail")
	}
	// The simulated loopback actuator is rejected too.
	if err := svc.RegisterValve(safety.ValveRegistration{ID: "valve.sim", Type: safety.ValveWater, Actuator: &safety.DefaultLoopbackActuator{}}); err == nil {
		t.Fatal("registering a simulated actuator must fail")
	}
	if !svc.Status().Degraded {
		t.Fatal("status must be degraded with no actuable valve")
	}

	// Trigger with nothing to shut off is a failure, never a success.
	res, err := svc.TriggerSafeStop(context.Background(), safety.EmergencyAlert{Hazard: safety.HazardWaterLeak})
	if err != nil {
		t.Fatalf("TriggerSafeStop error: %v", err)
	}
	if res.Success || res.Simulated || len(res.ValvesClosed) != 0 || res.FailureReason == "" {
		t.Fatalf("expected fail-closed result, got %+v", res)
	}
}

func TestSafeStop_EntityKeyDispatchesRealCommandUnconfirmed(t *testing.T) {
	bus := &mockBus{}
	svc := safety.NewService(bus)
	defer svc.Stop()

	if err := svc.RegisterValve(safety.ValveRegistration{
		ID: "valve.water_main", Type: safety.ValveWater, EntityKey: "switch.water_valve",
	}); err != nil {
		t.Fatalf("RegisterValve: %v", err)
	}
	res, err := svc.TriggerSafeStop(context.Background(), safety.EmergencyAlert{Hazard: safety.HazardWaterLeak})
	if err != nil {
		t.Fatalf("TriggerSafeStop: %v", err)
	}
	if !res.Success || res.Confirmation != "unconfirmed_command_dispatch" {
		t.Fatalf("expected dispatched-unconfirmed success, got %+v", res)
	}
	if len(res.ValvesClosed) != 0 || len(res.ValvesCommanded) != 1 {
		t.Fatalf("dispatch must not be reported as closed: %+v", res)
	}
	bus.mu.Lock()
	defer bus.mu.Unlock()
	found := false
	for _, e := range bus.events {
		if e.Type == events.CommandRequested {
			payload := e.Payload.(map[string]any)
			if payload["entity_key"] == "switch.water_valve" && payload["service"] == "turn_off" {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("expected CommandRequested turn_off for switch.water_valve on the bus")
	}
}
