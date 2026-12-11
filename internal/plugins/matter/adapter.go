package matter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/domus-hub/domus/internal/domain/events"
	"github.com/domus-hub/domus/internal/plugins"
	"github.com/google/uuid"
)

var _ plugins.Adapter = (*Adapter)(nil)

const matterCommandTimeout = 2 * time.Minute

type Adapter struct {
	id       string
	bus      events.Bus
	mu       sync.RWMutex
	nodes    map[uint64]*MatterNode
	active   bool
	binary   string
	threadDataset string
	lookPath func(string) (string, error)
	runCommand func(context.Context, string, ...string) error
	nextNodeID atomic.Uint64
}

func NewAdapter(id string, bus events.Bus) *Adapter {
	if id == "" { id = "matter" }
	binary := strings.TrimSpace(os.Getenv("DOMUS_MATTER_CHIP_TOOL"))
	if binary == "" { binary = "chip-tool" }
	a := &Adapter{
		id: id,
		bus: bus,
		nodes: make(map[uint64]*MatterNode),
		binary: binary,
		threadDataset: strings.TrimSpace(os.Getenv("DOMUS_MATTER_THREAD_DATASET")),
		lookPath: exec.LookPath,
		runCommand: func(ctx context.Context, path string, args ...string) error {
			cmd := exec.CommandContext(ctx, path, args...)
			output, err := cmd.CombinedOutput()
			if err != nil {
				// Do not return command output: some chip-tool versions include
				// onboarding material or operational data in diagnostic output.
				return fmt.Errorf("chip-tool command failed (%s): %w", strings.Join(args[:1], " "), err)
			}
			_ = output
			return nil
		},
	}
	a.nextNodeID.Store(uint64(time.Now().UnixNano()))
	return a
}

// WithCommandRunner replaces process execution for deterministic adapter tests.
func (a *Adapter) WithCommandRunner(
	lookPath func(string) (string, error),
	run func(context.Context, string, ...string) error,
) *Adapter {
	if lookPath != nil { a.lookPath = lookPath }
	if run != nil { a.runCommand = run }
	return a
}

func (a *Adapter) ID() string { return a.id }
func (a *Adapter) Type() string { return "matter" }

func (a *Adapter) executable() (string, error) {
	if a.lookPath == nil || a.runCommand == nil {
		return "", ErrMatterStackUnavailable
	}
	path, err := a.lookPath(a.binary)
	if err != nil {
		return "", fmt.Errorf("%w: %q was not found in PATH", ErrMatterStackUnavailable, a.binary)
	}
	return path, nil
}

func (a *Adapter) HealthCheck(ctx context.Context) error {
	if err := ctx.Err(); err != nil { return err }
	_, err := a.executable()
	return err
}

func (a *Adapter) Start(ctx context.Context) error {
	if err := a.HealthCheck(ctx); err != nil { return err }
	a.mu.Lock()
	a.active = true
	a.mu.Unlock()
	return nil
}

func (a *Adapter) Stop(ctx context.Context) error {
	a.mu.Lock()
	a.active = false
	a.mu.Unlock()
	return nil
}

// CommissionDevice delegates the real commissioning flow to connectedhomeip
// chip-tool. Manual and QR payloads are passed as one argument; no shell is used.
func (a *Adapter) CommissionDevice(ctx context.Context, code string, customName string) (*MatterNode, error) {
	if err := ctx.Err(); err != nil { return nil, err }
	code = strings.TrimSpace(code)
	if code == "" { return nil, errors.New("matter: pairing code is required") }
	if strings.HasPrefix(code, "MT:") {
		if len(code) < 12 { return nil, errors.New("matter: QR payload is incomplete") }
	} else {
		clean := strings.NewReplacer("-", "", " ", "").Replace(code)
		if len(clean) != 11 && len(clean) != 21 {
			return nil, errors.New("matter: manual pairing code must contain 11 or 21 digits")
		}
		for _, ch := range clean {
			if ch < '0' || ch > '9' { return nil, errors.New("matter: manual pairing code must contain only digits") }
		}
		code = clean
	}

	binaryPath, err := a.executable()
	if err != nil { return nil, err }

	nodeID := a.nextNodeID.Add(1)
	nodeIDArg := strconv.FormatUint(nodeID, 10)
	args := []string{"pairing", "code", nodeIDArg, code}
	if a.threadDataset != "" && !strings.HasPrefix(code, "MT:") {
		args = []string{"pairing", "code-thread", nodeIDArg, "hex:" + strings.TrimPrefix(a.threadDataset, "hex:"), code}
	}

	runCtx, cancel := context.WithTimeout(ctx, matterCommandTimeout)
	defer cancel()
	if err := a.runCommand(runCtx, binaryPath, args...); err != nil {
		return nil, fmt.Errorf("matter: chip-tool commissioning failed: %w", err)
	}

	name := strings.TrimSpace(customName)
	if name == "" { name = fmt.Sprintf("Matter device %d", nodeID) }
	node := NewMatterNode(nodeID, name, "", 0, 0)
	node.Online = true
	a.mu.Lock()
	a.nodes[nodeID] = node
	a.mu.Unlock()
	a.publishNodeState(ctx, node)
	return node, nil
}

func (a *Adapter) ListNodes() []*MatterNode {
	a.mu.RLock()
	defer a.mu.RUnlock()
	list := make([]*MatterNode, 0, len(a.nodes))
	for _, n := range a.nodes { list = append(list, n) }
	return list
}

func (a *Adapter) GetNode(nodeID uint64) (*MatterNode, bool) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	n, ok := a.nodes[nodeID]
	return n, ok
}

func (a *Adapter) handleCommand(ctx context.Context, e events.Event) error {
	payload, ok := e.Payload.(map[string]any)
	if !ok { return nil }
	entityKey, _ := payload["entity_key"].(string)
	if !strings.HasPrefix(entityKey, "light.matter_") && !strings.HasPrefix(entityKey, "switch.matter_") {
		return nil
	}
	parts := strings.Split(entityKey, "_")
	if len(parts) < 2 { return nil }
	nodeID, err := strconv.ParseUint(parts[len(parts)-1], 10, 64)
	if err != nil { return fmt.Errorf("matter: invalid node identifier in entity %q", entityKey) }

	a.mu.RLock()
	node, exists := a.nodes[nodeID]
	a.mu.RUnlock()
	if !exists { return errors.New("matter: node not found for entity") }

	cmd, _ := payload["command"].(string)
	if cmd == "" { cmd, _ = payload["service"].(string) }
	var args []string
	switch cmd {
	case "turn_on":
		args = []string{"onoff", "on", strconv.FormatUint(nodeID, 10), "1"}
	case "turn_off":
		args = []string{"onoff", "off", strconv.FormatUint(nodeID, 10), "1"}
	case "toggle":
		args = []string{"onoff", "toggle", strconv.FormatUint(nodeID, 10), "1"}
	default:
		return fmt.Errorf("matter: command %q is not supported by this adapter", cmd)
	}
	binaryPath, err := a.executable()
	if err != nil { return err }
	runCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := a.runCommand(runCtx, binaryPath, args...); err != nil {
		return fmt.Errorf("matter: chip-tool command failed: %w", err)
	}
	switch cmd {
	case "turn_on": node.SetOnOff(true)
	case "turn_off": node.SetOnOff(false)
	case "toggle": node.SetOnOff(!node.Snapshot().OnOff)
	}
	a.publishNodeState(ctx, node)
	return nil
}

func (a *Adapter) publishNodeState(ctx context.Context, node *MatterNode) {
	if a.bus == nil { return }
	snapshot := node.Snapshot()
	stateStr := "off"
	if snapshot.OnOff { stateStr = "on" }
	attrs, _ := json.Marshal(map[string]any{
		"brightness": snapshot.Level,
		"temperature": snapshot.Temperature,
		"humidity": snapshot.Humidity,
		"ip_address": snapshot.IPAddress,
		"online": snapshot.Online,
	})
	_ = a.bus.Publish(ctx, events.Event{
		ID: uuid.NewString(),
		Type: events.EntityStateChanged,
		OccurredAt: time.Now().UTC(),
		Source: "matter",
		Payload: map[string]any{
			"entity_key": fmt.Sprintf("light.matter_%d", snapshot.NodeID),
			"state": stateStr,
			"attributes": string(attrs),
			"available": snapshot.Online,
		},
	})
}
