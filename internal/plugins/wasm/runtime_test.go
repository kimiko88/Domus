package wasm_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/domus-hub/domus/internal/domain/events"
	"github.com/domus-hub/domus/internal/plugins/wasm"
	"github.com/stretchr/testify/require"
)

type fakeBus struct {
	mu     sync.Mutex
	events []events.Event
}

func (b *fakeBus) Publish(ctx context.Context, e events.Event) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.events = append(b.events, e)
	return nil
}
func (b *fakeBus) Subscribe(events.EventType, events.Handler) func() { return func() {} }
func (b *fakeBus) SubscribeAll(events.Handler) func()                { return func() {} }

func pinned(module []byte) string {
	sum := sha256.Sum256(module)
	return hex.EncodeToString(sum[:])
}

func newRuntime(t *testing.T, cfg wasm.Config, bus events.Bus) *wasm.SandboxRuntime {
	t.Helper()
	if cfg.PluginID == "" {
		cfg.PluginID = "test_plugin"
	}
	if cfg.PinnedSHA256 == "" && len(cfg.Signature) == 0 {
		cfg.PinnedSHA256 = pinned(cfg.Module)
	}
	rt, err := wasm.NewSandboxRuntime(context.Background(), cfg, bus)
	require.NoError(t, err)
	t.Cleanup(func() { _ = rt.Stop(context.Background()) })
	return rt
}

func TestEchoPluginRunsInSandbox(t *testing.T) {
	bus := &fakeBus{}
	var logs []string
	rt := newRuntime(t, wasm.Config{
		Module: echoModule(), Capabilities: []string{wasm.CapEventsRead, wasm.CapEventsWrite, wasm.CapLogWrite},
		LogSink: func(line string) { logs = append(logs, line) },
	}, bus)
	ctx := context.Background()
	require.Error(t, rt.HealthCheck(ctx)) // not started yet
	require.NoError(t, rt.Start(ctx))
	require.NoError(t, rt.HealthCheck(ctx))

	err := rt.DispatchEvent(ctx, events.Event{Type: events.EntityStateChanged, OccurredAt: time.Now()})
	require.NoError(t, err)
	require.Len(t, bus.events, 1)
	require.Equal(t, events.EventType("plugin.echo"), bus.events[0].Type)
	require.Equal(t, "wasm:test_plugin", bus.events[0].Source)
	require.Len(t, logs, 1)
	require.Contains(t, logs[0], "entity.state_changed")

	// Restart after Stop recreates the instance from verified bytes.
	require.NoError(t, rt.Stop(ctx))
	require.Error(t, rt.HealthCheck(ctx))
	require.NoError(t, rt.Start(ctx))
	require.NoError(t, rt.DispatchEvent(ctx, events.Event{Type: events.EntityStateChanged}))
	require.Len(t, bus.events, 2)
}

func TestUnverifiedModuleRejected(t *testing.T) {
	module := echoModule()
	_, err := wasm.NewSandboxRuntime(context.Background(), wasm.Config{
		PluginID: "p", Module: module, Capabilities: []string{wasm.CapEventsRead},
	}, &fakeBus{})
	require.ErrorIs(t, err, wasm.ErrUnverifiedModule)

	_, err = wasm.NewSandboxRuntime(context.Background(), wasm.Config{
		PluginID: "p", Module: module, PinnedSHA256: strings.Repeat("0", 64),
	}, &fakeBus{})
	require.ErrorIs(t, err, wasm.ErrHashMismatch)
}

func TestSignedModuleAcceptedWrongKeyRejected(t *testing.T) {
	module := growModule()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	sig := ed25519.Sign(priv, module)
	rt := newRuntime(t, wasm.Config{Module: module, Signature: sig, SigningKey: pub}, &fakeBus{})
	require.NoError(t, rt.Start(context.Background()))

	otherPub, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	_, err = wasm.NewSandboxRuntime(context.Background(), wasm.Config{
		PluginID: "p", Module: module, Signature: sig, SigningKey: otherPub,
	}, &fakeBus{})
	require.ErrorIs(t, err, wasm.ErrBadSignature)
}

func TestHostileImportsRejected(t *testing.T) {
	for _, tc := range []struct{ module, field string }{
		{"wasi_snapshot_preview1", "sock_recv"},
		{"wasi_snapshot_preview1", "path_open"},
		{"wasi_snapshot_preview1", "fd_write"},
		{"env", "evil"},
		{"domus", "exec_shell"},
	} {
		module := importModule(tc.module, tc.field)
		_, err := wasm.NewSandboxRuntime(context.Background(), wasm.Config{
			PluginID: "p", Module: module, PinnedSHA256: pinned(module),
			Capabilities: []string{wasm.CapEventsRead, wasm.CapEventsWrite, wasm.CapLogWrite, wasm.CapClockRead},
		}, &fakeBus{})
		require.ErrorIs(t, err, wasm.ErrExecutionDenied, "%s.%s", tc.module, tc.field)
	}
}

func TestHostCallWithoutCapabilityRejected(t *testing.T) {
	module := echoModule() // imports log + publish_event
	_, err := wasm.NewSandboxRuntime(context.Background(), wasm.Config{
		PluginID: "p", Module: module, PinnedSHA256: pinned(module),
		Capabilities: []string{wasm.CapEventsRead}, // neither log:write nor events:write
	}, &fakeBus{})
	require.ErrorIs(t, err, wasm.ErrExecutionDenied)

	// Unknown capability names cannot be granted at all.
	_, err = wasm.NewSandboxRuntime(context.Background(), wasm.Config{
		PluginID: "p", Module: module, PinnedSHA256: pinned(module),
		Capabilities: []string{"wasi:sockets"},
	}, &fakeBus{})
	require.ErrorIs(t, err, wasm.ErrExecutionDenied)
}

func TestInfiniteLoopTerminatedByCallTimeout(t *testing.T) {
	rt := newRuntime(t, wasm.Config{
		Module: loopModule(), Capabilities: []string{wasm.CapCommandsRead},
		Limits: wasm.Limits{CallTimeout: 150 * time.Millisecond},
	}, &fakeBus{})
	ctx := context.Background()
	require.NoError(t, rt.Start(ctx))
	start := time.Now()
	err := rt.DispatchCommand(ctx, []byte("spin"))
	elapsed := time.Since(start)
	require.ErrorIs(t, err, wasm.ErrCallTimeout)
	require.Less(t, elapsed, 2*time.Second, "hostile loop must be cut off near the limit, took %s", elapsed)
	// Instance is poisoned, not silently reusable.
	require.Error(t, rt.HealthCheck(ctx))
	require.Error(t, rt.DispatchCommand(ctx, []byte("again")))
	// Stop+Start recreates a fresh instance (which will time out again,
	// proving it really restarted rather than staying dead).
	require.NoError(t, rt.Stop(ctx))
	require.NoError(t, rt.Start(ctx))
	require.NoError(t, rt.HealthCheck(ctx))
}

func TestMemoryLimitAndOutOfBoundsTrap(t *testing.T) {
	rt := newRuntime(t, wasm.Config{
		Module: growModule(), Limits: wasm.Limits{MaxMemoryPages: 2},
	}, &fakeBus{})
	ctx := context.Background()
	require.NoError(t, rt.Start(ctx))
	// Grow within the cap works (1 -> 2 pages, returns previous=1).
	results, err := rt.Call(ctx, "grow", 1)
	require.NoError(t, err)
	require.Equal(t, uint64(1), results[0])
	// Grow past the 2-page cap: memory.grow returns -1.
	results, err = rt.Call(ctx, "grow", 100)
	require.NoError(t, err)
	require.Equal(t, uint64(0xffffffff), results[0])
	// Out-of-bounds store traps; the instance survives a trap.
	_, err = rt.Call(ctx, "store_oob")
	require.Error(t, err)
	require.NoError(t, rt.HealthCheck(ctx))
}

func TestDispatchRequiresCapabilityAndHook(t *testing.T) {
	rt := newRuntime(t, wasm.Config{
		Module: echoModule(), Capabilities: []string{wasm.CapEventsWrite, wasm.CapLogWrite},
	}, &fakeBus{})
	ctx := context.Background()
	require.NoError(t, rt.Start(ctx))
	err := rt.DispatchEvent(ctx, events.Event{Type: events.EntityStateChanged})
	require.ErrorIs(t, err, wasm.ErrExecutionDenied)
	err = rt.DispatchCommand(ctx, []byte("x"))
	require.ErrorIs(t, err, wasm.ErrExecutionDenied)
}

func TestParserRejectsOversizedSection(t *testing.T) {
	// Section claiming ~4 GiB in a tiny module must not allocate it.
	module := []byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00, 0x07, 0xff, 0xff, 0xff, 0xff, 0x0f}
	_, err := wasm.ParseWasmBinary(module)
	require.Error(t, err)
	_, err = wasm.ParseWasmBinary([]byte("invalid-header"))
	require.ErrorIs(t, err, wasm.ErrInvalidWasmMagic)
}
