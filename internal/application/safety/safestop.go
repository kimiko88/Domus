// Package safety implements safe-stop pipelines for life-safety and property
// hazards (gas leaks, catastrophic water bursts, smoke/fire).
//
// A valve is only ever reported closed/commanded when a real actuator is
// bound to it: either a direct ValveActuator, or an entity_key whose device
// integration receives a turn_off command through the event bus (dispatch is
// explicitly unconfirmed). Valves without an actuator fail closed: they are
// reported in ValvesFailed and Success is false. There is no simulated
// success path and no sub-50ms guarantee.
package safety

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/domus-hub/domus/internal/domain/events"
	"github.com/google/uuid"
)

// HazardType classifies the detected physical hazard.
type HazardType string

const (
	HazardWaterLeak HazardType = "water_leak"
	HazardGasLeak   HazardType = "gas_leak"
	HazardFireSmoke HazardType = "fire_smoke"
	HazardCO        HazardType = "carbon_monoxide"
)

// ValveType defines which physical utility line the actuator controls.
type ValveType string

const (
	ValveWater   ValveType = "water"
	ValveGas     ValveType = "gas"
	ValveGeneral ValveType = "general"
)

// ValveActuator defines the low-level hardware contract required to close
// an emergency shut-off valve directly (e.g. Modbus coil, Zigbee/Z-Wave relay, GPIO pin).
type ValveActuator interface {
	CloseValve(ctx context.Context, valveID string) error
	OpenValve(ctx context.Context, valveID string) error
}

// ErrNoActuator means a valve has no real actuator bound to it. Such a valve
// can never be reported closed.
var ErrNoActuator = errors.New("safety: valve has no real actuator bound (set entity_key to a controllable switch/valve entity)")

// ValveRegistration defines an emergency actuator enrolled in the safe-stop system.
type ValveRegistration struct {
	ID       string    `json:"id"`
	Type     ValveType `json:"type"`
	Name     string    `json:"name"`
	Location string    `json:"location"`
	// EntityKey binds the valve to a controllable entity (e.g.
	// "switch.water_valve"). SafeStop dispatches turn_off/turn_on commands
	// for it through the device-command bus.
	EntityKey string `json:"entity_key,omitempty"`
	// ActuatorKind is derived: "entity_command", "direct" or "none".
	ActuatorKind string        `json:"actuator_kind,omitempty"`
	Actuator     ValveActuator `json:"-"`
	TimeoutMs    int           `json:"timeout_ms"`
}

// EmergencyAlert represents a critical hazard signal received directly from
// a sensor frame, dry contact, or emergency event.
type EmergencyAlert struct {
	ID           string            `json:"id"`
	Hazard       HazardType        `json:"hazard"`
	SourceSensor string            `json:"source_sensor"`
	Location     string            `json:"location"`
	Severity     string            `json:"severity"` // "critical", "warning"
	OccurredAt   time.Time         `json:"occurred_at"`
	Metadata     map[string]string `json:"metadata,omitempty"`
}

// EmergencyResult captures the outcome and timing of the emergency shut-off execution.
type EmergencyResult struct {
	AlertID        string    `json:"alert_id"`
	TriggeredAt    time.Time `json:"triggered_at"`
	CompletedAt    time.Time `json:"completed_at"`
	DurationUs     int64     `json:"duration_us"` // Microseconds
	DurationMs     float64   `json:"duration_ms"` // Milliseconds
	ValvesTargeted int       `json:"valves_targeted"`
	// ValvesClosed lists valves whose direct actuator acknowledged closure.
	ValvesClosed []string `json:"valves_closed"`
	// ValvesCommanded lists valves sent a turn_off command via the device
	// bus; physical closure is not confirmed by dispatch alone.
	ValvesCommanded []string          `json:"valves_commanded,omitempty"`
	ValvesFailed    map[string]string `json:"valves_failed,omitempty"`
	// Confirmation is "actuator_acknowledged", "unconfirmed_command_dispatch"
	// or "none".
	Confirmation  string `json:"confirmation"`
	Simulated     bool   `json:"simulated"`
	FailureReason string `json:"failure_reason,omitempty"`
	// Success means every targeted valve was closed/commanded without error
	// and at least one valve was targeted. See Confirmation for whether
	// physical closure was acknowledged.
	Success bool `json:"success"`
}

// EmergencyStatus represents current safe-stop state for observability and diagnostics.
type EmergencyStatus struct {
	// Degraded is true when no valve is registered or any registered valve
	// has no real actuator bound, so a trigger cannot shut anything off.
	Degraded        bool             `json:"degraded"`
	DegradedReason  string           `json:"degraded_reason,omitempty"`
	IsLatched       bool             `json:"is_latched"`
	ActiveAlert     *EmergencyAlert  `json:"active_alert,omitempty"`
	RegisteredCount int              `json:"registered_count"`
	RegisteredLines []string         `json:"registered_lines"`
	LastResult      *EmergencyResult `json:"last_result,omitempty"`
}

// SafetyRepository defines SQLite persistence for emergency valves and incidents.
type SafetyRepository interface {
	SaveValve(ctx context.Context, v ValveRegistration) error
	ListValves(ctx context.Context) ([]ValveRegistration, error)
	DeleteValve(ctx context.Context, id string) error
	RecordIncident(ctx context.Context, alert EmergencyAlert, result EmergencyResult) error
	ListIncidents(ctx context.Context, limit int) ([]map[string]any, error)
	ClearIncident(ctx context.Context, alertID, clearedBy, reason string) error
}

// Service manages enrolled emergency shut-off actuators and coordinates
// deterministic out-of-band safe-stop execution.
type Service struct {
	mu               sync.RWMutex
	valves           map[string]ValveRegistration
	repo             SafetyRepository
	isLatched        bool
	activeAlert      *EmergencyAlert
	lastResult       *EmergencyResult
	bus              events.Bus
	fastQueue        chan EmergencyAlert
	shutdownCh       chan struct{}
	stopOnce         sync.Once
	escalationDelays []time.Duration
}

// NewService instantiates a SafeStop Service.
func NewService(bus events.Bus) *Service {
	s := &Service{
		valves:           make(map[string]ValveRegistration),
		bus:              bus,
		fastQueue:        make(chan EmergencyAlert, 128),
		shutdownCh:       make(chan struct{}),
		escalationDelays: []time.Duration{time.Minute, 2 * time.Minute, 2 * time.Minute},
	}

	go s.fastQueueWorker()
	return s
}

// DefaultLoopbackActuator is kept only for source compatibility. It is a
// simulated actuator and therefore always fails closed: a simulated closure
// must never be reported as a real one.
type DefaultLoopbackActuator struct{}

func (d *DefaultLoopbackActuator) CloseValve(ctx context.Context, valveID string) error {
	return ErrNoActuator
}

func (d *DefaultLoopbackActuator) OpenValve(ctx context.Context, valveID string) error {
	return ErrNoActuator
}

// BusValveActuator commands a valve entity through the normal device-command
// bus (the same CommandRequested contract automations and the UI use).
// Publish success means the command was dispatched to the device layer; it
// is not a physical closure confirmation.
type BusValveActuator struct {
	Bus       events.Bus
	EntityKey string
}

func (a *BusValveActuator) command(ctx context.Context, valveID, service string) error {
	if a == nil || a.Bus == nil || strings.TrimSpace(a.EntityKey) == "" {
		return ErrNoActuator
	}
	return a.Bus.Publish(ctx, events.Event{
		ID:         uuid.NewString(),
		Type:       events.CommandRequested,
		OccurredAt: time.Now().UTC(),
		Source:     "safety.safe_stop",
		Payload: map[string]any{
			"entity_key": a.EntityKey,
			"service":    service,
			"params":     map[string]any{},
			"valve_id":   valveID,
		},
	})
}

func (a *BusValveActuator) CloseValve(ctx context.Context, valveID string) error {
	return a.command(ctx, valveID, "turn_off")
}

func (a *BusValveActuator) OpenValve(ctx context.Context, valveID string) error {
	return a.command(ctx, valveID, "turn_on")
}

func actuatorKind(v ValveRegistration) string {
	if v.Actuator == nil {
		return "none"
	}
	if _, ok := v.Actuator.(*BusValveActuator); ok {
		return "entity_command"
	}
	if _, ok := v.Actuator.(*DefaultLoopbackActuator); ok {
		return "none"
	}
	return "direct"
}

// WithEscalationDelays configures the time between family-wide emergency notices.
// Delays are relative to the preceding notice. Non-positive values are ignored.
func (s *Service) WithEscalationDelays(delays ...time.Duration) *Service {
	valid := make([]time.Duration, 0, len(delays))
	for _, delay := range delays {
		if delay > 0 {
			valid = append(valid, delay)
		}
	}
	s.mu.Lock()
	s.escalationDelays = valid
	s.mu.Unlock()
	return s
}

// WithRepository connects SQLite database persistence and preloads configured emergency valves.
func (s *Service) WithRepository(repo SafetyRepository) *Service {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.repo = repo
	if repo != nil {
		if valves, err := repo.ListValves(context.Background()); err == nil {
			for _, v := range valves {
				// Persisted valves only get an actuator from a stored
				// entity_key binding. Legacy rows without one stay
				// actuator-less and fail closed on trigger.
				if v.Actuator == nil && strings.TrimSpace(v.EntityKey) != "" && s.bus != nil {
					v.Actuator = &BusValveActuator{Bus: s.bus, EntityKey: v.EntityKey}
				}
				v.ActuatorKind = actuatorKind(v)
				s.valves[v.ID] = v
			}
		}
	}
	return s
}

// FastChannel returns the direct, non-blocking ingestion channel for hardware interrupt routines.
func (s *Service) FastChannel() chan<- EmergencyAlert {
	return s.fastQueue
}

// RegisterValve enrolls an emergency valve actuator.
func (s *Service) RegisterValve(v ValveRegistration) error {
	if v.ID == "" {
		return errors.New("valve ID cannot be empty")
	}
	switch v.Type {
	case ValveWater, ValveGas, ValveGeneral:
	default:
		return fmt.Errorf("safety: unsupported valve type %q", v.Type)
	}
	v.EntityKey = strings.TrimSpace(v.EntityKey)
	if v.Actuator == nil && v.EntityKey != "" {
		if s.bus == nil {
			return fmt.Errorf("%w: no event bus to command entity %q", ErrNoActuator, v.EntityKey)
		}
		v.Actuator = &BusValveActuator{Bus: s.bus, EntityKey: v.EntityKey}
	}
	if actuatorKind(v) == "none" {
		return ErrNoActuator
	}
	if v.TimeoutMs <= 0 {
		v.TimeoutMs = 2000
	}
	v.ActuatorKind = actuatorKind(v)

	s.mu.Lock()
	previous, hadPrevious := s.valves[v.ID]
	s.valves[v.ID] = v
	repo := s.repo
	s.mu.Unlock()

	if repo != nil {
		if err := repo.SaveValve(context.Background(), v); err != nil {
			s.mu.Lock()
			if hadPrevious {
				s.valves[v.ID] = previous
			} else {
				delete(s.valves, v.ID)
			}
			s.mu.Unlock()
			return fmt.Errorf("safety: persist valve %q: %w", v.ID, err)
		}
	}

	slog.Info("emergency valve registered", "id", v.ID, "type", v.Type, "location", v.Location, "entity_key", v.EntityKey, "actuator_kind", v.ActuatorKind)
	return nil
}

// UnregisterValve removes a valve from emergency safe-stop.
func (s *Service) UnregisterValve(valveID string) {
	s.mu.Lock()
	delete(s.valves, valveID)
	repo := s.repo
	s.mu.Unlock()

	if repo != nil {
		_ = repo.DeleteValve(context.Background(), valveID)
	}
}

// ListValves returns all currently registered emergency valves.
func (s *Service) ListValves(ctx context.Context) ([]ValveRegistration, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	res := make([]ValveRegistration, 0, len(s.valves))
	for _, v := range s.valves {
		res = append(res, v)
	}
	return res, nil
}

// ListIncidents queries historical emergency incidents from persistence.
func (s *Service) ListIncidents(ctx context.Context, limit int) ([]map[string]any, error) {
	s.mu.RLock()
	repo := s.repo
	s.mu.RUnlock()
	if repo != nil {
		return repo.ListIncidents(ctx, limit)
	}
	return []map[string]any{}, nil
}

// TriggerSafeStop executes immediate parallel shut-off across all relevant valves,
// bypassing standard queues, and latches the emergency state.
func (s *Service) TriggerSafeStop(ctx context.Context, alert EmergencyAlert) (EmergencyResult, error) {
	start := time.Now()

	if alert.ID == "" {
		alert.ID = uuid.NewString()
	}
	if alert.OccurredAt.IsZero() {
		alert.OccurredAt = start
	}

	s.mu.Lock()
	s.isLatched = true
	alertCopy := alert
	s.activeAlert = &alertCopy

	// Determine matching valves
	var targets []ValveRegistration
	for _, v := range s.valves {
		if shouldShutValve(alert.Hazard, v.Type) {
			targets = append(targets, v)
		}
	}
	s.mu.Unlock()

	slog.Warn("EMERGENCY SAFE-STOP TRIGGERED",
		"alert_id", alert.ID,
		"hazard", alert.Hazard,
		"source", alert.SourceSensor,
		"target_valves", len(targets),
	)

	res := EmergencyResult{
		AlertID:        alert.ID,
		TriggeredAt:    start,
		ValvesTargeted: len(targets),
		ValvesClosed:   []string{},
		ValvesFailed:   make(map[string]string),
		Confirmation:   "none",
		Simulated:      false,
	}
	if len(targets) == 0 {
		res.FailureReason = "no registered valve with a real actuator matches this hazard; nothing was shut off"
	}

	if len(targets) > 0 {
		var wg sync.WaitGroup
		var mu sync.Mutex

		for _, v := range targets {
			wg.Add(1)
			go func(reg ValveRegistration) {
				defer wg.Done()

				timeout := reg.TimeoutMs
				if timeout <= 0 {
					timeout = 2000
				}
				vCtx, vCancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Millisecond)
				defer vCancel()

				var err error
				if reg.Actuator == nil {
					err = ErrNoActuator
				} else {
					err = reg.Actuator.CloseValve(vCtx, reg.ID)
				}

				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					res.ValvesFailed[reg.ID] = err.Error()
					slog.Error("failed to actuate emergency valve", "valve_id", reg.ID, "error", err)
				} else if actuatorKind(reg) == "entity_command" {
					// Dispatch only: never claim the valve physically closed.
					res.ValvesCommanded = append(res.ValvesCommanded, reg.ID)
					slog.Warn("emergency valve turn_off dispatched (unconfirmed)", "valve_id", reg.ID, "entity_key", reg.EntityKey)
				} else {
					res.ValvesClosed = append(res.ValvesClosed, reg.ID)
					slog.Info("emergency valve actuator acknowledged closure", "valve_id", reg.ID)
				}
			}(v)
		}

		wg.Wait()
	}

	completed := time.Now()
	res.CompletedAt = completed
	duration := completed.Sub(start)
	res.DurationUs = duration.Microseconds()
	res.DurationMs = float64(duration.Microseconds()) / 1000.0
	res.Success = len(targets) > 0 && len(res.ValvesFailed) == 0
	if res.Success && len(res.ValvesCommanded) > 0 {
		res.Confirmation = "unconfirmed_command_dispatch"
	} else if res.Success {
		res.Confirmation = "actuator_acknowledged"
	}
	if !res.Success && res.FailureReason == "" {
		res.FailureReason = "one or more targeted valves could not be actuated; see valves_failed"
	}

	s.mu.Lock()
	resCopy := res
	s.lastResult = &resCopy
	repo := s.repo
	s.mu.Unlock()

	if repo != nil {
		_ = repo.RecordIncident(ctx, alert, res)
	}

	// Asynchronously publish to normal event bus for telemetry/dashboard without delaying response
	if s.bus != nil {
		go func(r EmergencyResult, a EmergencyAlert) {
			pubCtx, pubCancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer pubCancel()
			_ = s.bus.Publish(pubCtx, events.Event{
				ID:         uuid.NewString(),
				Type:       events.EmergencyTriggered,
				OccurredAt: start,
				Source:     "safety.safe_stop",
				Payload: map[string]any{
					"alert":  a,
					"result": r,
				},
			})
		}(res, alert)
		go s.dispatchEmergencyNotifications(alert, res)
	}

	slog.Info("safe-stop pipeline completed",
		"alert_id", alert.ID,
		"latency_ms", res.DurationMs,
		"closed", len(res.ValvesClosed),
		"failed", len(res.ValvesFailed),
	)

	return res, nil
}

// dispatchEmergencyNotifications emits an immediate family-wide notification, then
// escalates at 1, 3 and 5 minutes by default while the same emergency remains latched.
// ResetEmergency and Stop both terminate the escalation sequence.
func (s *Service) dispatchEmergencyNotifications(alert EmergencyAlert, result EmergencyResult) {
	publish := func(level int, escalated bool) {
		s.mu.RLock()
		active := s.isLatched && s.activeAlert != nil && s.activeAlert.ID == alert.ID
		s.mu.RUnlock()
		if !active || s.bus == nil {
			return
		}

		title := fmt.Sprintf("EMERGENZA DOMUS: %s", alert.Hazard)
		message := fmt.Sprintf("Rilevata un'emergenza in %s (sensore: %s). Segui le procedure di sicurezza e verifica lo stato del luogo.",
			nonEmptySafetyLocation(alert.Location), nonEmptySafetyLocation(alert.SourceSensor))
		if escalated {
			title = fmt.Sprintf("EMERGENZA NON CONFERMATA · livello %d: %s", level, alert.Hazard)
			message = fmt.Sprintf("L'allarme %s è ancora attivo e non risulta resettato. Verifica che i familiari siano al sicuro; chiama i soccorsi se c'è pericolo.",
				alert.ID)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		err := s.bus.Publish(ctx, events.Event{
			ID:         uuid.NewString(),
			Type:       events.NotificationCreated,
			OccurredAt: time.Now().UTC(),
			Source:     "safety.escalation",
			Payload: map[string]any{
				"title":            title,
				"message":          message,
				"type":             "warning",
				"priority":         "urgent",
				"user_id":          "",
				"broadcast_family": true,
				"emergency_id":     alert.ID,
				"hazard":           string(alert.Hazard),
				"escalation_level": level,
				"escalated":        escalated,
				"valves_targeted":  result.ValvesTargeted,
				"valves_closed":    result.ValvesClosed,
				"valves_failed":    result.ValvesFailed,
			},
		})
		if err != nil {
			slog.Warn("failed to publish emergency notification", "alert_id", alert.ID, "level", level, "error", err)
		}
	}

	publish(0, false)
	s.mu.RLock()
	delays := append([]time.Duration(nil), s.escalationDelays...)
	s.mu.RUnlock()
	for index, delay := range delays {
		timer := time.NewTimer(delay)
		select {
		case <-s.shutdownCh:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			return
		case <-timer.C:
		}
		publish(index+1, true)
		s.mu.RLock()
		active := s.isLatched && s.activeAlert != nil && s.activeAlert.ID == alert.ID
		s.mu.RUnlock()
		if !active {
			return
		}
	}
}

func nonEmptySafetyLocation(value string) string {
	if strings.TrimSpace(value) == "" {
		return "posizione non disponibile"
	}
	return strings.TrimSpace(value)
}

// ResetEmergency disarms the emergency latch after verification by an authorized operator.
func (s *Service) ResetEmergency(ctx context.Context, operatorID, reason string) error {
	s.mu.Lock()
	if !s.isLatched {
		s.mu.Unlock()
		return errors.New("no active emergency latch to reset")
	}

	s.isLatched = false
	prevAlert := s.activeAlert
	s.activeAlert = nil
	repo := s.repo
	s.mu.Unlock()

	if repo != nil && prevAlert != nil {
		_ = repo.ClearIncident(ctx, prevAlert.ID, operatorID, reason)
	}

	slog.Warn("EMERGENCY SAFE-STOP LATCH DISARMED",
		"operator_id", operatorID,
		"reason", reason,
	)

	if s.bus != nil {
		go func() {
			pubCtx, pubCancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer pubCancel()
			_ = s.bus.Publish(pubCtx, events.Event{
				ID:         uuid.NewString(),
				Type:       events.EmergencyReset,
				OccurredAt: time.Now(),
				Source:     "safety.safe_stop",
				Payload: map[string]any{
					"operator_id": operatorID,
					"reason":      reason,
					"prev_alert":  prevAlert,
				},
			})
		}()
	}

	return nil
}

// Status returns current operational status and latch condition.
func (s *Service) Status() EmergencyStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var lines []string
	seen := make(map[string]bool)
	degraded := len(s.valves) == 0
	degradedReason := ""
	if degraded {
		degradedReason = "no emergency valve is registered; SafeStop cannot shut anything off"
	}
	for _, v := range s.valves {
		kind := actuatorKind(v)
		if kind == "none" {
			degraded = true
			degradedReason = "one or more registered valves have no real actuator bound (missing entity_key); they will fail closed"
		}
		lineStr := fmt.Sprintf("%s (%s, actuator=%s)", v.ID, v.Type, kind)
		if !seen[lineStr] {
			lines = append(lines, lineStr)
			seen[lineStr] = true
		}
	}

	return EmergencyStatus{
		Degraded:        degraded,
		DegradedReason:  degradedReason,
		IsLatched:       s.isLatched,
		ActiveAlert:     s.activeAlert,
		RegisteredCount: len(s.valves),
		RegisteredLines: lines,
		LastResult:      s.lastResult,
	}
}

// Stop shuts down the fastQueue worker.
func (s *Service) Stop() {
	s.stopOnce.Do(func() {
		close(s.shutdownCh)
	})
}

func (s *Service) fastQueueWorker() {
	for {
		select {
		case <-s.shutdownCh:
			return
		case alert, ok := <-s.fastQueue:
			if !ok {
				return
			}
			// Trigger with 5-second deadline
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_, _ = s.TriggerSafeStop(ctx, alert)
			cancel()
		}
	}
}

// shouldShutValve determines if a valve of targetType should be closed for given hazard.
func shouldShutValve(hazard HazardType, targetType ValveType) bool {
	if targetType == ValveGeneral {
		return true
	}
	switch hazard {
	case HazardWaterLeak:
		return targetType == ValveWater
	case HazardGasLeak:
		return targetType == ValveGas
	case HazardFireSmoke, HazardCO:
		// On fire/smoke/CO, shut both gas lines (prevent explosion/feed)
		return targetType == ValveGas
	default:
		return false
	}
}
