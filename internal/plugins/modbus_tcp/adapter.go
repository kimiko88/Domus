package modbus_tcp

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"sync"
	"time"

	"github.com/domus-hub/domus/internal/domain/entity"
	"github.com/domus-hub/domus/internal/domain/events"
	"github.com/domus-hub/domus/internal/plugins"
	"github.com/google/uuid"
)

// Ensure Adapter implements plugins.Adapter
var _ plugins.Adapter = (*Adapter)(nil)

// RegisterMapping maps a Modbus register or coil to a Domus Entity.
type RegisterMapping struct {
	EntityKey    string    `json:"entity_key"`
	Name         string    `json:"name"`
	FunctionCode byte      `json:"function_code"` // 0x01 (Coils), 0x03 (Holding), 0x04 (Input)
	Address      uint16    `json:"address"`
	DataType     DataType  `json:"data_type"`
	WordOrder    WordOrder `json:"word_order,omitempty"`
	Scale        float64   `json:"scale,omitempty"`
	Unit         string    `json:"unit,omitempty"`
	Writable     bool      `json:"writable"`
}

// Config defines the Modbus TCP integration settings.
type Config struct {
	IntegrationID string            `json:"integration_id"`
	Host          string            `json:"host"`
	Port          int               `json:"port"`
	UnitID        uint8             `json:"unit_id"`
	PollInterval  time.Duration     `json:"poll_interval"`
	Registers     []RegisterMapping `json:"registers"`
}

// Adapter bridges industrial Modbus TCP devices (inverters, heat pumps, power meters) into Domus.
type Adapter struct {
	cfg        Config
	client     Client
	entityRepo entity.Repository
	bus        events.Bus
	logger     *slog.Logger
	// lifecycleMu serializes Start/Stop; mu guards state only and is never
	// held during network/DB I/O.
	lifecycleMu  sync.Mutex
	mu           sync.Mutex
	running      bool
	cancelFn     context.CancelFunc
	unsubCommand func()
	lastValues   map[string]any
	available    map[string]bool
}

// NewAdapter constructs a new Modbus TCP Adapter.
func NewAdapter(
	cfg Config,
	client Client,
	entityRepo entity.Repository,
	bus events.Bus,
	logger *slog.Logger,
) *Adapter {
	if cfg.Port <= 0 {
		cfg.Port = 502
	}
	if cfg.UnitID == 0 {
		cfg.UnitID = 1
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 5 * time.Second
	}
	if logger == nil {
		logger = slog.Default()
	}

	return &Adapter{
		cfg:        cfg,
		client:     client,
		entityRepo: entityRepo,
		bus:        bus,
		logger:     logger.With("plugin", "modbus_tcp", "id", cfg.IntegrationID),
		lastValues: make(map[string]any),
		available:  make(map[string]bool),
	}
}

// ID returns the unique integration ID.
func (a *Adapter) ID() string {
	return a.cfg.IntegrationID
}

// Type returns the adapter type key.
func (a *Adapter) Type() string {
	return "modbus_tcp"
}

// HealthCheck verifies whether the Modbus TCP client is actively connected.
func (a *Adapter) HealthCheck(ctx context.Context) error {
	if a.client == nil || !a.client.IsConnected() {
		return fmt.Errorf("modbus_tcp: device %s:%d not connected", a.cfg.Host, a.cfg.Port)
	}
	return nil
}

// Start boots up the background polling routine and event bus command listener.
func (a *Adapter) Start(ctx context.Context) error {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()

	a.mu.Lock()
	if a.running {
		a.mu.Unlock()
		return nil
	}
	a.mu.Unlock()

	// 1. Attempt initial connection (non-fatal if temporarily offline, poller will retry)
	if err := a.client.Connect(ctx); err != nil {
		a.logger.Warn("initial modbus connection failed, will retry during poll", "err", err)
	}

	// 2. Ensure entities exist in repository
	if a.entityRepo != nil {
		for _, reg := range a.cfg.Registers {
			domain := "sensor"
			if reg.DataType == TypeBool {
				if reg.Writable {
					domain = "switch"
				} else {
					domain = "binary_sensor"
				}
			}

			ent := &entity.Entity{
				ID:                reg.EntityKey,
				EntityKey:         reg.EntityKey,
				Name:              reg.Name,
				Domain:            domain,
				UnitOfMeasurement: reg.Unit,
				Writable:          reg.Writable,
				State:             "null",
				Attributes:        "{}",
				Available:         a.client.IsConnected(),
				LastChangedAt:     time.Now().UTC(),
				LastUpdatedAt:     time.Now().UTC(),
			}
			_ = a.entityRepo.Create(ctx, ent)
		}
	}

	// 3. Subscribe to outbound commands
	var unsub func()
	if a.bus != nil {
		unsub = a.bus.Subscribe(events.CommandRequested, a.handleOutboundCommand)
	}

	// 4. Start background poller
	pollCtx, cancel := context.WithCancel(context.Background())
	a.mu.Lock()
	a.unsubCommand = unsub
	a.cancelFn = cancel
	a.running = true
	a.mu.Unlock()

	go a.pollLoop(pollCtx)

	a.logger.Info("modbus_tcp adapter started", "host", a.cfg.Host, "port", a.cfg.Port)
	return nil
}

// Stop shuts down the poller and closes the connection.
func (a *Adapter) Stop(ctx context.Context) error {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()

	a.mu.Lock()
	if !a.running {
		a.mu.Unlock()
		return nil
	}
	a.running = false
	cancelFn, unsub := a.cancelFn, a.unsubCommand
	a.cancelFn, a.unsubCommand = nil, nil
	a.mu.Unlock()

	if cancelFn != nil {
		cancelFn()
	}
	if unsub != nil {
		unsub()
	}
	if a.client != nil {
		_ = a.client.Close()
	}

	a.logger.Info("modbus_tcp adapter stopped")
	return nil
}

func (a *Adapter) pollLoop(ctx context.Context) {
	ticker := time.NewTicker(a.cfg.PollInterval)
	defer ticker.Stop()

	// Initial immediate poll
	a.pollOnce(ctx)

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.pollOnce(ctx)
		}
	}
}

func (a *Adapter) pollOnce(ctx context.Context) {
	if !a.client.IsConnected() {
		if err := a.client.Connect(ctx); err != nil {
			a.logger.Debug("modbus reconnect attempt failed", "err", err)
			return
		}
	}

	for _, reg := range a.cfg.Registers {
		val, err := a.readRegister(ctx, reg)
		if err != nil {
			a.markUnavailable(ctx, reg, err)
			continue
		}

		a.processValue(ctx, reg, val)
	}
}

func (a *Adapter) readRegister(ctx context.Context, reg RegisterMapping) (any, error) {
	txID := a.client.NextTxID()
	var req []byte
	var qty uint16 = 1

	switch reg.DataType {
	case TypeInt32, TypeUint32, TypeFloat32:
		qty = 2
	}

	switch reg.FunctionCode {
	case FuncReadCoils:
		req = BuildReadCoils(txID, a.cfg.UnitID, reg.Address, 1)
	case FuncReadHoldingRegisters:
		req = BuildReadHoldingRegisters(txID, a.cfg.UnitID, reg.Address, qty)
	case FuncReadInputRegisters:
		req = BuildReadInputRegisters(txID, a.cfg.UnitID, reg.Address, qty)
	default:
		return nil, fmt.Errorf("unsupported function code 0x%02X", reg.FunctionCode)
	}

	respPDU, err := a.client.RoundTrip(ctx, req)
	if err != nil {
		return nil, err
	}

	dataBytes, err := ParseReadResponse(reg.FunctionCode, respPDU)
	if err != nil {
		return nil, err
	}

	return DecodeRegisterValue(dataBytes, reg.DataType, reg.WordOrder, reg.Scale)
}

// markUnavailable flips the entity to unavailable once per outage instead
// of leaving the last value looking live forever (C24).
func (a *Adapter) markUnavailable(ctx context.Context, reg RegisterMapping, cause error) {
	a.mu.Lock()
	wasAvailable, known := a.available[reg.EntityKey]
	a.available[reg.EntityKey] = false
	lastVal := a.lastValues[reg.EntityKey]
	a.mu.Unlock()
	if known && !wasAvailable {
		return // already reported for this outage
	}
	a.logger.Warn("read register failed; marking entity unavailable", "entity", reg.EntityKey, "err", cause)
	if a.entityRepo != nil {
		stateJSON, _ := json.Marshal(fmt.Sprintf("%v", lastVal))
		_ = a.entityRepo.UpdateState(ctx, reg.EntityKey, string(stateJSON), "{}", false, time.Now().UTC())
	}
}

func (a *Adapter) processValue(ctx context.Context, reg RegisterMapping, val any) {
	a.mu.Lock()
	prevVal, exists := a.lastValues[reg.EntityKey]
	a.lastValues[reg.EntityKey] = val
	a.available[reg.EntityKey] = true
	a.mu.Unlock()

	stateStr := fmt.Sprintf("%v", val)
	if b, ok := val.(bool); ok {
		if b {
			stateStr = "on"
		} else {
			stateStr = "off"
		}
	}

	stateJSON, _ := json.Marshal(stateStr)

	// Update entity repository
	if a.entityRepo != nil {
		_ = a.entityRepo.UpdateState(ctx, reg.EntityKey, string(stateJSON), "{}", true, time.Now().UTC())
	}

	// Publish state change if changed or first sample
	if !exists || prevVal != val {
		if a.bus != nil {
			_ = a.bus.Publish(ctx, events.Event{
				ID:         uuid.NewString(),
				Type:       events.EntityStateChanged,
				OccurredAt: time.Now().UTC(),
				Source:     "modbus_tcp",
				Payload: events.StatePayload{
					EntityKey: reg.EntityKey,
					State:     stateStr,
				}.Map(map[string]any{
					"old_state": prevVal,
					"new_state": val,
					"unit":      reg.Unit,
					"last_seen": time.Now().UTC().Format(time.RFC3339),
				}),
			})
		}
	}
}

func (a *Adapter) handleOutboundCommand(ctx context.Context, ev events.Event) error {
	parsed, ok := events.ParseCommand(ev.Payload)
	if !ok {
		return nil
	}
	entityID, service := parsed.EntityKey, parsed.Service

	var targetReg *RegisterMapping
	for _, reg := range a.cfg.Registers {
		if reg.EntityKey == entityID && reg.Writable {
			targetReg = &reg
			break
		}
	}

	if targetReg == nil {
		return nil // Not handled by this adapter
	}

	txID := a.client.NextTxID()

	if targetReg.FunctionCode == FuncReadCoils || targetReg.DataType == TypeBool {
		if service != "turn_on" && service != "turn_off" {
			return fmt.Errorf("modbus_tcp: unsupported service %q for bool register %s", service, targetReg.EntityKey)
		}
		on := (service == "turn_on")
		req := BuildWriteSingleCoil(txID, a.cfg.UnitID, targetReg.Address, on)
		_, err := a.client.RoundTrip(ctx, req)
		if err != nil {
			a.logger.Error("write coil failed", "entity", targetReg.EntityKey, "err", err)
			return err
		}
		a.processValue(ctx, *targetReg, on)
		return nil
	}

	switch service {
	case "set_value", "set_temperature", "set_percentage":
	default:
		return fmt.Errorf("modbus_tcp: unsupported service %q for numeric register %s", service, targetReg.EntityKey)
	}
	valNum, ok := numericParam(parsed.Params["value"])
	if !ok {
		return fmt.Errorf("modbus_tcp: service %q for %s requires a numeric value param", service, targetReg.EntityKey)
	}
	rawVal, err := encodeRegisterValue(*targetReg, valNum)
	if err != nil {
		return err
	}
	req := BuildWriteSingleRegister(txID, a.cfg.UnitID, targetReg.Address, rawVal)
	if _, err := a.client.RoundTrip(ctx, req); err != nil {
		a.logger.Error("write register failed", "entity", targetReg.EntityKey, "err", err)
		return err
	}
	a.processValue(ctx, *targetReg, valNum)

	return nil
}

func numericParam(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}

// encodeRegisterValue converts an engineering value to the raw register
// word, rejecting NaN/Inf, out-of-range and non-integral scaled values
// instead of truncating them into a different physical setpoint (C24/C34).
// 32-bit types are rejected: a single-register write would silently drop
// half the value.
func encodeRegisterValue(reg RegisterMapping, val float64) (uint16, error) {
	if math.IsNaN(val) || math.IsInf(val, 0) {
		return 0, fmt.Errorf("modbus_tcp: value for %s must be finite", reg.EntityKey)
	}
	scale := reg.Scale
	if scale == 0 {
		scale = 1
	}
	if scale < 0 || math.IsNaN(scale) || math.IsInf(scale, 0) {
		return 0, fmt.Errorf("modbus_tcp: invalid scale %v for %s", reg.Scale, reg.EntityKey)
	}
	scaled := val / scale
	rounded := math.Round(scaled)
	if math.Abs(scaled-rounded) > 1e-6 {
		return 0, fmt.Errorf("modbus_tcp: value %v for %s is not representable at scale %v", val, reg.EntityKey, scale)
	}
	switch reg.DataType {
	case TypeInt16:
		if rounded < math.MinInt16 || rounded > math.MaxInt16 {
			return 0, fmt.Errorf("modbus_tcp: value %v out of int16 range for %s", val, reg.EntityKey)
		}
		return uint16(int16(rounded)), nil
	case TypeUint16, "":
		if rounded < 0 || rounded > math.MaxUint16 {
			return 0, fmt.Errorf("modbus_tcp: value %v out of uint16 range for %s", val, reg.EntityKey)
		}
		return uint16(rounded), nil
	default:
		return 0, fmt.Errorf("modbus_tcp: writing %s register %s is not supported (would truncate to one register)", reg.DataType, reg.EntityKey)
	}
}
