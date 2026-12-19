package brand

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/domus-hub/domus/internal/domain/device"
	"github.com/domus-hub/domus/internal/domain/entity"
	"github.com/domus-hub/domus/internal/domain/events"
	"github.com/domus-hub/domus/internal/domain/integration"
	"github.com/google/uuid"
)

var keySanitizer = regexp.MustCompile(`[^a-zA-Z0-9_]`)

// Service manages smart home brand catalog, auto-discovery, zero-cloud pairing, and direct HTTP/RPC command execution.
type SecretCipher interface {
	Encrypt(plaintext string) (string, error)
	Decrypt(ciphertext string) (string, error)
}

type Service struct {
	deviceRepo      device.Repository
	entityRepo      entity.Repository
	integrationRepo integration.Repository
	bus             events.Bus
	scanner         *Scanner
	httpClient      *http.Client
	secretCipher    SecretCipher

	mu                sync.RWMutex
	discoveredDevices map[string]*DiscoveredDevice
	pairedDevices     map[string]*PairedDeviceRuntime // Keyed by entity_key

	// DiscoveryTimeout bounds one mDNS+SSDP scan. discoverFn is replaceable
	// in tests; production uses real multicast discovery.
	DiscoveryTimeout time.Duration
	discoverFn       func(ctx context.Context, timeout time.Duration) []discoveryCandidate
}

// NewService constructs a brand management and auto-discovery service.
func NewService(
	devRepo device.Repository,
	entRepo entity.Repository,
	intRepo integration.Repository,
	bus events.Bus,
	client *http.Client,
) *Service {
	if client == nil {
		client = &http.Client{Timeout: 3 * time.Second}
	}
	// Commands sent to a paired device must obey the same no-redirect policy
	// as discovery; otherwise a compromised device could redirect requests.
	safeClient := *client
	safeClient.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	if safeClient.Timeout <= 0 {
		safeClient.Timeout = 3 * time.Second
	}
	client = &safeClient

	s := &Service{
		deviceRepo:        devRepo,
		entityRepo:        entRepo,
		integrationRepo:   intRepo,
		bus:               bus,
		scanner:           NewScanner(client),
		httpClient:        client,
		discoveredDevices: make(map[string]*DiscoveredDevice),
		pairedDevices:     make(map[string]*PairedDeviceRuntime),
		DiscoveryTimeout:  2 * time.Second,
		discoverFn:        discoverCandidates,
	}

	if bus != nil {
		bus.Subscribe(events.CommandRequested, s.handleCommandEvent)
	}

	return s
}

// WithSecretCipher enables authenticated encryption for device credentials at rest.
func (s *Service) WithSecretCipher(cipher SecretCipher) *Service {
	s.secretCipher = cipher
	return s
}

// GetCatalog returns the full brand ecosystem catalog.
func (s *Service) GetCatalog() []BrandCatalogEntry {
	return DefaultCatalog()
}

// ListDiscovered returns all currently discovered brand devices.
func (s *Service) ListDiscovered() []*DiscoveredDevice {
	s.mu.RLock()
	defer s.mu.RUnlock()

	res := make([]*DiscoveredDevice, 0, len(s.discoveredDevices))
	for _, d := range s.discoveredDevices {
		res = append(res, d)
	}
	return res
}

// ProbeIP probes a specific IP address and registers the discovered device.
func (s *Service) ProbeIP(ctx context.Context, ip string, brandHint BrandIdentifier) (*DiscoveredDevice, error) {
	dev, err := s.scanner.ProbeIP(ctx, ip, brandHint)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	s.discoveredDevices[dev.ID] = dev
	s.mu.Unlock()

	return dev, nil
}

// Scan with an explicit target probes that IP. With no target it runs real
// mDNS (DNS-SD) + SSDP discovery on the local link and identifies every
// candidate IP with the HTTP signature probes (audit C09). Candidates that
// match no supported brand are dropped, never guessed. Discovery does not
// cross VLANs/client isolation; brands advertising neither mDNS nor SSDP
// (Kasa/Tapo, Nanoleaf, Yeelight) need manual IP entry and are not claimed
// as auto-discovered.
func (s *Service) Scan(ctx context.Context, target string) ([]*DiscoveredDevice, error) {
	target = strings.TrimSpace(target)
	if target != "" {
		dev, err := s.ProbeIP(ctx, target, "")
		if err != nil {
			return nil, err
		}
		return []*DiscoveredDevice{dev}, nil
	}

	candidates := s.discoverFn(ctx, s.DiscoveryTimeout)
	var wg sync.WaitGroup
	sem := make(chan struct{}, 16)
	for _, cand := range candidates {
		wg.Add(1)
		go func(cand discoveryCandidate) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			dev, err := s.scanner.ProbeIP(ctx, cand.IP, "")
			if err != nil || dev == nil {
				slog.Debug("brand: discovered candidate not a supported device",
					"ip", cand.IP, "source", cand.Source, "detail", cand.Detail)
				return
			}
			s.mu.Lock()
			s.discoveredDevices[dev.ID] = dev
			s.mu.Unlock()
		}(cand)
	}
	wg.Wait()
	return s.ListDiscovered(), nil
}

// PairDevice provisions a discovered brand device into Domus Device and Entity repositories with 1-click.
func (s *Service) PairDevice(ctx context.Context, req PairRequest) (*device.Device, []*entity.Entity, error) {
	if req.IP == "" {
		return nil, nil, fmt.Errorf("brand: target ip is required")
	}
	if req.AuthToken != "" && s.secretCipher == nil {
		return nil, nil, fmt.Errorf("brand: credential encryption is unavailable; refusing to persist a plaintext token")
	}

	// 1. Identify device if not already discovered
	s.mu.RLock()
	var disc *DiscoveredDevice
	for _, d := range s.discoveredDevices {
		if d.IP == req.IP {
			disc = d
			break
		}
	}
	s.mu.RUnlock()

	if disc == nil {
		var err error
		disc, err = s.scanner.ProbeIP(ctx, req.IP, req.Brand)
		if err != nil {
			return nil, nil, fmt.Errorf("brand: failed to probe device at %s: %w", req.IP, err)
		}
		s.mu.Lock()
		s.discoveredDevices[disc.ID] = disc
		s.mu.Unlock()
	}

	name := req.Name
	if name == "" {
		name = disc.Name
	}

	// 2. Ensure brand integration record exists in integration repository
	intID := fmt.Sprintf("integration_%s_direct", disc.Brand)
	if s.integrationRepo != nil {
		_, err := s.integrationRepo.GetByID(ctx, intID)
		if err != nil {
			// Create brand integration
			now := time.Now().UTC()
			_ = s.integrationRepo.Create(ctx, &integration.Integration{
				ID:        intID,
				Type:      string(disc.Brand),
				Name:      fmt.Sprintf("%s Direct Local", strings.ToUpper(string(disc.Brand))),
				Enabled:   true,
				Status:    "connected",
				CreatedAt: now,
				UpdatedAt: now,
			})
		}
	}

	// 3. Create or reuse the Device record. Pairing is idempotent per
	// (integration, external ID = MAC or brand+IP): re-pairing updates the
	// existing device instead of duplicating device+entities (audit C09).
	extID := disc.MAC
	if extID == "" {
		extID = fmt.Sprintf("%s_%s", disc.Brand, disc.IP)
	}

	metadata := map[string]any{
		"ip":       disc.IP,
		"port":     disc.Port,
		"brand":    string(disc.Brand),
		"model":    disc.Model,
		"firmware": disc.Firmware,
	}
	if req.AuthToken != "" {
		if s.secretCipher == nil {
			return nil, nil, fmt.Errorf("brand: credential encryption is unavailable; refusing to persist a plaintext token")
		}
		encryptedToken, err := s.secretCipher.Encrypt(req.AuthToken)
		if err != nil {
			return nil, nil, fmt.Errorf("brand: failed to encrypt device credential: %w", err)
		}
		metadata["auth_token_enc"] = encryptedToken
	}
	metaJSON, err := json.Marshal(metadata)
	if err != nil {
		return nil, nil, fmt.Errorf("brand: failed to encode device metadata: %w", err)
	}

	now := time.Now().UTC()
	var dev *device.Device
	if s.deviceRepo != nil {
		if existing, err := s.deviceRepo.GetByExternalID(ctx, intID, extID); err == nil && existing != nil {
			dev = existing
			dev.Name = name
			dev.Model = disc.Model
			dev.Online = true
			dev.Metadata = string(metaJSON)
			if req.AreaID != "" {
				dev.AreaID = req.AreaID
			}
			dev.UpdatedAt = now
			if err := s.deviceRepo.Update(ctx, dev); err != nil {
				return nil, nil, fmt.Errorf("brand: failed to update paired device: %w", err)
			}
		}
	}
	if dev == nil {
		dev = &device.Device{
			ID:            uuid.NewString(),
			IntegrationID: intID,
			ExternalID:    extID,
			Name:          name,
			Manufacturer:  string(disc.Brand),
			Model:         disc.Model,
			AreaID:        req.AreaID,
			Online:        true,
			Metadata:      string(metaJSON),
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		if s.deviceRepo != nil {
			if err := s.deviceRepo.Create(ctx, dev); err != nil {
				return nil, nil, fmt.Errorf("brand: failed to persist device: %w", err)
			}
		}
	}
	devID := dev.ID

	// 4. Create or reuse entities. Creation errors are surfaced, and a
	// pairing that yields zero entities is a failure, not a success.
	cleanBaseName := keySanitizer.ReplaceAllString(strings.ToLower(name), "_")
	var createdEntities []*entity.Entity
	var runtimeKeys []string

	for _, sug := range disc.SuggestedEntities {
		entKey := fmt.Sprintf("%s.%s_%s", sug.Domain, cleanBaseName, sug.KeySuffix)
		if s.entityRepo != nil {
			if existing, err := s.entityRepo.GetByKey(ctx, entKey); err == nil && existing != nil {
				createdEntities = append(createdEntities, existing)
				runtimeKeys = append(runtimeKeys, entKey)
				continue
			}
		}
		initState := `{"state":false}`
		if sug.Domain == "sensor" {
			initState = `{"value":0.0}`
		}
		ent := &entity.Entity{
			ID:                uuid.NewString(),
			DeviceID:          devID,
			EntityKey:         entKey,
			Domain:            sug.Domain,
			Name:              fmt.Sprintf("%s %s", name, sug.Name),
			Icon:              sug.Icon,
			UnitOfMeasurement: sug.UnitOfMeasurement,
			Writable:          sug.Writable,
			State:             initState,
			Attributes:        `{}`,
			Available:         true,
			AreaID:            req.AreaID,
			LastChangedAt:     now,
			LastUpdatedAt:     now,
		}
		if s.entityRepo != nil {
			if err := s.entityRepo.Create(ctx, ent); err != nil {
				return nil, nil, fmt.Errorf("brand: failed to create entity %s: %w", entKey, err)
			}
		}
		createdEntities = append(createdEntities, ent)
		runtimeKeys = append(runtimeKeys, entKey)
	}
	if len(createdEntities) == 0 {
		return nil, nil, fmt.Errorf("brand: pairing %s produced no entities", disc.IP)
	}

	// 5. Store in runtime map for command routing. The same information is
	// persisted in device metadata + entities, so RestorePairedDevices can
	// rebuild this map after a restart.
	runtime := &PairedDeviceRuntime{
		DeviceID:   devID,
		Brand:      disc.Brand,
		IP:         disc.IP,
		Port:       disc.Port,
		Model:      disc.Model,
		AuthToken:  req.AuthToken,
		EntityKeys: runtimeKeys,
	}

	s.mu.Lock()
	for _, k := range runtimeKeys {
		s.pairedDevices[k] = runtime
	}
	disc.Status = "paired"
	s.mu.Unlock()

	return dev, createdEntities, nil
}

// RestorePairedDevices rebuilds the runtime routing map from persisted
// devices/entities (audit C09: pairing must survive restart). Devices whose
// metadata lacks a brand/IP are skipped; an encrypted token that cannot be
// decrypted is reported and that device is left unrouted rather than
// commanded without credentials.
func (s *Service) RestorePairedDevices(ctx context.Context) (int, error) {
	if s.deviceRepo == nil || s.entityRepo == nil {
		return 0, nil
	}
	devices, err := s.deviceRepo.List(ctx, device.ListFilter{})
	if err != nil {
		return 0, fmt.Errorf("brand: list devices for restore: %w", err)
	}
	restored := 0
	var firstErr error
	for _, dev := range devices {
		if !strings.HasPrefix(dev.IntegrationID, "integration_") || !strings.HasSuffix(dev.IntegrationID, "_direct") {
			continue
		}
		var meta struct {
			IP           string `json:"ip"`
			Port         int    `json:"port"`
			Brand        string `json:"brand"`
			Model        string `json:"model"`
			AuthTokenEnc string `json:"auth_token_enc"`
		}
		if err := json.Unmarshal([]byte(dev.Metadata), &meta); err != nil || meta.IP == "" || meta.Brand == "" {
			continue
		}
		token := ""
		if meta.AuthTokenEnc != "" {
			if s.secretCipher == nil {
				if firstErr == nil {
					firstErr = fmt.Errorf("brand: device %s has an encrypted token but no cipher is configured", dev.ID)
				}
				continue
			}
			plain, err := s.secretCipher.Decrypt(meta.AuthTokenEnc)
			if err != nil {
				if firstErr == nil {
					firstErr = fmt.Errorf("brand: decrypt token for device %s: %w", dev.ID, err)
				}
				continue
			}
			token = plain
		}
		entities, err := s.entityRepo.List(ctx, entity.ListFilter{DeviceID: dev.ID})
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		// Mock/legacy repos may ignore the filter; enforce it here.
		var keys []string
		for _, ent := range entities {
			if ent.DeviceID == dev.ID {
				keys = append(keys, ent.EntityKey)
			}
		}
		if len(keys) == 0 {
			continue
		}
		runtime := &PairedDeviceRuntime{
			DeviceID: dev.ID, Brand: BrandIdentifier(meta.Brand), IP: meta.IP,
			Port: meta.Port, Model: meta.Model, AuthToken: token, EntityKeys: keys,
		}
		s.mu.Lock()
		for _, k := range keys {
			s.pairedDevices[k] = runtime
		}
		s.mu.Unlock()
		restored++
	}
	if restored > 0 {
		slog.Info("brand: restored paired device routing from database", "devices", restored)
	}
	return restored, firstErr
}

// SendCommand executes direct HTTP/RPC command against paired smart home brand hardware.
// Unknown services are rejected: they must never fall through to turn_off
// (audit C09). toggle resolves against the entity's current state and
// fails if that state is unknown instead of always turning on.
func (s *Service) SendCommand(ctx context.Context, entityKey string, service string, params map[string]any) error {
	s.mu.RLock()
	runtime, ok := s.pairedDevices[entityKey]
	s.mu.RUnlock()
	if !ok || runtime == nil {
		// Lazy rehydration: covers wiring that never called
		// RestorePairedDevices (restart before first command).
		if _, err := s.RestorePairedDevices(ctx); err != nil {
			slog.Warn("brand: restore paired devices failed", "error", err)
		}
		s.mu.RLock()
		runtime, ok = s.pairedDevices[entityKey]
		s.mu.RUnlock()
	}
	if !ok || runtime == nil {
		return fmt.Errorf("brand: no paired runtime device found for entity %s", entityKey)
	}

	var turnOn bool
	switch service {
	case "turn_on":
		turnOn = true
	case "turn_off":
		turnOn = false
	case "toggle":
		current, err := s.currentOnState(ctx, entityKey)
		if err != nil {
			return err
		}
		turnOn = !current
	default:
		return fmt.Errorf("brand: unsupported service %q for entity %s", service, entityKey)
	}

	switch runtime.Brand {
	case BrandShelly:
		return s.sendShellyCommand(ctx, runtime, entityKey, turnOn)
	case BrandWLED:
		return s.sendWLEDCommand(ctx, runtime, turnOn, params)
	case BrandTasmota:
		return s.sendTasmotaCommand(ctx, runtime, turnOn)
	case BrandSonoff:
		return s.sendSonoffCommand(ctx, runtime, turnOn)
	case BrandHue:
		return s.sendHueCommand(ctx, runtime, turnOn, params)
	case BrandTuyaLocal:
		if s.bus == nil {
			return fmt.Errorf("brand: tuya_local command for %s needs the event bus", entityKey)
		}
		cmd := "turn_off"
		if turnOn {
			cmd = "turn_on"
		}
		return s.bus.Publish(ctx, events.Event{
			ID:         uuid.NewString(),
			Type:       events.CommandRequested,
			OccurredAt: time.Now(),
			Source:     "brand_service",
			Payload: events.CommandPayload{
				EntityKey: entityKey,
				Service:   cmd,
				Params:    params,
			}.Map(nil),
		})
	default:
		return fmt.Errorf("brand: unsupported brand command %s", runtime.Brand)
	}
}

func (s *Service) currentOnState(ctx context.Context, entityKey string) (bool, error) {
	if s.entityRepo == nil {
		return false, fmt.Errorf("brand: cannot toggle %s without entity state", entityKey)
	}
	ent, err := s.entityRepo.GetByKey(ctx, entityKey)
	if err != nil || ent == nil {
		return false, fmt.Errorf("brand: cannot toggle %s, current state unknown", entityKey)
	}
	state := strings.TrimSpace(ent.State)
	switch state {
	case "on", "true", `{"state":true}`, `{"state":"on"}`:
		return true, nil
	case "off", "false", `{"state":false}`, `{"state":"off"}`:
		return false, nil
	}
	var parsed struct {
		State any `json:"state"`
	}
	if err := json.Unmarshal([]byte(state), &parsed); err == nil {
		switch v := parsed.State.(type) {
		case bool:
			return v, nil
		case string:
			if v == "on" || v == "true" {
				return true, nil
			}
			if v == "off" || v == "false" {
				return false, nil
			}
		}
	}
	return false, fmt.Errorf("brand: cannot toggle %s, unrecognized state %q", entityKey, state)
}

// checkHTTPStatus turns a non-2xx device response into an error and drains
// a bounded body. A device that rejects a command is never a success.
func checkHTTPStatus(brand string, resp *http.Response) error {
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%s responded with status %d: %s", brand, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	// Hue reports errors inside a 200 array: [{"error":{...}}]
	if brand == "hue" && strings.Contains(string(body), `"error"`) {
		return fmt.Errorf("hue rejected command: %s", strings.TrimSpace(string(body)))
	}
	return nil
}

// brightnessPercent reads params brightness as a 0-100 percentage (the
// canonical contract). Values above 100 are treated as already-scaled
// 0-255 and converted back to percent.
func brightnessPercent(params map[string]any) (float64, bool) {
	raw, ok := params["brightness"]
	if !ok {
		return 0, false
	}
	var v float64
	switch n := raw.(type) {
	case float64:
		v = n
	case int:
		v = float64(n)
	case json.Number:
		v, _ = n.Float64()
	default:
		return 0, false
	}
	if v > 100 {
		v = v * 100 / 255
	}
	if v < 0 {
		v = 0
	}
	if v > 100 {
		v = 100
	}
	return v, true
}

func shellyChannel(entityKey string) int {
	// Entity keys end in _relay_N for multi-relay devices.
	idx := strings.LastIndex(entityKey, "_relay_")
	if idx < 0 {
		return 0
	}
	if n, err := strconv.Atoi(entityKey[idx+len("_relay_"):]); err == nil && n >= 0 && n < 16 {
		return n
	}
	return 0
}

func hostWithPort(ip string, defaultPort int) string {
	if _, _, err := net.SplitHostPort(ip); err == nil {
		return ip
	}
	return net.JoinHostPort(ip, strconv.Itoa(defaultPort))
}

func (s *Service) sendShellyCommand(ctx context.Context, runtime *PairedDeviceRuntime, entityKey string, turnOn bool) error {
	channel := shellyChannel(entityKey)
	// Try Gen2/Gen3 RPC Switch.Set first
	rpcURL := fmt.Sprintf("http://%s/rpc/Switch.Set", runtime.IP)
	rpcPayload, _ := json.Marshal(map[string]any{
		"id": channel,
		"on": turnOn,
	})

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rpcURL, bytes.NewReader(rpcPayload))
	if err == nil {
		req.Header.Set("Content-Type", "application/json")
		resp, err := s.httpClient.Do(req)
		if err == nil {
			if resp.StatusCode == http.StatusOK {
				_ = resp.Body.Close()
				return nil
			}
			_ = resp.Body.Close()
		}
	}

	// Fallback Gen1 HTTP relay/<channel>
	stateStr := "off"
	if turnOn {
		stateStr = "on"
	}
	gen1URL := fmt.Sprintf("http://%s/relay/%d?turn=%s", runtime.IP, channel, stateStr)
	reqGen1, err := http.NewRequestWithContext(ctx, http.MethodGet, gen1URL, nil)
	if err != nil {
		return err
	}
	respGen1, err := s.httpClient.Do(reqGen1)
	if err != nil {
		return err
	}
	return checkHTTPStatus("shelly", respGen1)
}

func (s *Service) sendWLEDCommand(ctx context.Context, runtime *PairedDeviceRuntime, turnOn bool, params map[string]any) error {
	url := fmt.Sprintf("http://%s/json/state", runtime.IP)
	body := map[string]any{"on": turnOn}
	if pct, ok := brightnessPercent(params); ok {
		body["bri"] = int(pct * 255 / 100) // WLED brightness is 0-255
	}
	payload, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return err
	}
	return checkHTTPStatus("wled", resp)
}

func (s *Service) sendTasmotaCommand(ctx context.Context, runtime *PairedDeviceRuntime, turnOn bool) error {
	cmd := "Power%20OFF"
	if turnOn {
		cmd = "Power%20ON"
	}
	url := fmt.Sprintf("http://%s/cm?cmnd=%s", runtime.IP, cmd)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return err
	}
	return checkHTTPStatus("tasmota", resp)
}

func (s *Service) sendSonoffCommand(ctx context.Context, runtime *PairedDeviceRuntime, turnOn bool) error {
	sw := "off"
	if turnOn {
		sw = "on"
	}
	url := fmt.Sprintf("http://%s/zeroconf/switch", hostWithPort(runtime.IP, 8081))
	payload, _ := json.Marshal(map[string]any{
		"data": map[string]any{"switch": sw},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return err
	}
	return checkHTTPStatus("sonoff", resp)
}

func (s *Service) sendHueCommand(ctx context.Context, runtime *PairedDeviceRuntime, turnOn bool, params map[string]any) error {
	if runtime.AuthToken == "" {
		return fmt.Errorf("hue: no bridge username/token paired; command would be rejected")
	}
	// The paired entity is the bridge-wide "all lights" group (groups/0);
	// per-light Hue entities are not created by pairing and not claimed.
	url := fmt.Sprintf("http://%s/api/%s/groups/0/action", runtime.IP, runtime.AuthToken)
	body := map[string]any{"on": turnOn}
	if pct, ok := brightnessPercent(params); ok {
		bri := int(pct * 254 / 100) // Hue bri is 1-254
		if bri < 1 {
			bri = 1
		}
		if bri > 254 {
			bri = 254
		}
		body["bri"] = bri
	}
	payload, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return err
	}
	return checkHTTPStatus("hue", resp)
}

func (s *Service) handleCommandEvent(ctx context.Context, evt events.Event) error {
	parsed, ok := events.ParseCommand(evt.Payload)
	if !ok {
		return nil
	}
	entityKey, service, params := parsed.EntityKey, parsed.Service, parsed.Params

	s.mu.RLock()
	_, isPaired := s.pairedDevices[entityKey]
	s.mu.RUnlock()

	if !isPaired {
		return nil
	}

	slog.Info("brand: executing command for device entity", "entity_key", entityKey, "service", service)
	if err := s.SendCommand(ctx, entityKey, service, params); err != nil {
		slog.Warn("brand: failed to execute hardware command", "entity_key", entityKey, "error", err)
		return err
	}

	// Update entity state in repository
	if s.entityRepo != nil {
		ent, err := s.entityRepo.GetByKey(ctx, entityKey)
		if err == nil && ent != nil {
			// Only reached after the device accepted the command.
			// toggle was resolved inside SendCommand; re-derive from the
			// pre-command state recorded on the entity.
			newState := `{"state":true}`
			if service == "turn_off" {
				newState = `{"state":false}`
			} else if service == "toggle" {
				if wasOn, err := s.currentOnState(ctx, entityKey); err == nil && wasOn {
					newState = `{"state":false}`
				}
			}
			now := time.Now().UTC()
			_ = s.entityRepo.UpdateState(ctx, ent.ID, newState, ent.Attributes, true, now)

			if s.bus != nil {
				_ = s.bus.Publish(ctx, events.Event{
					ID:         uuid.NewString(),
					Type:       events.EntityStateChanged,
					OccurredAt: now,
					Source:     "brand.service",
					Payload: events.StatePayload{
						EntityKey: ent.EntityKey,
						EntityID:  ent.ID,
						State:     map[bool]string{true: "on", false: "off"}[newState == `{"state":true}`],
					}.Map(nil),
				})
			}
		}
	}

	return nil
}
