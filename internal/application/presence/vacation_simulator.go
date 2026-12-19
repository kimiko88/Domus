// Package presence provides smart presence simulation for vacation mode
// and dynamic commute tracking with ETA calculation.
package presence

import (
	"context"
	"errors"
	"hash/fnv"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/domus-hub/domus/internal/domain/events"
	"github.com/google/uuid"
)

var (
	ErrInvalidSimulatedAction   = errors.New("presence: invalid vacation action")
	ErrVacationSimulatorStopped = errors.New("presence: vacation simulator is stopped")
)

const (
	maxVacationJitterMinutes = 180
	vacationExecutionGrace   = 3 * time.Minute
)

// SimulatedAction defines a household habit that may be replayed while the home is unoccupied.
type SimulatedAction struct {
	ID           string         `json:"id"`
	EntityID     string         `json:"entity_id"`
	Command      string         `json:"command"`
	TimeOfDaySec int            `json:"time_of_day_s"`
	JitterMin    int            `json:"jitter_min"` // -1 uses the global vacation jitter; 0 disables jitter.
	DaysOfWeek   []time.Weekday `json:"days_of_week,omitempty"`
	LastExecuted time.Time      `json:"last_executed,omitempty"`
}

// VacationSimulatorConfig configures the smart presence simulator.
type VacationSimulatorConfig struct {
	Enabled       bool
	JitterMinutes int
}

// VacationActionStore is the persistence boundary used to checkpoint successful replays.
type VacationActionStore interface {
	SaveAction(context.Context, SimulatedAction) error
}

// VacationSimulator learns or replays user habits without holding its state lock during I/O.
type VacationSimulator struct {
	mu          sync.RWMutex
	evaluateMu  sync.Mutex
	cfg         VacationSimulatorConfig
	actions     map[string]SimulatedAction
	bus         events.Bus
	store       VacationActionStore
	commandSink func(ctx context.Context, entityID, cmd string) error

	startOnce sync.Once
	stopOnce  sync.Once
	started   atomic.Bool
	shutdown  chan struct{}
	done      chan struct{}
}

// NewVacationSimulator creates an instance of the presence simulator.
func NewVacationSimulator(bus events.Bus, cfg VacationSimulatorConfig) *VacationSimulator {
	if cfg.JitterMinutes < 0 || cfg.JitterMinutes > maxVacationJitterMinutes {
		cfg.JitterMinutes = 15
	}
	return &VacationSimulator{
		cfg:      cfg,
		actions:  make(map[string]SimulatedAction),
		bus:      bus,
		shutdown: make(chan struct{}),
		done:     make(chan struct{}),
	}
}

// WithActionStore attaches durable storage for scheduled habits and their last successful run.
func (v *VacationSimulator) WithActionStore(store VacationActionStore) *VacationSimulator {
	v.mu.Lock()
	v.store = store
	v.mu.Unlock()
	return v
}

// WithCommandSink attaches a direct command dispatcher. When present it replaces event-bus dispatch,
// preventing the same physical command from being sent twice.
func (v *VacationSimulator) WithCommandSink(sink func(ctx context.Context, entityID, cmd string) error) *VacationSimulator {
	v.mu.Lock()
	v.commandSink = sink
	v.mu.Unlock()
	return v
}

// ValidateSimulatedAction checks the inputs before an action is stored or made executable.
func ValidateSimulatedAction(act SimulatedAction) error {
	act.ID = strings.TrimSpace(act.ID)
	act.EntityID = strings.TrimSpace(act.EntityID)
	act.Command = strings.ToLower(strings.TrimSpace(act.Command))
	if act.ID == "" || act.EntityID == "" || len(act.EntityID) > 255 || !strings.Contains(act.EntityID, ".") {
		return ErrInvalidSimulatedAction
	}
	parts := strings.SplitN(act.EntityID, ".", 2)
	if len(parts) != 2 || strings.TrimSpace(parts[1]) == "" {
		return ErrInvalidSimulatedAction
	}
	domain := strings.ToLower(parts[0])
	switch domain {
	case "light", "switch", "media_player":
		switch act.Command {
		case "turn_on", "turn_off", "toggle":
		default:
			return ErrInvalidSimulatedAction
		}
	case "cover":
		switch act.Command {
		case "open", "close":
		default:
			return ErrInvalidSimulatedAction
		}
	default:
		// Vacation routines must never operate locks, alarms, sensors or arbitrary services.
		return ErrInvalidSimulatedAction
	}
	if act.TimeOfDaySec < 0 || act.TimeOfDaySec >= 24*60*60 {
		return ErrInvalidSimulatedAction
	}
	if act.JitterMin < -1 || act.JitterMin > maxVacationJitterMinutes {
		return ErrInvalidSimulatedAction
	}
	seen := make(map[time.Weekday]struct{}, len(act.DaysOfWeek))
	for _, day := range act.DaysOfWeek {
		if day < time.Sunday || day > time.Saturday {
			return ErrInvalidSimulatedAction
		}
		if _, exists := seen[day]; exists {
			return ErrInvalidSimulatedAction
		}
		seen[day] = struct{}{}
	}
	return nil
}

// RegisterAction enrolls a habit for replay during vacation mode.
func (v *VacationSimulator) RegisterAction(act SimulatedAction) error {
	act.EntityID = strings.TrimSpace(act.EntityID)
	act.Command = strings.ToLower(strings.TrimSpace(act.Command))
	if act.ID == "" {
		act.ID = uuid.NewString()
	}
	if err := ValidateSimulatedAction(act); err != nil {
		return err
	}
	act.DaysOfWeek = append([]time.Weekday(nil), act.DaysOfWeek...)

	v.mu.Lock()
	defer v.mu.Unlock()
	if v.started.Load() && isClosed(v.shutdown) {
		return ErrVacationSimulatorStopped
	}
	v.actions[act.ID] = act
	return nil
}

// RemoveAction unregisters a previously configured habit.
func (v *VacationSimulator) RemoveAction(id string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if _, exists := v.actions[id]; !exists {
		return false
	}
	delete(v.actions, id)
	return true
}

// ListActions returns a stable, defensive copy of configured vacation actions.
func (v *VacationSimulator) ListActions() []SimulatedAction {
	v.mu.RLock()
	defer v.mu.RUnlock()
	actions := make([]SimulatedAction, 0, len(v.actions))
	for _, act := range v.actions {
		act.DaysOfWeek = append([]time.Weekday(nil), act.DaysOfWeek...)
		actions = append(actions, act)
	}
	sort.Slice(actions, func(i, j int) bool {
		if actions[i].TimeOfDaySec == actions[j].TimeOfDaySec {
			return actions[i].ID < actions[j].ID
		}
		return actions[i].TimeOfDaySec < actions[j].TimeOfDaySec
	})
	return actions
}

// SetVacationMode enables or disables the simulator.
func (v *VacationSimulator) SetVacationMode(enabled bool) {
	v.mu.Lock()
	v.cfg.Enabled = enabled
	v.mu.Unlock()
	slog.Info("vacation presence simulator state changed", "enabled", enabled)
}

// IsEnabled checks if vacation mode simulation is currently active.
func (v *VacationSimulator) IsEnabled() bool {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.cfg.Enabled
}

// EvaluateNow checks actions due at the supplied local time and executes them once after success.
// Jitter is derived from action ID and calendar date, so every poll on the same day gets the same
// scheduled time. Failed commands remain eligible for retry during a short grace window.
func (v *VacationSimulator) EvaluateNow(ctx context.Context, now time.Time) []SimulatedAction {
	v.evaluateMu.Lock()
	defer v.evaluateMu.Unlock()

	v.mu.RLock()
	if !v.cfg.Enabled {
		v.mu.RUnlock()
		return nil
	}
	actions := make([]SimulatedAction, 0, len(v.actions))
	for _, act := range v.actions {
		act.DaysOfWeek = append([]time.Weekday(nil), act.DaysOfWeek...)
		actions = append(actions, act)
	}
	globalJitter := v.cfg.JitterMinutes
	sink, bus, store := v.commandSink, v.bus, v.store
	v.mu.RUnlock()

	sort.Slice(actions, func(i, j int) bool {
		if actions[i].TimeOfDaySec == actions[j].TimeOfDaySec {
			return actions[i].ID < actions[j].ID
		}
		return actions[i].TimeOfDaySec < actions[j].TimeOfDaySec
	})

	var executed []SimulatedAction
	for _, act := range actions {
		if ctx.Err() != nil {
			break
		}
		if !runsOnWeekday(act, now.Weekday()) || alreadyExecutedOnDate(act.LastExecuted, now) {
			continue
		}

		jitter := act.JitterMin
		if jitter < 0 {
			jitter = globalJitter
		}
		offset := deterministicJitterMinutes(act.ID, now, jitter)
		targetSeconds := act.TimeOfDaySec + offset*60
		if targetSeconds < 0 {
			targetSeconds = 0
		} else if targetSeconds >= 24*60*60 {
			targetSeconds = 24*60*60 - 1
		}
		midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		target := midnight.Add(time.Duration(targetSeconds) * time.Second)
		if now.Before(target) || !now.Before(target.Add(vacationExecutionGrace)) {
			continue
		}

		dispatchCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		var err error
		switch {
		case sink != nil:
			err = sink(dispatchCtx, act.EntityID, act.Command)
		case bus != nil:
			err = publishVacationCommand(dispatchCtx, bus, act)
		default:
			err = errors.New("presence: no vacation command dispatcher is configured")
		}
		cancel()
		if err != nil {
			slog.WarnContext(ctx, "vacation routine command failed; it remains eligible for retry",
				"action_id", act.ID, "entity_id", act.EntityID, "command", act.Command, "error", err)
			continue
		}

		v.mu.Lock()
		current, stillConfigured := v.actions[act.ID]
		if stillConfigured {
			current.LastExecuted = now
			v.actions[act.ID] = current
			act = current
		}
		v.mu.Unlock()
		if !stillConfigured {
			// The routine was removed while its device command was in flight.
			// Do not recreate it by writing a stale checkpoint.
			continue
		}
		if store != nil {
			checkpointCtx, checkpointCancel := context.WithTimeout(context.Background(), 2*time.Second)
			if err := store.SaveAction(checkpointCtx, act); err != nil {
				slog.ErrorContext(checkpointCtx, "vacation action dispatched but its checkpoint could not be persisted",
					"action_id", act.ID, "error", err)
			}
			checkpointCancel()
		}
		slog.InfoContext(ctx, "vacation simulator replayed household routine",
			"action_id", act.ID, "entity_id", act.EntityID, "command", act.Command,
			"scheduled_at", target.Format(time.RFC3339), "jitter_minutes", offset)
		executed = append(executed, act)
	}
	return executed
}

func runsOnWeekday(act SimulatedAction, day time.Weekday) bool {
	if len(act.DaysOfWeek) == 0 {
		return true
	}
	for _, scheduledDay := range act.DaysOfWeek {
		if scheduledDay == day {
			return true
		}
	}
	return false
}

func alreadyExecutedOnDate(last time.Time, now time.Time) bool {
	if last.IsZero() {
		return false
	}
	lastYear, lastMonth, lastDay := last.In(now.Location()).Date()
	nowYear, nowMonth, nowDay := now.Date()
	return lastYear == nowYear && lastMonth == nowMonth && lastDay == nowDay
}

func deterministicJitterMinutes(actionID string, day time.Time, max int) int {
	if max <= 0 {
		return 0
	}
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(actionID + ":" + day.Format("2006-01-02")))
	width := uint32(max*2 + 1)
	return int(hash.Sum32()%width) - max
}

// Start launches the one-minute replay loop and performs one initial due-action check.
func (v *VacationSimulator) Start(ctx context.Context) {
	v.startOnce.Do(func() {
		v.started.Store(true)
		go func() {
			defer close(v.done)
			ticker := time.NewTicker(time.Minute)
			defer ticker.Stop()
			evaluate := func(now time.Time) {
				runCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
				v.EvaluateNow(runCtx, now)
				cancel()
			}
			evaluate(time.Now())
			for {
				select {
				case <-v.shutdown:
					return
				case <-ctx.Done():
					return
				case now := <-ticker.C:
					evaluate(now)
				}
			}
		}()
	})
}

// Stop requests a graceful stop. Wait can be used to await completion.
func (v *VacationSimulator) Stop() {
	v.stopOnce.Do(func() {
		close(v.shutdown)
	})
}

// Wait blocks until the worker has stopped or the caller's context expires.
func (v *VacationSimulator) Wait(ctx context.Context) error {
	if !v.started.Load() {
		return nil
	}
	select {
	case <-v.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func publishVacationCommand(ctx context.Context, bus events.Bus, act SimulatedAction) error {
	return bus.Publish(ctx, events.Event{
		ID:         uuid.NewString(),
		Type:       events.CommandRequested,
		OccurredAt: time.Now().UTC(),
		Source:     "presence.vacation_simulator",
		// act.EntityID is validated to "domain.name" shape: it is the
		// entity_key. Emit the canonical contract (audit C07).
		Payload: events.CommandPayload{
			EntityKey: act.EntityID,
			Service:   act.Command,
		}.Map(map[string]any{
			"simulated": true,
			"action_id": act.ID,
		}),
	})
}

func isClosed(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}
