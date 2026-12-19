// Package alarm provides application services for Home Security Alarm Control Panel.
package alarm

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/domus-hub/domus/internal/domain/alarm"
	"github.com/domus-hub/domus/internal/domain/events"
	"github.com/google/uuid"
)

// ErrSirenUnavailable means the panel changed state but no siren could be
// commanded (none configured, no controller wired, or dispatch failed).
// Callers must surface this instead of reporting a sounding alarm.
var ErrSirenUnavailable = errors.New("alarm: siren unavailable")

// SirenController sends turn_on and turn_off commands to siren entities.
type SirenController interface {
	ControlEntity(ctx context.Context, entityKey, service string) error
}

// BusSirenController commands siren entities through the normal
// device-command bus (CommandRequested with entity_key/service, the same
// contract automations and the UI use). Publish success is dispatch to the
// device layer, not physical confirmation that the siren sounded.
type BusSirenController struct {
	Bus events.Bus
}

func (c *BusSirenController) ControlEntity(ctx context.Context, entityKey, service string) error {
	if c == nil || c.Bus == nil || strings.TrimSpace(entityKey) == "" {
		return ErrSirenUnavailable
	}
	if service != "turn_on" && service != "turn_off" {
		return fmt.Errorf("alarm: unsupported siren service %q", service)
	}
	return c.Bus.Publish(ctx, events.Event{
		ID:         uuid.NewString(),
		Type:       events.CommandRequested,
		OccurredAt: time.Now().UTC(),
		Source:     "alarm.panel",
		Payload: map[string]any{
			"entity_key": entityKey,
			"service":    service,
			"params":     map[string]any{},
		},
	})
}

// Service manages security alarm states, delays, PIN validation and sensor monitoring.
type PINHasher interface {
	HashPassword(password string) (string, error)
	VerifyPassword(password, encodedHash string) (bool, error)
}

type pinAttemptState struct {
	failures     int
	blockedUntil time.Time
}

type Service struct {
	db          *sql.DB
	bus         events.Bus
	sirenCtrl   SirenController
	pinHasher   PINHasher
	pinAttempts map[string]pinAttemptState
	mu          sync.RWMutex

	// Active pending (entry/exit delay) timer. pendingGeneration invalidates
	// callbacks that already fired but are waiting on mu, so a disarm/arm
	// that wins the lock cannot be overridden by a stale timer.
	pendingTimer      *time.Timer
	pendingGeneration uint64
	pendingReason     string
}

// NewService creates a new alarm service instance.
func NewService(db *sql.DB, bus events.Bus, sirenCtrl SirenController) *Service {
	s := &Service{
		db:          db,
		bus:         bus,
		sirenCtrl:   sirenCtrl,
		pinAttempts: make(map[string]pinAttemptState),
	}
	s.listenSensorEvents()
	s.recoverPending()
	return s
}

// recoverPending restores an entry/exit delay that was in flight when the
// process stopped. The deadline is persisted, so an expired pending state
// completes immediately instead of leaving the panel stuck in "pending".
func (s *Service) recoverPending() {
	if s.db == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cp, err := s.getPanelUnsafe(context.Background())
	if err != nil {
		slog.Warn("alarm: cannot recover pending state", "error", err)
		return
	}
	if cp.State != alarm.StatePending {
		return
	}
	if cp.PendingEndsAt == nil || !cp.PendingEndsAt.After(time.Now().UTC()) {
		if err := s.completePendingLocked(context.Background(), cp); err != nil {
			slog.Error("alarm: recovered pending transition failed", "error", err)
		}
		return
	}
	s.schedulePendingLocked(time.Until(*cp.PendingEndsAt), s.pendingReason)
}

func (s *Service) schedulePendingLocked(delay time.Duration, reason string) {
	if s.pendingTimer != nil {
		s.pendingTimer.Stop()
	}
	s.pendingGeneration++
	generation := s.pendingGeneration
	s.pendingReason = reason
	if delay < 0 {
		delay = 0
	}
	s.pendingTimer = time.AfterFunc(delay, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if generation != s.pendingGeneration {
			return // superseded by arm/disarm/trigger
		}
		cp, err := s.getPanelUnsafe(context.Background())
		if err != nil || cp.State != alarm.StatePending {
			return
		}
		if err := s.completePendingLocked(context.Background(), cp); err != nil {
			slog.Error("alarm: pending transition failed", "error", err)
		}
	})
}

func (s *Service) cancelPendingLocked() {
	if s.pendingTimer != nil {
		s.pendingTimer.Stop()
		s.pendingTimer = nil
	}
	s.pendingGeneration++
	s.pendingReason = ""
}

// completePendingLocked finishes an entry delay (target "triggered") or an
// exit delay (target armed_*). Caller must hold mu.
func (s *Service) completePendingLocked(ctx context.Context, cp *alarm.ControlPanel) error {
	target := cp.PendingTargetState
	reason := s.pendingReason
	s.cancelPendingLocked()
	cp.PendingEndsAt = nil
	cp.PendingTargetState = ""
	if target == alarm.StateTriggered || target == "" {
		if reason == "" {
			reason = "Intrusione rilevata (entry delay scaduto)"
		}
		return s.triggerLocked(ctx, cp, reason)
	}
	cp.State = target
	cp.UpdatedAt = time.Now().UTC()
	if err := s.persistPanelUnsafe(ctx, cp); err != nil {
		return err
	}
	s.publishEvent("alarm.state_changed", map[string]any{
		"state": string(cp.State), "user": cp.LastChangedBy,
		"timestamp": cp.UpdatedAt.Format(time.RFC3339),
	})
	return nil
}

// commandSirensLocked dispatches a service to every configured siren and
// reports failure explicitly. Caller must hold mu.
func (s *Service) commandSirensLocked(ctx context.Context, cp *alarm.ControlPanel, service string) error {
	if len(cp.SirenEntities) == 0 {
		if service == "turn_on" {
			return fmt.Errorf("%w: no siren entities configured", ErrSirenUnavailable)
		}
		return nil
	}
	if s.sirenCtrl == nil {
		return fmt.Errorf("%w: no siren controller wired", ErrSirenUnavailable)
	}
	var errs []error
	for _, siren := range cp.SirenEntities {
		if err := s.sirenCtrl.ControlEntity(ctx, siren, service); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", siren, err))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%w: %w", ErrSirenUnavailable, errors.Join(errs...))
	}
	return nil
}

// WithPINHasher configures Argon2id hashing and verification for alarm PINs.
func (s *Service) WithPINHasher(hasher PINHasher) *Service {
	s.pinHasher = hasher
	return s
}

// GetPanel retrieves the current alarm panel state.
func (s *Service) GetPanel(ctx context.Context) (*alarm.ControlPanel, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getPanelUnsafe(ctx)
}

// Arm arms the system into armed_home, armed_away, or armed_night. When an
// exit delay is configured the panel first enters "pending" (sensors do not
// trigger) and only becomes armed when the delay expires; the deadline and
// target state are persisted so a restart cannot lose or skip the delay.
func (s *Service) Arm(ctx context.Context, targetState alarm.State, pin, user string) (*alarm.ControlPanel, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cp, err := s.getPanelUnsafe(ctx)
	if err != nil {
		return nil, err
	}
	if targetState != alarm.StateArmedHome && targetState != alarm.StateArmedAway && targetState != alarm.StateArmedNight {
		return nil, alarm.ErrInvalidMode
	}
	if err := s.verifyPIN(cp, pin, user); err != nil {
		return nil, err
	}

	s.cancelPendingLocked()
	now := time.Now().UTC()
	cp.LastChangedBy = user
	cp.UpdatedAt = now
	if cp.ExitDelaySeconds > 0 {
		endsAt := now.Add(time.Duration(cp.ExitDelaySeconds) * time.Second)
		cp.State = alarm.StatePending
		cp.PendingEndsAt = &endsAt
		cp.PendingTargetState = targetState
		if err := s.persistPanelUnsafe(ctx, cp); err != nil {
			return nil, err
		}
		s.schedulePendingLocked(time.Duration(cp.ExitDelaySeconds)*time.Second, "")
		s.publishEvent("alarm.arming", map[string]any{
			"state": string(cp.State), "target_state": string(targetState),
			"user": user, "delay_seconds": cp.ExitDelaySeconds,
			"ends_at": endsAt.Format(time.RFC3339),
		})
		return cp, nil
	}

	cp.State = targetState
	cp.PendingEndsAt = nil
	cp.PendingTargetState = ""
	if err := s.persistPanelUnsafe(ctx, cp); err != nil {
		return nil, err
	}
	s.publishEvent("alarm.state_changed", map[string]any{
		"state":     string(cp.State),
		"user":      user,
		"timestamp": now.Format(time.RFC3339),
	})
	return cp, nil
}

// Disarm disarms the security system with PIN verification and stops sirens.
// A siren dispatch failure is returned (with the disarmed panel) instead of
// being silently swallowed.
func (s *Service) Disarm(ctx context.Context, pin, user string) (*alarm.ControlPanel, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cp, err := s.getPanelUnsafe(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.verifyPIN(cp, pin, user); err != nil {
		return nil, err
	}

	s.cancelPendingLocked()
	now := time.Now().UTC()
	cp.State = alarm.StateDisarmed
	cp.PendingEndsAt = nil
	cp.PendingTargetState = ""
	cp.LastChangedBy = user
	cp.UpdatedAt = now
	if err := s.persistPanelUnsafe(ctx, cp); err != nil {
		return nil, err
	}
	sirenErr := s.commandSirensLocked(ctx, cp, "turn_off")
	s.publishEvent("alarm.disarmed", map[string]any{
		"state":     string(cp.State),
		"user":      user,
		"timestamp": now.Format(time.RFC3339),
	})
	if sirenErr != nil {
		return cp, sirenErr
	}
	return cp, nil
}

// Trigger immediately fires the alarm and records the trigger reason. The
// panel is persisted as triggered even if siren dispatch fails; the failure
// is returned as ErrSirenUnavailable so nobody mistakes silence for sound.
func (s *Service) Trigger(ctx context.Context, reason string) (*alarm.ControlPanel, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cp, err := s.getPanelUnsafe(ctx)
	if err != nil {
		return nil, err
	}
	s.cancelPendingLocked()
	cp.PendingEndsAt = nil
	cp.PendingTargetState = ""
	if err := s.triggerLocked(ctx, cp, reason); err != nil {
		return cp, err
	}
	return cp, nil
}

// triggerLocked persists the triggered state, then commands sirens.
// Caller must hold mu.
func (s *Service) triggerLocked(ctx context.Context, cp *alarm.ControlPanel, reason string) error {
	now := time.Now().UTC()
	cp.State = alarm.StateTriggered
	cp.LastTriggeredReason = reason
	cp.TriggeredAt = &now
	cp.UpdatedAt = now
	if err := s.persistPanelUnsafe(ctx, cp); err != nil {
		return err
	}
	sirenErr := s.commandSirensLocked(ctx, cp, "turn_on")
	s.publishEvent("alarm.triggered", map[string]any{
		"state":     string(cp.State),
		"reason":    reason,
		"timestamp": now.Format(time.RFC3339),
		"sirens":    cp.SirenEntities,
	})
	return sirenErr
}

// HandleSensorEvent is called when a sensor entity reports state changes.
// During an exit-delay pending state sensors never trigger; during an
// entry-delay pending state the first sensor already started the countdown.
func (s *Service) HandleSensorEvent(ctx context.Context, entityKey string, detected bool) {
	if !detected {
		return
	}

	s.mu.Lock()
	cp, err := s.getPanelUnsafe(ctx)
	if err != nil || !cp.IsArmed() {
		s.mu.Unlock()
		return
	}

	isPerimeter := containsString(cp.PerimeterSensors, entityKey)
	isInterior := containsString(cp.InteriorSensors, entityKey)

	shouldTrigger := false
	if (cp.State == alarm.StateArmedHome || cp.State == alarm.StateArmedNight) && isPerimeter {
		shouldTrigger = true
	} else if cp.State == alarm.StateArmedAway && (isPerimeter || isInterior) {
		shouldTrigger = true
	}
	if !shouldTrigger {
		s.mu.Unlock()
		return
	}

	reason := "Intrusione rilevata dal sensore: " + entityKey
	// Entry delay takes precedence; trigger delay applies when no entry
	// delay is configured. Either way the deadline is persisted.
	delay := cp.EntryDelaySeconds
	if delay <= 0 {
		delay = cp.TriggerDelaySeconds
	}
	if delay > 0 {
		endsAt := time.Now().UTC().Add(time.Duration(delay) * time.Second)
		cp.State = alarm.StatePending
		cp.PendingEndsAt = &endsAt
		cp.PendingTargetState = alarm.StateTriggered
		cp.UpdatedAt = time.Now().UTC()
		if err := s.persistPanelUnsafe(ctx, cp); err != nil {
			slog.Error("alarm: persist pending entry delay", "error", err)
			s.mu.Unlock()
			return
		}
		s.schedulePendingLocked(time.Duration(delay)*time.Second, reason)
		s.publishEvent("alarm.pending_entry", map[string]any{
			"sensor":        entityKey,
			"delay_seconds": delay,
			"ends_at":       endsAt.Format(time.RFC3339),
		})
		s.mu.Unlock()
		return
	}

	defer s.mu.Unlock()
	if err := s.triggerLocked(ctx, cp, reason); err != nil {
		slog.Error("alarm: sensor trigger", "sensor", entityKey, "error", err)
	}
}

// UpdateConfig updates alarm configuration.
func (s *Service) UpdateConfig(ctx context.Context, entryDelay, exitDelay int, perimeter, interior, sirens []string, newPin string) (*alarm.ControlPanel, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cp, err := s.getPanelUnsafe(ctx)
	if err != nil {
		return nil, err
	}

	if entryDelay > 3600 || exitDelay > 3600 {
		return nil, fmt.Errorf("alarm: entry/exit delays must be between 0 and 3600 seconds")
	}
	if entryDelay >= 0 {
		cp.EntryDelaySeconds = entryDelay
	}
	if exitDelay >= 0 {
		cp.ExitDelaySeconds = exitDelay
	}
	if perimeter != nil {
		cp.PerimeterSensors = perimeter
	}
	if interior != nil {
		cp.InteriorSensors = interior
	}
	if sirens != nil {
		cp.SirenEntities = sirens
	}
	if newPin != "" {
		if len(newPin) < 6 || len(newPin) > 12 {
			return nil, fmt.Errorf("alarm: PIN must contain between 6 and 12 digits")
		}
		for _, digit := range newPin {
			if digit < '0' || digit > '9' {
				return nil, fmt.Errorf("alarm: PIN must contain only digits")
			}
		}
		if s.pinHasher == nil {
			return nil, fmt.Errorf("alarm: PIN hashing is unavailable")
		}
		hashed, err := s.pinHasher.HashPassword(newPin)
		if err != nil {
			return nil, fmt.Errorf("alarm: failed to hash PIN: %w", err)
		}
		cp.PinHash = hashed
	}
	cp.UpdatedAt = time.Now().UTC()

	if err := s.persistPanelUnsafe(ctx, cp); err != nil {
		return nil, err
	}

	return cp, nil
}

func (s *Service) verifyPIN(cp *alarm.ControlPanel, pin, actor string) error {
	if cp.PinHash == "" {
		return alarm.ErrPinNotConfigured
	}
	if s.pinHasher == nil {
		return fmt.Errorf("alarm: PIN verifier is unavailable")
	}
	key := strings.TrimSpace(actor)
	if key == "" {
		key = "anonymous"
	}
	now := time.Now().UTC()
	attempt := s.pinAttempts[key]
	if attempt.blockedUntil.After(now) {
		return alarm.ErrPinRateLimited
	}
	valid, err := s.pinHasher.VerifyPassword(strings.TrimSpace(pin), cp.PinHash)
	if err != nil {
		return fmt.Errorf("alarm: PIN verifier rejected stored hash: %w", err)
	}
	if !valid {
		attempt.failures++
		if attempt.failures >= 5 {
			attempt.blockedUntil = now.Add(5 * time.Minute)
		}
		s.pinAttempts[key] = attempt
		return alarm.ErrInvalidPin
	}
	delete(s.pinAttempts, key)
	return nil
}

func (s *Service) getPanelUnsafe(ctx context.Context) (*alarm.ControlPanel, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, name, state, pin_hash, entry_delay_seconds, exit_delay_seconds, trigger_delay_seconds,
		       perimeter_sensors_json, interior_sensors_json, siren_entities_json,
		       last_changed_by, last_triggered_reason, triggered_at, updated_at,
		       pending_ends_at, pending_target_state
		FROM alarm_control_panels
		WHERE id = 'alarm_main'
	`)

	var cp alarm.ControlPanel
	var pinHash, lastChangedBy, lastTriggeredReason sql.NullString
	var perimJSON, interiorJSON, sirenJSON string
	var triggeredAt sql.NullTime
	var pendingEndsAt sql.NullTime
	var pendingTarget sql.NullString

	err := row.Scan(
		&cp.ID, &cp.Name, &cp.State, &pinHash, &cp.EntryDelaySeconds, &cp.ExitDelaySeconds, &cp.TriggerDelaySeconds,
		&perimJSON, &interiorJSON, &sirenJSON,
		&lastChangedBy, &lastTriggeredReason, &triggeredAt, &cp.UpdatedAt,
		&pendingEndsAt, &pendingTarget,
	)
	if err == sql.ErrNoRows {
		cp = alarm.ControlPanel{
			ID:                "alarm_main",
			Name:              "Allarme Domus Casa",
			State:             alarm.StateDisarmed,
			PinHash:           "",
			EntryDelaySeconds: 30,
			ExitDelaySeconds:  60,
			PerimeterSensors:  []string{},
			InteriorSensors:   []string{},
			SirenEntities:     []string{},
			UpdatedAt:         time.Now().UTC(),
		}
		_, insertErr := s.db.ExecContext(ctx, `
			INSERT OR IGNORE INTO alarm_control_panels (
				id, name, state, pin_hash, entry_delay_seconds, exit_delay_seconds,
				perimeter_sensors_json, interior_sensors_json, siren_entities_json
			) VALUES ('alarm_main', 'Allarme Domus Casa', 'disarmed', NULL, 30, 60, '[]', '[]', '[]')
		`)
		if insertErr != nil {
			return nil, fmt.Errorf("alarm: initialize panel: %w", insertErr)
		}
		return &cp, nil
	} else if err != nil {
		return nil, err
	}

	cp.PinHash = pinHash.String
	_ = json.Unmarshal([]byte(perimJSON), &cp.PerimeterSensors)
	_ = json.Unmarshal([]byte(interiorJSON), &cp.InteriorSensors)
	_ = json.Unmarshal([]byte(sirenJSON), &cp.SirenEntities)

	if lastChangedBy.Valid {
		cp.LastChangedBy = lastChangedBy.String
	}
	if lastTriggeredReason.Valid {
		cp.LastTriggeredReason = lastTriggeredReason.String
	}
	if triggeredAt.Valid {
		t := triggeredAt.Time
		cp.TriggeredAt = &t
	}
	if pendingEndsAt.Valid {
		t := pendingEndsAt.Time
		cp.PendingEndsAt = &t
	}
	cp.PendingTargetState = alarm.State(pendingTarget.String)

	// Migrate legacy plaintext PINs in place. The historical default 1234 is
	// discarded rather than carried forward as a usable security credential.
	if cp.PinHash == "1234" {
		cp.PinHash = ""
		if _, err := s.db.ExecContext(ctx, "UPDATE alarm_control_panels SET pin_hash = NULL WHERE id = 'alarm_main'"); err != nil {
			return nil, fmt.Errorf("alarm: clear insecure default PIN: %w", err)
		}
	} else if cp.PinHash != "" && !strings.HasPrefix(cp.PinHash, "$argon2id$") {
		if s.pinHasher == nil {
			return nil, fmt.Errorf("alarm: legacy PIN needs migration but Argon2id is unavailable")
		}
		encoded, err := s.pinHasher.HashPassword(strings.TrimSpace(cp.PinHash))
		if err != nil {
			return nil, fmt.Errorf("alarm: migrate legacy PIN: %w", err)
		}
		if _, err := s.db.ExecContext(ctx, "UPDATE alarm_control_panels SET pin_hash = ? WHERE id = 'alarm_main'", encoded); err != nil {
			return nil, fmt.Errorf("alarm: persist migrated PIN: %w", err)
		}
		cp.PinHash = encoded
	}

	return &cp, nil
}

func (s *Service) persistPanelUnsafe(ctx context.Context, cp *alarm.ControlPanel) error {
	perimJSON, _ := json.Marshal(cp.PerimeterSensors)
	interiorJSON, _ := json.Marshal(cp.InteriorSensors)
	sirenJSON, _ := json.Marshal(cp.SirenEntities)

	var trigTime any = nil
	if cp.TriggeredAt != nil {
		trigTime = *cp.TriggeredAt
	}
	var pendingTime any = nil
	if cp.PendingEndsAt != nil {
		pendingTime = *cp.PendingEndsAt
	}

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO alarm_control_panels (
			id, name, state, pin_hash, entry_delay_seconds, exit_delay_seconds, trigger_delay_seconds,
			perimeter_sensors_json, interior_sensors_json, siren_entities_json,
			last_changed_by, last_triggered_reason, triggered_at, updated_at,
			pending_ends_at, pending_target_state
		) VALUES ('alarm_main', $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
		ON CONFLICT(id) DO UPDATE SET
			name = excluded.name,
			state = excluded.state,
			pin_hash = excluded.pin_hash,
			entry_delay_seconds = excluded.entry_delay_seconds,
			exit_delay_seconds = excluded.exit_delay_seconds,
			trigger_delay_seconds = excluded.trigger_delay_seconds,
			perimeter_sensors_json = excluded.perimeter_sensors_json,
			interior_sensors_json = excluded.interior_sensors_json,
			siren_entities_json = excluded.siren_entities_json,
			last_changed_by = excluded.last_changed_by,
			last_triggered_reason = excluded.last_triggered_reason,
			triggered_at = excluded.triggered_at,
			updated_at = excluded.updated_at,
			pending_ends_at = excluded.pending_ends_at,
			pending_target_state = excluded.pending_target_state
	`, cp.Name, cp.State, cp.PinHash, cp.EntryDelaySeconds, cp.ExitDelaySeconds, cp.TriggerDelaySeconds,
		string(perimJSON), string(interiorJSON), string(sirenJSON),
		cp.LastChangedBy, cp.LastTriggeredReason, trigTime, cp.UpdatedAt,
		pendingTime, string(cp.PendingTargetState))

	return err
}

func (s *Service) publishEvent(eventType string, data any) {
	if s.bus != nil {
		_ = s.bus.Publish(context.Background(), events.Event{
			Type:       events.EventType(eventType),
			OccurredAt: time.Now().UTC(),
			Payload:    data,
		})
	}
}

func (s *Service) listenSensorEvents() {
	if s.bus == nil {
		return
	}
	s.bus.Subscribe(events.EntityStateChanged, func(ctx context.Context, ev events.Event) error {
		payloadMap, ok := ev.Payload.(map[string]any)
		if !ok {
			return nil
		}
		entityKey, _ := payloadMap["entity_key"].(string)
		stateStr := fmt.Sprintf("%v", payloadMap["state"])
		detected := map[string]bool{"true": true, "ON": true, "on": true, "open": true, "Open": true, "opened": true, "detected": true, "motion": true, "1": true}[stateStr]
		s.HandleSensorEvent(ctx, entityKey, detected)
		return nil
	})
}

func containsString(list []string, item string) bool {
	for _, s := range list {
		if s == item {
			return true
		}
	}
	return false
}
