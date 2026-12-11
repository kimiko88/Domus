package presence

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type vacationStoreStub struct {
	mu      sync.Mutex
	saved   []SimulatedAction
	saveErr error
}

func (s *vacationStoreStub) SaveAction(_ context.Context, action SimulatedAction) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.saveErr != nil {
		return s.saveErr
	}
	action.DaysOfWeek = append([]time.Weekday(nil), action.DaysOfWeek...)
	s.saved = append(s.saved, action)
	return nil
}

func TestVacationSimulator_RetriesFailedRoutineAndCheckpointsOnlySuccess(t *testing.T) {
	now := time.Date(2026, time.October, 20, 20, 0, 0, 0, time.UTC)
	store := &vacationStoreStub{}
	simulator := NewVacationSimulator(nil, VacationSimulatorConfig{
		Enabled: true, JitterMinutes: 0,
	}).WithActionStore(store)

	attempts := 0
	simulator.WithCommandSink(func(context.Context, string, string) error {
		attempts++
		if attempts == 1 {
			return errors.New("temporary device transport failure")
		}
		return nil
	})
	if err := simulator.RegisterAction(SimulatedAction{
		ID: "living-room-light", EntityID: "light.living_room",
		Command: "turn_on", TimeOfDaySec: 20 * 60 * 60, JitterMin: -1,
	}); err != nil {
		t.Fatalf("RegisterAction failed: %v", err)
	}

	if got := simulator.EvaluateNow(context.Background(), now); len(got) != 0 {
		t.Fatalf("failed dispatch must not count as executed: %#v", got)
	}
	if len(store.saved) != 0 {
		t.Fatalf("failed dispatch must not be checkpointed, got %d checkpoints", len(store.saved))
	}

	executed := simulator.EvaluateNow(context.Background(), now.Add(time.Minute))
	if len(executed) != 1 {
		t.Fatalf("expected one successful retry, got %d", len(executed))
	}
	if attempts != 2 {
		t.Fatalf("expected exactly two command attempts, got %d", attempts)
	}
	if executed[0].LastExecuted.IsZero() {
		t.Fatal("successful action must carry an execution timestamp")
	}
	if len(store.saved) != 1 || store.saved[0].LastExecuted.IsZero() {
		t.Fatalf("successful action checkpoint was not saved: %#v", store.saved)
	}

	if got := simulator.EvaluateNow(context.Background(), now.Add(2*time.Minute)); len(got) != 0 {
		t.Fatalf("successful action must not run twice on the same local date: %#v", got)
	}
	if attempts != 2 {
		t.Fatalf("same-day duplicate evaluation sent another command: %d attempts", attempts)
	}
}

func TestVacationSimulator_JitterIsStableForActionAndDate(t *testing.T) {
	date := time.Date(2026, time.October, 20, 0, 0, 0, 0, time.UTC)
	first := deterministicJitterMinutes("habit-1", date, 15)
	second := deterministicJitterMinutes("habit-1", date.Add(19*time.Hour), 15)
	if first != second {
		t.Fatalf("jitter changed during the same date: first=%d second=%d", first, second)
	}
	if first < -15 || first > 15 {
		t.Fatalf("jitter is outside configured range: %d", first)
	}
	if got := deterministicJitterMinutes("habit-1", date, 0); got != 0 {
		t.Fatalf("zero jitter must remain deterministic, got %d", got)
	}
}

func TestVacationSimulator_ValidatesActionAndReturnsDefensiveSortedList(t *testing.T) {
	simulator := NewVacationSimulator(nil, VacationSimulatorConfig{Enabled: true})
	invalid := []SimulatedAction{
		{EntityID: "light.living_room", Command: "unlock", TimeOfDaySec: 10},
		{EntityID: "lock.front_door", Command: "open", TimeOfDaySec: 10},
		{EntityID: "cover.window", Command: "turn_on", TimeOfDaySec: 10},
		{EntityID: "sensor.front_door", Command: "turn_off", TimeOfDaySec: 10},
		{EntityID: "light.living_room", Command: "turn_on", TimeOfDaySec: 24 * 60 * 60},
		{EntityID: "light.living_room", Command: "turn_on", TimeOfDaySec: 10, JitterMin: 181},
		{EntityID: "light.living_room", Command: "turn_on", TimeOfDaySec: 10, DaysOfWeek: []time.Weekday{time.Monday, time.Monday}},
	}
	for i, action := range invalid {
		if err := simulator.RegisterAction(action); !errors.Is(err, ErrInvalidSimulatedAction) {
			t.Errorf("case %d: expected ErrInvalidSimulatedAction, got %v", i, err)
		}
	}

	later := SimulatedAction{
		ID: "later", EntityID: "light.kitchen", Command: "turn_off",
		TimeOfDaySec: 21 * 60 * 60, JitterMin: 0, DaysOfWeek: []time.Weekday{time.Friday},
	}
	earlier := SimulatedAction{
		ID: "earlier", EntityID: "light.living_room", Command: "turn_on",
		TimeOfDaySec: 7 * 60 * 60, JitterMin: 0, DaysOfWeek: []time.Weekday{time.Monday},
	}
	if err := simulator.RegisterAction(later); err != nil {
		t.Fatal(err)
	}
	if err := simulator.RegisterAction(earlier); err != nil {
		t.Fatal(err)
	}

	listed := simulator.ListActions()
	if len(listed) != 2 || listed[0].ID != "earlier" || listed[1].ID != "later" {
		t.Fatalf("actions must be ordered by local time: %#v", listed)
	}
	listed[0].DaysOfWeek[0] = time.Sunday
	if simulator.ListActions()[0].DaysOfWeek[0] != time.Monday {
		t.Fatal("ListActions exposed the internal weekday slice")
	}
	if !simulator.RemoveAction("earlier") || simulator.RemoveAction("missing") {
		t.Fatal("RemoveAction must report whether an action existed")
	}
}

func TestVacationSimulator_RespectsWeekdayAndDisabledMode(t *testing.T) {
	now := time.Date(2026, time.October, 20, 20, 0, 0, 0, time.UTC) // Tuesday
	simulator := NewVacationSimulator(nil, VacationSimulatorConfig{Enabled: false, JitterMinutes: 0})
	var attempts int
	simulator.WithCommandSink(func(context.Context, string, string) error {
		attempts++
		return nil
	})
	if err := simulator.RegisterAction(SimulatedAction{
		ID: "monday-only", EntityID: "light.living_room", Command: "turn_on",
		TimeOfDaySec: 20 * 60 * 60, JitterMin: 0, DaysOfWeek: []time.Weekday{time.Monday},
	}); err != nil {
		t.Fatal(err)
	}
	if got := simulator.EvaluateNow(context.Background(), now); len(got) != 0 || attempts != 0 {
		t.Fatalf("disabled simulator must not execute routines, got %#v attempts=%d", got, attempts)
	}
	simulator.SetVacationMode(true)
	if got := simulator.EvaluateNow(context.Background(), now); len(got) != 0 || attempts != 0 {
		t.Fatalf("Monday-only routine must not execute on Tuesday, got %#v attempts=%d", got, attempts)
	}
}
