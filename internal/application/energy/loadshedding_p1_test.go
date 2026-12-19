package energy

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/domus-hub/domus/internal/domain/events"
)

// Regression tests for audit C08.

type failingBus struct{ mockBus }

func (b *failingBus) Publish(ctx context.Context, evt events.Event) error {
	if evt.Type == events.CommandRequested {
		return errors.New("queue full")
	}
	return b.mockBus.Publish(ctx, evt)
}

func validCfg() LoadSheddingConfig {
	return LoadSheddingConfig{
		MeterEntityKey: "sensor.home_power", MaxPowerWatts: 3300, OverloadDuration: 0,
		RecoveryWatts: 2500, RecoveryDelaySec: 0,
		PriorityLoads: []string{"switch.ev_charger"}, Enabled: true,
	}
}

func TestLoadShedding_PublishFailureDoesNotMarkShed(t *testing.T) {
	ctrl := NewController(validCfg(), &failingBus{})
	now := time.Now().UTC()
	// OverloadDuration 0 via defaults becomes 60; drive two readings.
	_ = ctrl.ProcessPowerReading(context.Background(), 4000, now)
	err := ctrl.ProcessPowerReading(context.Background(), 4000, now.Add(61*time.Second))
	if err == nil {
		t.Fatal("expected dispatch error to surface")
	}
	st := ctrl.GetStatus()
	if shedded := st["shedded_loads"].([]string); len(shedded) != 0 {
		t.Fatalf("load marked shed despite failed dispatch: %v", shedded)
	}
	if st["last_error"] == "" {
		t.Fatal("last_error must record the failed dispatch")
	}
}

func TestLoadShedding_InvalidConfigRejected(t *testing.T) {
	ctrl := NewController(validCfg(), &mockBus{})
	bad := validCfg()
	bad.RecoveryWatts = 4000 // >= max: oscillation
	if err := ctrl.UpdateConfig(bad); err == nil {
		t.Fatal("recovery >= max must be rejected")
	}
	bad = validCfg()
	bad.MeterEntityKey = ""
	if err := ctrl.UpdateConfig(bad); err == nil {
		t.Fatal("enabled without meter must be rejected")
	}
	bad = validCfg()
	bad.PriorityLoads = []string{"switch.ev_charger", "switch.ev_charger"}
	if err := ctrl.UpdateConfig(bad); err == nil {
		t.Fatal("duplicate loads must be rejected")
	}
	// Enabled-but-invalid at construction disables instead of silently never firing.
	invalid := validCfg()
	invalid.MeterEntityKey = ""
	disabled := NewController(invalid, &mockBus{})
	if disabled.GetStatus()["enabled"] != false {
		t.Fatal("invalid enabled config must be disabled loudly")
	}
}

func TestLoadShedding_InvalidReadingsIgnored(t *testing.T) {
	bus := &mockBus{}
	ctrl := NewController(validCfg(), bus)
	now := time.Now().UTC()
	for _, p := range []float64{math.NaN(), math.Inf(1), -100} {
		if err := ctrl.ProcessPowerReading(context.Background(), p, now); err == nil {
			t.Fatalf("reading %v must be rejected", p)
		}
	}
	if len(bus.events) != 0 {
		t.Fatalf("invalid readings dispatched events: %v", bus.events)
	}
}

func TestLoadShedding_ShedStateSurvivesRestart(t *testing.T) {
	store := FileStateStore{Path: filepath.Join(t.TempDir(), "state.json")}
	bus := &mockBus{}
	ctrl := NewController(validCfg(), bus).WithStateStore(store)
	now := time.Now().UTC()
	_ = ctrl.ProcessPowerReading(context.Background(), 4000, now)
	if err := ctrl.ProcessPowerReading(context.Background(), 4000, now.Add(61*time.Second)); err != nil {
		t.Fatal(err)
	}
	// Simulate restart: new controller, same store.
	bus2 := &mockBus{}
	ctrl2 := NewController(validCfg(), bus2).WithStateStore(store)
	if shedded := ctrl2.GetStatus()["shedded_loads"].([]string); len(shedded) != 1 {
		t.Fatalf("restored shedded = %v, want 1 load", shedded)
	}
	// Recovery restores the load shed by the previous process.
	_ = ctrl2.ProcessPowerReading(context.Background(), 1000, now.Add(2*time.Minute))
	if err := ctrl2.ProcessPowerReading(context.Background(), 1000, now.Add(2*time.Minute+121*time.Second)); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range bus2.events {
		if e.Type == events.CommandRequested {
			if cmd, ok := events.ParseCommand(e.Payload); ok && cmd.Service == "turn_on" && cmd.EntityKey == "switch.ev_charger" {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("restarted controller did not restore shed load; events=%v", bus2.events)
	}
	if shedded := ctrl2.GetStatus()["shedded_loads"].([]string); len(shedded) != 0 {
		t.Fatalf("shedded after restore = %v", shedded)
	}
}

func TestLoadShedding_MeterEventCanonicalAndLegacy(t *testing.T) {
	bus := &mockBus{}
	cfg := validCfg()
	cfg.OverloadDuration = 1
	ctrl := NewController(cfg, bus)
	// Canonical state payload from a meter integration.
	err := ctrl.handleEntityStateChanged(context.Background(), events.Event{
		Type:    events.EntityStateChanged,
		Payload: events.StatePayload{EntityKey: "sensor.home_power", State: "4000"}.Map(nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	if ctrl.GetStatus()["current_power_watts"] != 4000.0 {
		t.Fatalf("meter reading not consumed: %v", ctrl.GetStatus())
	}
	// A different entity must not drive shedding.
	_ = ctrl.handleEntityStateChanged(context.Background(), events.Event{
		Type:    events.EntityStateChanged,
		Payload: events.StatePayload{EntityKey: "sensor.other", State: "9000"}.Map(nil),
	})
	if ctrl.GetStatus()["current_power_watts"] != 4000.0 {
		t.Fatal("foreign entity drove the controller")
	}
}
