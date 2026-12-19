// Package energy provides load shedding, energy monitoring, and blackout prevention.
package energy

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/domus-hub/domus/internal/domain/events"
	"github.com/google/uuid"
)

// LoadSheddingConfig defines the operational rules for load shedding.
type LoadSheddingConfig struct {
	ID               string   `json:"id"`
	MeterEntityKey   string   `json:"meter_entity_key"`   // e.g. "sensor.main_power"
	MaxPowerWatts    float64  `json:"max_power_watts"`    // e.g. 3300.0 or 4500.0
	OverloadDuration int      `json:"overload_duration"`  // seconds of overload before shedding (e.g. 60)
	RecoveryWatts    float64  `json:"recovery_watts"`     // threshold to allow reconnecting (e.g. 2500.0)
	RecoveryDelaySec int      `json:"recovery_delay_sec"` // seconds under recovery before reconnecting (e.g. 180)
	PriorityLoads    []string `json:"priority_loads"`     // shedding order (least important first)
	Enabled          bool     `json:"enabled"`
}

// Validate rejects configurations that cannot work or would oscillate
// (audit C08). A disabled controller may be unconfigured; an enabled one
// must name a real meter entity and at least one real load.
func (cfg LoadSheddingConfig) Validate() error {
	if math.IsNaN(cfg.MaxPowerWatts) || math.IsInf(cfg.MaxPowerWatts, 0) ||
		math.IsNaN(cfg.RecoveryWatts) || math.IsInf(cfg.RecoveryWatts, 0) {
		return fmt.Errorf("load_shedding: power thresholds must be finite")
	}
	if cfg.OverloadDuration < 0 || cfg.RecoveryDelaySec < 0 {
		return fmt.Errorf("load_shedding: durations must not be negative")
	}
	if !cfg.Enabled {
		return nil
	}
	if strings.TrimSpace(cfg.MeterEntityKey) == "" {
		return fmt.Errorf("load_shedding: meter_entity_key is required when enabled")
	}
	if len(cfg.PriorityLoads) == 0 {
		return fmt.Errorf("load_shedding: priority_loads must not be empty when enabled")
	}
	seen := map[string]bool{}
	for _, load := range cfg.PriorityLoads {
		if !events.LooksLikeEntityKey(load) {
			return fmt.Errorf("load_shedding: priority load %q is not an entity_key", load)
		}
		if seen[load] {
			return fmt.Errorf("load_shedding: duplicate priority load %q", load)
		}
		seen[load] = true
	}
	if cfg.MaxPowerWatts <= 0 {
		return fmt.Errorf("load_shedding: max_power_watts must be positive")
	}
	if cfg.RecoveryWatts < 0 || cfg.RecoveryWatts >= cfg.MaxPowerWatts {
		return fmt.Errorf("load_shedding: recovery_watts (%v) must be below max_power_watts (%v) or the controller oscillates", cfg.RecoveryWatts, cfg.MaxPowerWatts)
	}
	return nil
}

// StateStore persists the set of loads this controller has shed, so a
// restart does not forget loads it turned off (they would stay off forever
// with nobody left to restore them).
type StateStore interface {
	LoadShedded() ([]string, error)
	SaveShedded(loads []string) error
}

// FileStateStore is a StateStore backed by a small JSON file written
// atomically (tmp + rename + fsync of the directory entry is best-effort).
type FileStateStore struct{ Path string }

func (f FileStateStore) LoadShedded() ([]string, error) {
	data, err := os.ReadFile(f.Path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var state struct {
		SheddedLoads []string `json:"shedded_loads"`
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, fmt.Errorf("load_shedding: corrupt state file %s: %w", f.Path, err)
	}
	return state.SheddedLoads, nil
}

func (f FileStateStore) SaveShedded(loads []string) error {
	if loads == nil {
		loads = []string{}
	}
	data, err := json.Marshal(map[string]any{"shedded_loads": loads})
	if err != nil {
		return err
	}
	if dir := filepath.Dir(f.Path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return err
		}
	}
	tmp := f.Path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, f.Path)
}

// Controller manages real-time power monitoring and load shedding actions.
type Controller struct {
	bus events.Bus

	// actionMu serializes whole ProcessPowerReading evaluations so a shed
	// decision, its publish and its state commit cannot interleave.
	actionMu sync.Mutex

	mu            sync.Mutex
	config        LoadSheddingConfig
	overloadStart *time.Time
	recoveryStart *time.Time
	currentPower  float64
	sheddedLoads  []string // loads currently turned off by the controller
	lastActionAt  time.Time
	lastError     string
	store         StateStore
}

// NewController creates a new load shedding controller. Zero thresholds get
// defaults; an enabled-but-invalid configuration is disabled with a loud
// log instead of silently never firing (audit C08).
func NewController(cfg LoadSheddingConfig, bus events.Bus) *Controller {
	if cfg.MaxPowerWatts == 0 {
		cfg.MaxPowerWatts = 3300.0
	}
	if cfg.OverloadDuration == 0 {
		cfg.OverloadDuration = 60
	}
	if cfg.RecoveryWatts == 0 {
		cfg.RecoveryWatts = 2500.0
	}
	if cfg.RecoveryDelaySec == 0 {
		cfg.RecoveryDelaySec = 120
	}
	if err := cfg.Validate(); err != nil {
		slog.Error("load_shedding: invalid configuration, controller disabled", "error", err)
		cfg.Enabled = false
	}

	c := &Controller{bus: bus, config: cfg}
	if bus != nil {
		bus.Subscribe(events.EntityStateChanged, c.handleEntityStateChanged)
	}
	return c
}

// WithStateStore attaches persistence and restores the shed set from a
// previous run. Restored loads are eligible for restore on recovery even
// though this process did not shed them.
func (c *Controller) WithStateStore(store StateStore) *Controller {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.store = store
	if store != nil {
		loads, err := store.LoadShedded()
		if err != nil {
			c.lastError = err.Error()
			slog.Error("load_shedding: cannot restore shed state", "error", err)
		} else if len(loads) > 0 {
			c.sheddedLoads = append([]string(nil), loads...)
			slog.Warn("load_shedding: restored shed loads from previous run; they will be restored on recovery", "loads", loads)
		}
	}
	return c
}

// UpdateConfig validates and applies a new configuration. Invalid input is
// rejected and the previous configuration kept.
func (c *Controller) UpdateConfig(cfg LoadSheddingConfig) error {
	if cfg.MaxPowerWatts == 0 {
		cfg.MaxPowerWatts = 3300.0
	}
	if cfg.RecoveryWatts == 0 && cfg.Enabled {
		cfg.RecoveryWatts = 2500.0
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.config = cfg
	c.overloadStart = nil
	c.recoveryStart = nil
	return nil
}

// GetStatus returns the current controller status.
func (c *Controller) GetStatus() map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()

	var overloadDurationSec float64
	if c.overloadStart != nil {
		overloadDurationSec = time.Since(*c.overloadStart).Seconds()
	}

	return map[string]any{
		"enabled":             c.config.Enabled,
		"configured":          c.config.MeterEntityKey != "" && len(c.config.PriorityLoads) > 0,
		"meter_entity":        c.config.MeterEntityKey,
		"current_power_watts": c.currentPower,
		"max_power_watts":     c.config.MaxPowerWatts,
		"recovery_watts":      c.config.RecoveryWatts,
		"is_overloaded":       c.overloadStart != nil,
		"overload_seconds":    overloadDurationSec,
		"shedded_loads":       append([]string{}, c.sheddedLoads...),
		"priority_loads":      c.config.PriorityLoads,
		"last_error":          c.lastError,
	}
}

// ProcessPowerReading evaluates a power reading directly (useful for tests or periodic triggers).
func (c *Controller) ProcessPowerReading(ctx context.Context, power float64, now time.Time) error {
	if math.IsNaN(power) || math.IsInf(power, 0) || power < 0 {
		return fmt.Errorf("load_shedding: ignoring invalid power reading %v W", power)
	}
	c.actionMu.Lock()
	defer c.actionMu.Unlock()

	c.mu.Lock()
	if !c.config.Enabled {
		c.mu.Unlock()
		return nil
	}
	c.currentPower = power
	cfg := c.config

	var action, target string
	if power > cfg.MaxPowerWatts {
		c.recoveryStart = nil
		if c.overloadStart == nil {
			c.overloadStart = &now
		}
		if now.Sub(*c.overloadStart).Seconds() >= float64(cfg.OverloadDuration) {
			for _, load := range cfg.PriorityLoads {
				already := false
				for _, s := range c.sheddedLoads {
					if s == load {
						already = true
						break
					}
				}
				if !already {
					action, target = "turn_off", load
					break
				}
			}
			if target == "" {
				slog.Warn("load_shedding: all priority loads already shed, power still exceeds threshold", "power", power)
				c.overloadStart = &now
			}
		}
	} else {
		c.overloadStart = nil
		if power <= cfg.RecoveryWatts && len(c.sheddedLoads) > 0 {
			if c.recoveryStart == nil {
				c.recoveryStart = &now
			}
			if now.Sub(*c.recoveryStart).Seconds() >= float64(cfg.RecoveryDelaySec) {
				action, target = "turn_on", c.sheddedLoads[len(c.sheddedLoads)-1]
			}
		} else {
			c.recoveryStart = nil
		}
	}
	c.mu.Unlock()

	if action == "" {
		return nil
	}
	return c.dispatch(ctx, action, target, power, cfg, now)
}

// dispatch publishes the command FIRST and only commits controller state
// after the bus accepted it. A dropped command (queue full) therefore never
// leaves the controller believing a load was shed/restored (audit C08).
// Note: bus acceptance is not device confirmation; there is no read-back.
func (c *Controller) dispatch(ctx context.Context, service, target string, power float64, cfg LoadSheddingConfig, now time.Time) error {
	if c.bus == nil {
		err := fmt.Errorf("load_shedding: no event bus configured, cannot %s %s", service, target)
		c.setLastError(err)
		return err
	}
	err := c.bus.Publish(ctx, events.Event{
		ID:         uuid.NewString(),
		Type:       events.CommandRequested,
		OccurredAt: now,
		Source:     "energy.load_shedding",
		Payload: events.CommandPayload{
			EntityKey: target,
			Service:   service,
		}.Map(nil),
	})
	if err != nil {
		wrapped := fmt.Errorf("load_shedding: dispatch %s to %s failed, state unchanged: %w", service, target, err)
		c.setLastError(wrapped)
		return wrapped
	}

	c.mu.Lock()
	if service == "turn_off" {
		c.sheddedLoads = append(c.sheddedLoads, target)
		c.overloadStart = &now // give the shed load a chance to drop consumption
	} else {
		for i := len(c.sheddedLoads) - 1; i >= 0; i-- {
			if c.sheddedLoads[i] == target {
				c.sheddedLoads = append(c.sheddedLoads[:i], c.sheddedLoads[i+1:]...)
				break
			}
		}
		c.recoveryStart = &now
	}
	c.lastActionAt = now
	c.lastError = ""
	shedded := append([]string(nil), c.sheddedLoads...)
	store := c.store
	c.mu.Unlock()

	if store != nil {
		if err := store.SaveShedded(shedded); err != nil {
			// The command already went out; surface the persistence failure
			// loudly instead of pretending restart-safety exists.
			wrapped := fmt.Errorf("load_shedding: %s dispatched to %s but shed state could not be persisted: %w", service, target, err)
			c.setLastError(wrapped)
			slog.Error("load_shedding: persist shed state failed", "error", err)
			return wrapped
		}
	}

	slog.Info("load_shedding: dispatched", "service", service, "entity", target, "power", power)
	title, message, typ := "⚡ Distacco Carichi Anti-Blackout",
		fmt.Sprintf("Spento %s per sovraccarico rete (%.0f W > %.0f W).", target, power, cfg.MaxPowerWatts), "warning"
	if service == "turn_on" {
		title, message, typ = "✅ Ripristino Carico Elettrico",
			fmt.Sprintf("Riacceso %s dopo rientro potenza (%.0f W).", target, power), "info"
	}
	if err := c.bus.Publish(ctx, events.Event{
		ID:         uuid.NewString(),
		Type:       events.NotificationCreated,
		OccurredAt: now,
		Source:     "energy.load_shedding",
		Payload:    map[string]any{"title": title, "message": message, "type": typ},
	}); err != nil {
		slog.Warn("load_shedding: notification dropped", "error", err)
	}
	return nil
}

func (c *Controller) setLastError(err error) {
	c.mu.Lock()
	c.lastError = err.Error()
	c.mu.Unlock()
}

func (c *Controller) handleEntityStateChanged(ctx context.Context, evt events.Event) error {
	st, ok := events.ParseState(evt.Payload)
	if !ok {
		return nil
	}
	c.mu.Lock()
	meterKey := c.config.MeterEntityKey
	c.mu.Unlock()
	if meterKey == "" || st.EntityKey != meterKey {
		return nil
	}

	var power float64
	found := false
	if st.Attributes != nil {
		if p, ok := st.Attributes["power_w"].(float64); ok {
			power, found = p, true
		} else if p, ok := st.Attributes["power"].(float64); ok {
			power, found = p, true
		}
	}
	if !found {
		f, err := strconv.ParseFloat(strings.TrimSpace(st.State), 64)
		if err != nil {
			return nil
		}
		power = f
	}
	return c.ProcessPowerReading(ctx, power, time.Now().UTC())
}
