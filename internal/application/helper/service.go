package helper

import (
	"context"
	"encoding/json"
	"strconv"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/domus-hub/domus/internal/domain/events"
	"github.com/domus-hub/domus/internal/domain/helper"
	"github.com/google/uuid"
)

// Service coordinates User Helpers lifecycle, actions, and background timers.
type Service struct {
	repo helper.Repository
	bus  events.Bus

	mu         sync.Mutex
	timerStops map[string]chan struct{}
}

// NewService constructs a new User Helper service.
func NewService(repo helper.Repository, bus events.Bus) *Service {
	s := &Service{
		repo:       repo,
		bus:        bus,
		timerStops: make(map[string]chan struct{}),
	}
	if bus != nil {
		bus.Subscribe(events.CommandRequested, s.handleCommandRequested)
	}
	return s
}

func validateHelperRecord(record *helper.Helper) error {
	if record == nil || strings.TrimSpace(record.Name) == "" {
		return helper.ErrInvalidName
	}
	switch record.Domain {
	case helper.DomainInputBoolean:
		var cfg helper.InputBooleanConfig
		if err := json.Unmarshal([]byte(record.ConfigJSON), &cfg); err != nil { return fmt.Errorf("%w: invalid input_boolean config: %v", helper.ErrInvalidConfig, err) }
		if record.State != "on" && record.State != "off" { return fmt.Errorf("%w: input_boolean state must be on or off", helper.ErrInvalidConfig) }
	case helper.DomainInputNumber:
		var cfg helper.InputNumberConfig
		if err := json.Unmarshal([]byte(record.ConfigJSON), &cfg); err != nil { return fmt.Errorf("%w: invalid input_number config: %v", helper.ErrInvalidConfig, err) }
		if math.IsNaN(cfg.Min) || math.IsNaN(cfg.Max) || math.IsNaN(cfg.Step) ||
			math.IsInf(cfg.Min, 0) || math.IsInf(cfg.Max, 0) || math.IsInf(cfg.Step, 0) ||
			cfg.Max < cfg.Min || cfg.Step <= 0 {
			return fmt.Errorf("%w: input_number requires finite max >= min and step > 0", helper.ErrInvalidConfig)
		}
		value, err := strconv.ParseFloat(record.State, 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || value < cfg.Min || value > cfg.Max {
			return fmt.Errorf("%w: input_number state must be finite and within min/max", helper.ErrInvalidConfig)
		}
	case helper.DomainTimer:
		var cfg helper.TimerConfig
		if err := json.Unmarshal([]byte(record.ConfigJSON), &cfg); err != nil { return fmt.Errorf("%w: invalid timer config: %v", helper.ErrInvalidConfig, err) }
		if cfg.DurationSeconds <= 0 || cfg.RemainingSeconds < 0 {
			return fmt.Errorf("%w: timer duration must be positive and remaining time non-negative", helper.ErrInvalidConfig)
		}
	case helper.DomainClimateCompensator:
		var cfg helper.ClimateCompensatorConfig
		if err := json.Unmarshal([]byte(record.ConfigJSON), &cfg); err != nil { return fmt.Errorf("%w: invalid climate compensator config: %v", helper.ErrInvalidConfig, err) }
		if strings.TrimSpace(cfg.TargetTRVKey) == "" || strings.TrimSpace(cfg.RoomSensorKey) == "" ||
			cfg.TargetTemperature < 5 || cfg.TargetTemperature > 30 || cfg.CalibrationFactor <= 0 ||
			math.IsNaN(cfg.TargetTemperature) || math.IsInf(cfg.TargetTemperature, 0) ||
			math.IsNaN(cfg.CalibrationFactor) || math.IsInf(cfg.CalibrationFactor, 0) {
			return fmt.Errorf("%w: climate compensator requires target TRV, room sensor, target temperature 5..30 and positive finite factor", helper.ErrInvalidConfig)
		}
	default:
		return helper.ErrInvalidDomain
	}
	return nil
}

// Create creates a helper and emits an EntityStateChanged event.
func (s *Service) Create(ctx context.Context, h *helper.Helper) error {
	if err := validateHelperRecord(h); err != nil { return err }
	if err := s.repo.Create(ctx, h); err != nil {
		return err
	}
	s.publishState(ctx, h)
	return nil
}

// Update changes user-editable helper configuration while keeping the persisted
// entity key and runtime identity stable.
func (s *Service) Update(ctx context.Context, id string, updated *helper.Helper) error {
	if err := validateHelperRecord(updated); err != nil { return err }
	existing, err := s.repo.GetByID(ctx, id)
	if err != nil { return err }
	if updated.Domain != existing.Domain || (updated.EntityKey != "" && updated.EntityKey != existing.EntityKey) {
		return helper.ErrInvalidDomain
	}
	updated.ID = existing.ID
	updated.EntityKey = existing.EntityKey
	updated.Domain = existing.Domain
	updated.CreatedAt = existing.CreatedAt
	updated.Name = strings.TrimSpace(updated.Name)
	updated.UpdatedAt = time.Now().UTC()
	if err := s.repo.Update(ctx, updated); err != nil { return err }
	s.publishState(ctx, updated)
	return nil
}

// GetByID returns a helper by its ID.
func (s *Service) GetByID(ctx context.Context, id string) (*helper.Helper, error) {
	return s.repo.GetByID(ctx, id)
}

// List returns all helpers, optionally by domain.
func (s *Service) List(ctx context.Context, domain string) ([]*helper.Helper, error) {
	return s.repo.List(ctx, domain)
}

// Delete removes a helper.
func (s *Service) Delete(ctx context.Context, id string) error {
	s.mu.Lock()
	if stop, ok := s.timerStops[id]; ok {
		close(stop)
		delete(s.timerStops, id)
	}
	s.mu.Unlock()
	return s.repo.Delete(ctx, id)
}

// ExecuteAction executes a domain-specific operation on a helper.
func (s *Service) ExecuteAction(ctx context.Context, entityKey string, action string, params map[string]any) error {
	h, err := s.repo.GetByEntityKey(ctx, entityKey)
	if err != nil {
		return err
	}

	switch h.Domain {
	case helper.DomainInputBoolean:
		switch action {
		case "turn_on":
			h.State = "on"
		case "turn_off":
			h.State = "off"
		case "toggle":
			h.ToggleBoolean()
		default:
			return fmt.Errorf("unknown input_boolean action: %s", action)
		}

	case helper.DomainInputNumber:
		if action == "set_value" {
			var val float64
			if v, ok := params["value"].(float64); ok {
				val = v
			} else if v, ok := params["value"].(int); ok {
				val = float64(v)
			}
			if err := h.SetNumberValue(val); err != nil {
				return err
			}
		} else {
			return fmt.Errorf("unknown input_number action: %s", action)
		}

	case helper.DomainTimer:
		var cfg helper.TimerConfig
		_ = json.Unmarshal([]byte(h.ConfigJSON), &cfg)

		switch action {
		case "start":
			dur := cfg.DurationSeconds
			if d, ok := params["duration"].(float64); ok && d > 0 {
				dur = int(d)
			}
			cfg.DurationSeconds = dur
			cfg.RemainingSeconds = dur
			cfg.Status = "active"
			endsAt := time.Now().UTC().Add(time.Duration(dur) * time.Second)
			cfg.EndsAt = &endsAt
			b, _ := json.Marshal(cfg)
			h.ConfigJSON = string(b)
			h.State = "active"

			s.startTimerTicker(h.ID, h.EntityKey, dur)

		case "pause":
			s.stopTimerTicker(h.ID)
			cfg.Status = "paused"
			cfg.EndsAt = nil
			b, _ := json.Marshal(cfg)
			h.ConfigJSON = string(b)
			h.State = "paused"

		case "cancel":
			s.stopTimerTicker(h.ID)
			cfg.Status = "idle"
			cfg.RemainingSeconds = cfg.DurationSeconds
			cfg.EndsAt = nil
			b, _ := json.Marshal(cfg)
			h.ConfigJSON = string(b)
			h.State = "idle"

		case "finish":
			s.stopTimerTicker(h.ID)
			cfg.Status = "idle"
			cfg.RemainingSeconds = 0
			cfg.EndsAt = nil
			b, _ := json.Marshal(cfg)
			h.ConfigJSON = string(b)
			h.State = "idle"
		default:
			return fmt.Errorf("unknown timer action: %s", action)
		}

	case helper.DomainClimateCompensator:
		var cfg helper.ClimateCompensatorConfig
		_ = json.Unmarshal([]byte(h.ConfigJSON), &cfg)

		switch action {
		case "set_target":
			if t, ok := params["temperature"].(float64); ok && t > 0 {
				cfg.TargetTemperature = t
			}
		case "set_room_temp":
			if t, ok := params["temperature"].(float64); ok {
				cfg.CurrentRoomTemp = t
			}
		case "set_window":
			if w, ok := params["open"].(bool); ok {
				cfg.WindowOpen = w
			}
		case "sync":
			// Full recalculation
		default:
			return fmt.Errorf("unknown climate_room_compensator action: %s", action)
		}

		compensated := helper.CalculateCompensatedSetpoint(cfg.TargetTemperature, cfg.CurrentRoomTemp, cfg.CalibrationFactor, cfg.WindowOpen)
		cfg.CompensatedSetpoint = compensated
		h.State = fmt.Sprintf("%.1f", compensated)
		b, _ := json.Marshal(cfg)
		h.ConfigJSON = string(b)

		if s.bus != nil && cfg.TargetTRVKey != "" {
			_ = s.bus.Publish(ctx, events.Event{
				ID:         uuid.NewString(),
				Type:       events.CommandRequested,
				OccurredAt: time.Now().UTC(),
				Source:     "helper:climate_room_compensator",
				Payload: map[string]any{
					"entity_key": cfg.TargetTRVKey,
					"service":    "set_temperature",
					"params": map[string]any{
						"temperature": compensated,
					},
				},
			})
		}
	}

	if err := s.repo.Update(ctx, h); err != nil {
		return err
	}
	s.publishState(ctx, h)

	if action == "finish" && s.bus != nil {
		_ = s.bus.Publish(ctx, events.Event{
			ID:         uuid.NewString(),
			Type:       "timer.finished",
			OccurredAt: time.Now().UTC(),
			Source:     "helper_service",
			Payload: map[string]any{
				"entity_key": h.EntityKey,
			},
		})
	}
	return nil
}

func (s *Service) startTimerTicker(id string, entityKey string, durSec int) {
	s.mu.Lock()
	if stop, ok := s.timerStops[id]; ok {
		close(stop)
	}
	stopCh := make(chan struct{})
	s.timerStops[id] = stopCh
	s.mu.Unlock()

	go func() {
		select {
		case <-stopCh:
			return
		case <-time.After(time.Duration(durSec) * time.Second):
			ctx := context.Background()
			_ = s.ExecuteAction(ctx, entityKey, "finish", nil)
		}
	}()
}

func (s *Service) stopTimerTicker(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if stop, ok := s.timerStops[id]; ok {
		close(stop)
		delete(s.timerStops, id)
	}
}

func (s *Service) publishState(ctx context.Context, h *helper.Helper) {
	if s.bus == nil {
		return
	}
	_ = s.bus.Publish(ctx, events.Event{
		ID:         uuid.NewString(),
		Type:       events.EntityStateChanged,
		OccurredAt: time.Now().UTC(),
		Source:     "helper_service",
		Payload: map[string]any{
			"entity_key": h.EntityKey,
			"state":      h.State,
			"attributes": h.ConfigJSON,
			"available":  true,
		},
	})
}

func (s *Service) handleCommandRequested(ctx context.Context, e events.Event) error {
	payload, ok := e.Payload.(map[string]any)
	if !ok {
		return nil
	}

	entityKey, _ := payload["entity_key"].(string)
	if !strings.HasPrefix(entityKey, "input_boolean.") &&
		!strings.HasPrefix(entityKey, "input_number.") &&
		!strings.HasPrefix(entityKey, "timer.") {
		return nil
	}

	cmd, _ := payload["command"].(string)
	if cmd == "" {
		cmd, _ = payload["service"].(string)
	}
	params, _ := payload["params"].(map[string]any)

	slog.Debug("helper service handling command", "entity_key", entityKey, "cmd", cmd)
	return s.ExecuteAction(ctx, entityKey, cmd, params)
}
