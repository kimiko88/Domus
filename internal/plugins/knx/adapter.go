package knx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/domus-hub/domus/internal/domain/entity"
	"github.com/domus-hub/domus/internal/domain/events"
	"github.com/domus-hub/domus/internal/plugins"
	"github.com/google/uuid"
)

// Ensure Adapter implements plugins.Adapter
var _ plugins.Adapter = (*Adapter)(nil)

// EntityMapping maps a KNX group address pair to a Domus Entity.
type EntityMapping struct {
	EntityKey      string `json:"entity_key"`
	Name           string `json:"name"`
	Domain         string `json:"domain"` // "light", "switch", "sensor", "climate"
	DPT            string `json:"dpt"`    // "1.001", "5.001", "9.001", "14.056"
	CommandAddress string `json:"command_address"`
	StateAddress   string `json:"state_address"`
	Unit           string `json:"unit,omitempty"`
	Writable       bool   `json:"writable"`

	// Parsed internal group address representations. hasCmd/hasState track
	// presence separately so group address 0/0/0 remains usable.
	cmdRaw   uint16
	stateRaw uint16
	hasCmd   bool
	hasState bool
}

// Config defines the configuration for a KNX integration instance.
type Config struct {
	IntegrationID string          `json:"integration_id"`
	GatewayAddr   string          `json:"gateway_addr"` // e.g. "192.168.1.200:3671"
	Entities      []EntityMapping `json:"entities"`
}

// Adapter bridges European KNX twisted-pair wired installations to the Domus event bus.
type Adapter struct {
	cfg          Config
	client       Client
	entityRepo   entity.Repository
	bus          events.Bus
	logger       *slog.Logger
	mu           sync.RWMutex
	running      bool
	unsubCommand func()
	addrMap      map[uint16]*EntityMapping
	keyMap       map[string]*EntityMapping
}

// NewAdapter creates a new KNX adapter instance.
func NewAdapter(
	cfg Config,
	client Client,
	entityRepo entity.Repository,
	bus events.Bus,
	logger *slog.Logger,
) (*Adapter, error) {
	if logger == nil {
		logger = slog.Default()
	}

	addrMap := make(map[uint16]*EntityMapping)
	keyMap := make(map[string]*EntityMapping)

	for i := range cfg.Entities {
		item := &cfg.Entities[i]
		if item.EntityKey == "" {
			return nil, fmt.Errorf("knx: entity mapping %d has no entity_key", i)
		}
		if _, dup := keyMap[item.EntityKey]; dup {
			return nil, fmt.Errorf("knx: duplicate entity_key %q in configuration", item.EntityKey)
		}
		claim := func(raw uint16, kind string) error {
			if prev, dup := addrMap[raw]; dup && prev.EntityKey != item.EntityKey {
				return fmt.Errorf("knx: group address %s claimed by both %s and %s (%s)", FormatGroupAddress(raw), prev.EntityKey, item.EntityKey, kind)
			}
			addrMap[raw] = item
			return nil
		}
		if item.CommandAddress != "" {
			cmdAddr, err := ParseGroupAddress(item.CommandAddress)
			if err != nil {
				return nil, fmt.Errorf("knx: entity %s invalid command address: %w", item.EntityKey, err)
			}
			item.cmdRaw, item.hasCmd = cmdAddr, true
			if err := claim(cmdAddr, "command"); err != nil {
				return nil, err
			}
		}
		if item.StateAddress != "" {
			stAddr, err := ParseGroupAddress(item.StateAddress)
			if err != nil {
				return nil, fmt.Errorf("knx: entity %s invalid state address: %w", item.EntityKey, err)
			}
			item.stateRaw, item.hasState = stAddr, true
			if err := claim(stAddr, "state"); err != nil {
				return nil, err
			}
		}
		keyMap[item.EntityKey] = item
	}

	return &Adapter{
		cfg:        cfg,
		client:     client,
		entityRepo: entityRepo,
		bus:        bus,
		logger:     logger.With("plugin", "knx", "id", cfg.IntegrationID),
		addrMap:    addrMap,
		keyMap:     keyMap,
	}, nil
}

// ID returns the unique integration ID.
func (a *Adapter) ID() string {
	return a.cfg.IntegrationID
}

// Type returns the adapter type key.
func (a *Adapter) Type() string {
	return "knx"
}

// HealthCheck verifies if the KNX client connection is alive.
func (a *Adapter) HealthCheck(ctx context.Context) error {
	if a.client == nil || !a.client.IsConnected() {
		return fmt.Errorf("knx: gateway %s not connected", a.cfg.GatewayAddr)
	}
	return nil
}

// Start registers entities, subscribes to inbound telegrams, and connects to the bus.
func (a *Adapter) Start(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.running {
		return nil
	}

	// 1. Create entities in database if repository is provided
	if a.entityRepo != nil {
		for _, mapping := range a.keyMap {
			domain := mapping.Domain
			if domain == "" {
				domain = "switch"
			}
			ent := &entity.Entity{
				ID:                mapping.EntityKey,
				EntityKey:         mapping.EntityKey,
				Name:              mapping.Name,
				Domain:            domain,
				UnitOfMeasurement: mapping.Unit,
				Writable:          mapping.Writable,
				State:             "null",
				Attributes:        "{}",
				Available:         a.client.IsConnected(),
				LastChangedAt:     time.Now().UTC(),
				LastUpdatedAt:     time.Now().UTC(),
			}
			_ = a.entityRepo.Create(ctx, ent)
		}
	}

	// 2. Set inbound telegram handler and negotiate the tunnel. A gateway
	// that refuses/ignores CONNECT is a hard start failure, not a warning
	// behind a "started" adapter (audit C14).
	if a.client != nil {
		a.client.SetInboundHandler(a.handleInboundTelegram)
		if err := a.client.Connect(ctx); err != nil {
			return fmt.Errorf("knx: tunnel to %s failed: %w", a.cfg.GatewayAddr, err)
		}
		// Ask every state address for its current value (GroupValueRead,
		// APCI 0x0000) so entities are not "unknown" until a spontaneous
		// telegram happens by.
		for _, mapping := range a.keyMap {
			if mapping.hasState {
				if err := a.client.SendTelegram(mapping.stateRaw, 0x0000, nil); err != nil {
					a.logger.Warn("knx: initial GroupValueRead failed", "entity", mapping.EntityKey, "err", err)
				}
			}
		}
	}

	// 3. Subscribe to outbound commands from Domus
	if a.bus != nil {
		a.unsubCommand = a.bus.Subscribe(events.CommandRequested, a.handleOutboundCommand)
	}

	a.running = true
	a.logger.Info("knx adapter started", "gateway", a.cfg.GatewayAddr, "entities", len(a.keyMap))
	return nil
}

// Stop disconnects the client and cleans up listeners.
func (a *Adapter) Stop(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if !a.running {
		return nil
	}

	a.running = false
	if a.unsubCommand != nil {
		a.unsubCommand()
		a.unsubCommand = nil
	}

	if a.client != nil {
		_ = a.client.Close()
	}

	a.logger.Info("knx adapter stopped")
	return nil
}

// handleInboundTelegram is called by the KNX UDP client upon receiving an L_Data.ind telegram.
func (a *Adapter) handleInboundTelegram(frame *CEMIFrame) {
	if frame == nil || !frame.IsGroup {
		return
	}

	a.mu.RLock()
	mapping, exists := a.addrMap[frame.Destination]
	a.mu.RUnlock()

	if !exists {
		return // Telegram not mapped to any Domus entity
	}

	val, stateStr, err := a.decodeTelegramData(mapping.DPT, frame.Data)
	if err != nil {
		a.logger.Debug("failed to decode knx telegram", "entity", mapping.EntityKey, "err", err)
		return
	}

	ctx := context.Background()
	stateJSON, _ := json.Marshal(stateStr)

	if a.entityRepo != nil {
		_ = a.entityRepo.UpdateState(ctx, mapping.EntityKey, string(stateJSON), "{}", true, time.Now().UTC())
	}

	if a.bus != nil {
		_ = a.bus.Publish(ctx, events.Event{
			ID:         uuid.NewString(),
			Type:       events.EntityStateChanged,
			OccurredAt: time.Now().UTC(),
			Source:     "knx",
			Payload: events.StatePayload{
				EntityKey: mapping.EntityKey,
				State:     stateStr,
			}.Map(map[string]any{
				"new_state": val,
				"unit":      mapping.Unit,
				"last_seen": time.Now().UTC().Format(time.RFC3339),
			}),
		})
	}
}

func (a *Adapter) decodeTelegramData(dpt string, data []byte) (any, string, error) {
	switch dpt {
	case DPT1_Switch:
		if len(data) == 0 {
			return false, "off", errors.New("missing data for DPT1")
		}
		b := DecodeDPT1(data[0])
		if b {
			return true, "on", nil
		}
		return false, "off", nil

	case DPT5_Scaling:
		if len(data) == 0 {
			return 0.0, "0", errors.New("missing data for DPT5")
		}
		pct := DecodeDPT5(data[0])
		return pct, fmt.Sprintf("%.1f", pct), nil

	case DPT9_Temperature:
		temp, err := DecodeDPT9(data)
		if err != nil {
			return 0.0, "0", err
		}
		return temp, fmt.Sprintf("%.2f", temp), nil

	case DPT14_Power:
		pwr, err := DecodeDPT14(data)
		if err != nil {
			return 0.0, "0", err
		}
		return pwr, fmt.Sprintf("%.1f", pwr), nil

	default:
		return nil, "", fmt.Errorf("unsupported DPT %s", dpt)
	}
}

// handleOutboundCommand translates Domus commands into KNX group telegrams.
func (a *Adapter) handleOutboundCommand(ctx context.Context, ev events.Event) error {
	parsed, ok := events.ParseCommand(ev.Payload)
	if !ok {
		return nil
	}
	entityKey, service := parsed.EntityKey, parsed.Service

	a.mu.RLock()
	mapping, exists := a.keyMap[entityKey]
	a.mu.RUnlock()

	if !exists || !mapping.Writable || !mapping.hasCmd {
		return nil // Not handled or read-only
	}

	var data []byte
	apci := uint16(0x0080) // GroupValueWrite
	paramFloat := func(keys ...string) (float64, bool) {
		for _, k := range keys {
			if v, ok := parsed.Params[k].(float64); ok {
				return v, true
			}
		}
		return 0, false
	}

	switch mapping.DPT {
	case DPT1_Switch:
		if service != "turn_on" && service != "turn_off" {
			return fmt.Errorf("knx: unsupported service %q for DPT1 entity %s", service, entityKey)
		}
		data = []byte{EncodeDPT1(service == "turn_on")}

	case DPT5_Scaling:
		var val float64
		switch service {
		case "turn_off":
			val = 0
		case "turn_on", "set_level", "set_brightness":
			v, found := paramFloat("brightness", "value", "level")
			if !found {
				if service != "turn_on" {
					return fmt.Errorf("knx: %s for %s requires brightness/value param", service, entityKey)
				}
				v = 100
			}
			val = v
		default:
			return fmt.Errorf("knx: unsupported service %q for DPT5 entity %s", service, entityKey)
		}
		if val < 0 || val > 100 {
			return fmt.Errorf("knx: scaling value %v out of range 0-100 for %s", val, entityKey)
		}
		data = []byte{EncodeDPT5(val)}

	case DPT9_Temperature:
		if service != "set_temperature" {
			return fmt.Errorf("knx: unsupported service %q for DPT9 entity %s", service, entityKey)
		}
		val, found := paramFloat("temperature", "value")
		if !found {
			return fmt.Errorf("knx: set_temperature for %s requires temperature param", entityKey)
		}
		var err error
		data, err = EncodeDPT9(val)
		if err != nil {
			return err
		}

	default:
		return fmt.Errorf("knx: writing DPT %s not supported", mapping.DPT)
	}

	if a.client != nil {
		if err := a.client.SendTelegram(mapping.cmdRaw, apci, data); err != nil {
			a.logger.Error("failed to send knx telegram", "entity", entityKey, "err", err)
			return err
		}
	}
	return nil
}
