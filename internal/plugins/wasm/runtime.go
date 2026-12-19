package wasm

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/domus-hub/domus/internal/domain/events"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

// Capabilities a guest may be granted. Anything else is rejected at
// install time, so a manifest cannot smuggle in e.g. "wasi:sockets".
const (
	CapEventsRead   = "events:read"   // receive domus_handle_event calls
	CapEventsWrite  = "events:write"  // import domus.publish_event
	CapCommandsRead = "commands:read" // receive domus_handle_command calls
	CapLogWrite     = "log:write"     // import domus.log
	CapClockRead    = "clock:read"    // import domus.now_ms
)

var knownCapabilities = map[string]bool{
	CapEventsRead: true, CapEventsWrite: true, CapCommandsRead: true,
	CapLogWrite: true, CapClockRead: true,
}

// hostImport is one allowlisted guest import and the capability it needs.
// This is the complete list: WASI (filesystem, sockets, environment,
// args, random, proc_exit, ...) is deliberately not provided, and any
// other import module/field fails installation before compilation.
type hostImport struct {
	capability string
	params     []api.ValueType
	results    []api.ValueType
}

var hostImports = map[string]hostImport{
	"log":           {CapLogWrite, []api.ValueType{api.ValueTypeI32, api.ValueTypeI32}, []api.ValueType{api.ValueTypeI32}},
	"publish_event": {CapEventsWrite, []api.ValueType{api.ValueTypeI32, api.ValueTypeI32, api.ValueTypeI32, api.ValueTypeI32}, []api.ValueType{api.ValueTypeI32}},
	"now_ms":        {CapClockRead, nil, []api.ValueType{api.ValueTypeI64}},
}

var (
	ErrUnverifiedModule = errors.New("wasm: module is not verified: a pinned SHA-256 or a valid Ed25519 signature is required")
	ErrHashMismatch     = errors.New("wasm: module SHA-256 does not match the pinned hash")
	ErrBadSignature     = errors.New("wasm: module Ed25519 signature verification failed")
	ErrCallTimeout      = errors.New("wasm: guest call exceeded its time limit; instance was terminated")
	ErrNoHook           = errors.New("wasm: module does not export the requested hook")
)

// Limits bound one guest instance. Zero fields take the defaults;
// values above the hard maxima are rejected, never silently widened.
type Limits struct {
	MaxMemoryPages      uint32        // default 16 (1 MiB), max 256 (16 MiB)
	CallTimeout         time.Duration // default 250ms, max 5s; bounds CPU+wall per call
	CompileTimeout      time.Duration // default 5s, max 30s
	MaxModuleBytes      int           // default 4 MiB, max MaxModuleBytes
	MaxInputBytes       int           // default 64 KiB event/command payload
	MaxPublishedPerCall int           // default 16
	MaxLogBytesPerCall  int           // default 64 KiB
}

func (l *Limits) normalize() error {
	if l.MaxMemoryPages == 0 {
		l.MaxMemoryPages = 16
	}
	if l.MaxMemoryPages > 256 {
		return errors.New("wasm: MaxMemoryPages exceeds 256 (16 MiB)")
	}
	if l.CallTimeout == 0 {
		l.CallTimeout = 250 * time.Millisecond
	}
	if l.CallTimeout < time.Millisecond || l.CallTimeout > 5*time.Second {
		return errors.New("wasm: CallTimeout must be between 1ms and 5s")
	}
	if l.CompileTimeout == 0 {
		l.CompileTimeout = 5 * time.Second
	}
	if l.CompileTimeout < 10*time.Millisecond || l.CompileTimeout > 30*time.Second {
		return errors.New("wasm: CompileTimeout must be between 10ms and 30s")
	}
	if l.MaxModuleBytes == 0 {
		l.MaxModuleBytes = 4 << 20
	}
	if l.MaxModuleBytes < 8 || l.MaxModuleBytes > MaxModuleBytes {
		return fmt.Errorf("wasm: MaxModuleBytes must be between 8 and %d", MaxModuleBytes)
	}
	if l.MaxInputBytes == 0 {
		l.MaxInputBytes = 64 << 10
	}
	if l.MaxInputBytes < 1 || l.MaxInputBytes > 1<<20 {
		return errors.New("wasm: MaxInputBytes must be between 1 and 1 MiB")
	}
	if l.MaxPublishedPerCall == 0 {
		l.MaxPublishedPerCall = 16
	}
	if l.MaxPublishedPerCall < 0 || l.MaxPublishedPerCall > 256 {
		return errors.New("wasm: MaxPublishedPerCall must be between 0 and 256")
	}
	if l.MaxLogBytesPerCall == 0 {
		l.MaxLogBytesPerCall = 64 << 10
	}
	if l.MaxLogBytesPerCall < 0 || l.MaxLogBytesPerCall > 1<<20 {
		return errors.New("wasm: MaxLogBytesPerCall must be between 0 and 1 MiB")
	}
	return nil
}

// Config is an install request for one guest module.
//
// Verification is mandatory and fail-closed: set PinnedSHA256 (hex) to
// the hash recorded by the operator/catalog, and/or Signature+SigningKey
// (Ed25519 over the raw module bytes, key from the trusted catalog).
// When both are set both must pass. There is no unverified path.
type Config struct {
	PluginID     string
	Module       []byte
	PinnedSHA256 string
	Signature    []byte
	SigningKey   ed25519.PublicKey
	Capabilities []string
	Limits       Limits
	// LogSink receives guest domus.log lines (already capped/sanitized).
	// Nil logs through slog at info level with the plugin ID.
	LogSink func(string)
	Logger  *slog.Logger
}

// VerifyModule checks the pinned hash / signature of a module without
// compiling it. It returns the module SHA-256 (hex).
func VerifyModule(module []byte, pinnedSHA256 string, signature []byte, signingKey ed25519.PublicKey) (string, error) {
	digest := sha256.Sum256(module)
	actual := hex.EncodeToString(digest[:])
	pinned := strings.ToLower(strings.TrimSpace(pinnedSHA256))
	hasSig := len(signature) > 0 || len(signingKey) > 0
	if pinned == "" && !hasSig {
		return actual, ErrUnverifiedModule
	}
	if pinned != "" {
		if len(pinned) != 64 {
			return actual, fmt.Errorf("%w: pinned hash is not 64 hex characters", ErrHashMismatch)
		}
		if _, err := hex.DecodeString(pinned); err != nil {
			return actual, fmt.Errorf("%w: pinned hash is not hex", ErrHashMismatch)
		}
		if pinned != actual {
			return actual, ErrHashMismatch
		}
	}
	if hasSig {
		if len(signingKey) != ed25519.PublicKeySize || len(signature) != ed25519.SignatureSize ||
			!ed25519.Verify(signingKey, module, signature) {
			return actual, ErrBadSignature
		}
	}
	return actual, nil
}

// ValidateImports checks a parsed header against the host-function
// allowlist and the granted capabilities. Exported for installers
// (marketplace) that stage artifacts before a runtime exists.
func ValidateImports(hdr *ModuleHeader, capabilities []string) error {
	caps, err := capabilitySet(capabilities)
	if err != nil {
		return err
	}
	for _, imp := range hdr.Imports {
		if imp.Kind != 0x00 {
			return fmt.Errorf("%w: imported %s.%s is not a function; only domus host functions may be imported",
				ErrExecutionDenied, imp.Module, imp.Field)
		}
		if imp.Module != "domus" {
			return fmt.Errorf("%w: import %s.%s is not allowlisted (no WASI/filesystem/network in the sandbox)",
				ErrExecutionDenied, imp.Module, imp.Field)
		}
		spec, ok := hostImports[imp.Field]
		if !ok {
			return fmt.Errorf("%w: host function domus.%s does not exist", ErrExecutionDenied, imp.Field)
		}
		if !caps[spec.capability] {
			return fmt.Errorf("%w: domus.%s requires capability %s", ErrExecutionDenied, imp.Field, spec.capability)
		}
	}
	return nil
}

func capabilitySet(capabilities []string) (map[string]bool, error) {
	caps := make(map[string]bool, len(capabilities))
	for _, c := range capabilities {
		c = strings.TrimSpace(c)
		if !knownCapabilities[c] {
			return nil, fmt.Errorf("%w: unknown capability %q", ErrExecutionDenied, c)
		}
		caps[c] = true
	}
	return caps, nil
}

// SandboxRuntime is one verified guest instance running under wazero.
//
// CPU bound: wazero has no instruction fuel, so each call runs under a
// context deadline with WithCloseOnContextDone — a guest that loops
// forever (or blocks in a host call) is terminated at CallTimeout and
// the instance is poisoned until Stop/Start recreates it. The guest is
// single-threaded and host calls are themselves capped, so wall time is
// a sound proxy for guest CPU here. Memory is capped in 64 KiB pages
// via WithMemoryLimitPages; memory.grow past the cap returns -1 and
// out-of-bounds accesses trap, neither can reach host memory.
type SandboxRuntime struct {
	mu       sync.Mutex
	pluginID string
	module   []byte
	sha256   string
	header   *ModuleHeader
	caps     map[string]bool
	limits   Limits
	bus      events.Bus
	logSink  func(string)
	logger   *slog.Logger

	runtime  wazero.Runtime
	compiled wazero.CompiledModule
	instance api.Module
	active   bool
	failed   error // poisoned by timeout/termination; needs Stop+Start

	// per top-level call host-call budgets (mu held while a call runs)
	published int
	logged    int
	callCtx   context.Context
}

// NewSandboxRuntime verifies, parses and compiles a module. It does not
// instantiate or run guest code; Start does that.
func NewSandboxRuntime(ctx context.Context, cfg Config, bus events.Bus) (*SandboxRuntime, error) {
	if strings.TrimSpace(cfg.PluginID) == "" || len(cfg.PluginID) > 128 {
		return nil, errors.New("wasm: plugin ID must be 1-128 characters")
	}
	limits := cfg.Limits
	if err := limits.normalize(); err != nil {
		return nil, err
	}
	if len(cfg.Module) == 0 || len(cfg.Module) > limits.MaxModuleBytes {
		return nil, fmt.Errorf("wasm: module size %d outside 1..%d bytes", len(cfg.Module), limits.MaxModuleBytes)
	}
	digest, err := VerifyModule(cfg.Module, cfg.PinnedSHA256, cfg.Signature, cfg.SigningKey)
	if err != nil {
		return nil, err
	}
	hdr, err := ParseWasmBinary(cfg.Module)
	if err != nil {
		return nil, err
	}
	if err := ValidateImports(hdr, cfg.Capabilities); err != nil {
		return nil, err
	}
	caps, _ := capabilitySet(cfg.Capabilities)
	if hdr.MemoryPages > limits.MaxMemoryPages {
		return nil, fmt.Errorf("%w: module declares %d initial memory pages, limit is %d",
			ErrExecutionDenied, hdr.MemoryPages, limits.MaxMemoryPages)
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	s := &SandboxRuntime{
		pluginID: cfg.PluginID, module: append([]byte(nil), cfg.Module...),
		sha256: digest, header: hdr, caps: caps, limits: limits, bus: bus,
		logSink: cfg.LogSink, logger: logger,
	}
	if err := s.compileLocked(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

// compileLocked (re)creates the wazero runtime and compiles the module,
// validating import/export signatures against the ABI. Caller holds mu
// or the runtime is not yet shared.
func (s *SandboxRuntime) compileLocked(ctx context.Context) error {
	rt := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().
		WithMemoryLimitPages(s.limits.MaxMemoryPages).
		WithCloseOnContextDone(true))
	compileCtx, cancel := context.WithTimeout(ctx, s.limits.CompileTimeout)
	defer cancel()
	compiled, err := rt.CompileModule(compileCtx, s.module)
	if err != nil {
		_ = rt.Close(ctx)
		return fmt.Errorf("wasm: compile plugin %s: %w", s.pluginID, err)
	}
	if err := s.validateCompiled(compiled); err != nil {
		_ = compiled.Close(ctx)
		_ = rt.Close(ctx)
		return err
	}
	s.runtime, s.compiled = rt, compiled
	return nil
}

func sameTypes(a, b []api.ValueType) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (s *SandboxRuntime) validateCompiled(compiled wazero.CompiledModule) error {
	if len(compiled.ImportedMemories()) > 0 {
		return fmt.Errorf("%w: imported memory is not allowlisted", ErrExecutionDenied)
	}
	for _, imp := range compiled.ImportedFunctions() {
		modName, field, _ := imp.Import()
		spec, ok := hostImports[field]
		if modName != "domus" || !ok {
			return fmt.Errorf("%w: import %s.%s is not allowlisted", ErrExecutionDenied, modName, field)
		}
		if !sameTypes(imp.ParamTypes(), spec.params) || !sameTypes(imp.ResultTypes(), spec.results) {
			return fmt.Errorf("%w: domus.%s has the wrong signature", ErrExecutionDenied, field)
		}
		if !s.caps[spec.capability] {
			return fmt.Errorf("%w: domus.%s requires capability %s", ErrExecutionDenied, field, spec.capability)
		}
	}
	exports := compiled.ExportedFunctions()
	hook := func(name string, params, results []api.ValueType) error {
		def, ok := exports[name]
		if !ok {
			return nil
		}
		if !sameTypes(def.ParamTypes(), params) || !sameTypes(def.ResultTypes(), results) {
			return fmt.Errorf("%w: export %s has the wrong signature", ErrExecutionDenied, name)
		}
		return nil
	}
	i32 := api.ValueTypeI32
	for _, h := range []struct {
		name    string
		params  []api.ValueType
		results []api.ValueType
	}{
		{"domus_init", nil, []api.ValueType{i32}},
		{"domus_alloc", []api.ValueType{i32}, []api.ValueType{i32}},
		{"domus_free", []api.ValueType{i32, i32}, nil},
		{"domus_handle_event", []api.ValueType{i32, i32}, []api.ValueType{i32}},
		{"domus_handle_command", []api.ValueType{i32, i32}, []api.ValueType{i32}},
	} {
		if err := hook(h.name, h.params, h.results); err != nil {
			return err
		}
	}
	needsMemory := s.header.HasEventHook || s.header.HasCmdHook || len(compiled.ImportedFunctions()) > 0
	if needsMemory {
		if _, ok := compiled.ExportedMemories()["memory"]; !ok {
			return fmt.Errorf("%w: module must export \"memory\" for the domus ABI", ErrExecutionDenied)
		}
	}
	if (s.header.HasEventHook || s.header.HasCmdHook) && exports["domus_alloc"] == nil {
		return fmt.Errorf("%w: event/command hooks require a domus_alloc export", ErrExecutionDenied)
	}
	return nil
}

func (s *SandboxRuntime) ID() string   { return s.pluginID }
func (s *SandboxRuntime) Type() string { return "wasm_plugin" }

// SHA256 returns the verified module digest (hex).
func (s *SandboxRuntime) SHA256() string { return s.sha256 }

// Header returns the parsed module metadata.
func (s *SandboxRuntime) Header() *ModuleHeader { return s.header }

// Start instantiates the guest (no _start/start section is executed)
// and calls domus_init if exported. Starting a poisoned instance first
// tears it down and recreates it from the verified bytes.
func (s *SandboxRuntime) Start(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active && s.failed == nil {
		return nil
	}
	if s.failed != nil || s.instance != nil {
		s.teardownLocked(ctx)
	}
	if s.runtime == nil {
		if err := s.compileLocked(ctx); err != nil {
			return err
		}
	}
	if err := s.instantiateHostLocked(ctx); err != nil {
		return err
	}
	inst, err := s.runtime.InstantiateModule(ctx, s.compiled,
		wazero.NewModuleConfig().WithName(s.pluginID).WithStartFunctions())
	if err != nil {
		return fmt.Errorf("wasm: instantiate plugin %s: %w", s.pluginID, err)
	}
	s.instance = inst
	s.active = true
	s.failed = nil
	if inst.ExportedFunction("domus_init") != nil {
		if _, err := s.callLocked(ctx, "domus_init"); err != nil {
			s.teardownLocked(ctx)
			return fmt.Errorf("wasm: domus_init of plugin %s: %w", s.pluginID, err)
		}
	}
	return nil
}

func (s *SandboxRuntime) instantiateHostLocked(ctx context.Context) error {
	builder := s.runtime.NewHostModuleBuilder("domus")
	// Only granted capabilities get a host function at all: a guest
	// importing anything else already failed validation, and defense in
	// depth keeps ungranted functions absent from the linker.
	if s.caps[CapLogWrite] {
		builder.NewFunctionBuilder().WithFunc(s.hostLog).Export("log")
	}
	if s.caps[CapEventsWrite] {
		builder.NewFunctionBuilder().WithFunc(s.hostPublish).Export("publish_event")
	}
	if s.caps[CapClockRead] {
		builder.NewFunctionBuilder().WithFunc(s.hostNowMS).Export("now_ms")
	}
	if _, err := builder.Instantiate(ctx); err != nil {
		// Host module already instantiated in this runtime (restart
		// without teardown of the runtime): that is fine, closures
		// still point at this SandboxRuntime.
		if strings.Contains(err.Error(), "already instantiated") {
			return nil
		}
		return fmt.Errorf("wasm: instantiate host module: %w", err)
	}
	return nil
}

func (s *SandboxRuntime) teardownLocked(ctx context.Context) {
	if s.instance != nil {
		_ = s.instance.Close(ctx)
		s.instance = nil
	}
	if s.compiled != nil {
		_ = s.compiled.Close(ctx)
		s.compiled = nil
	}
	if s.runtime != nil {
		_ = s.runtime.Close(ctx)
		s.runtime = nil
	}
	s.active = false
}

// Stop terminates the guest and releases the runtime. The verified
// module bytes are retained so Start can recreate the instance.
func (s *SandboxRuntime) Stop(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.teardownLocked(ctx)
	s.failed = nil
	return nil
}

func (s *SandboxRuntime) HealthCheck(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failed != nil {
		return s.failed
	}
	if !s.active || s.instance == nil || s.instance.IsClosed() {
		return ErrRuntimeUnavailable
	}
	return nil
}

// callLocked runs one exported function under the per-call deadline.
// Caller holds mu, which also serializes host-call budget accounting.
func (s *SandboxRuntime) callLocked(ctx context.Context, name string, args ...uint64) ([]uint64, error) {
	if s.failed != nil {
		return nil, s.failed
	}
	if !s.active || s.instance == nil {
		return nil, ErrRuntimeUnavailable
	}
	fn := s.instance.ExportedFunction(name)
	if fn == nil {
		return nil, fmt.Errorf("%w: %s", ErrNoHook, name)
	}
	callCtx, cancel := context.WithTimeout(ctx, s.limits.CallTimeout)
	defer cancel()
	s.published, s.logged = 0, 0
	s.callCtx = callCtx
	defer func() { s.callCtx = nil }()
	results, err := fn.Call(callCtx, args...)
	if err != nil {
		if errors.Is(callCtx.Err(), context.DeadlineExceeded) {
			// Deadline hit: CloseOnContextDone has terminated the
			// instance. Poison it so no later call pretends it works.
			s.failed = fmt.Errorf("%w (limit %s)", ErrCallTimeout, s.limits.CallTimeout)
			s.active = false
			return nil, s.failed
		}
		if s.instance.IsClosed() {
			s.failed = fmt.Errorf("wasm: guest instance terminated: %w", err)
			s.active = false
			return nil, s.failed
		}
		return nil, fmt.Errorf("wasm: guest call %s trapped: %w", name, err)
	}
	return results, nil
}

// Call invokes an exported guest function by name. This is a trusted
// host-side API (the caller is Domus, not the guest); capability checks
// apply to what the guest can do during the call, not to the host.
func (s *SandboxRuntime) Call(ctx context.Context, name string, args ...uint64) ([]uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.callLocked(ctx, name, args...)
}

// DispatchEvent delivers one event as JSON to domus_handle_event.
// Requires events:read. A module without the hook is a no-op (nil):
// it never claimed to handle events.
func (s *SandboxRuntime) DispatchEvent(ctx context.Context, e events.Event) error {
	if !s.caps[CapEventsRead] {
		return fmt.Errorf("%w: plugin %s cannot read events", ErrExecutionDenied, s.pluginID)
	}
	if !s.header.HasEventHook {
		return nil
	}
	payload, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("wasm: encode event for plugin %s: %w", s.pluginID, err)
	}
	return s.dispatchBytes(ctx, "domus_handle_event", payload)
}

// DispatchCommand delivers raw command bytes to domus_handle_command.
// Requires commands:read and the hook; absence is an error here because
// the caller explicitly addressed this plugin.
func (s *SandboxRuntime) DispatchCommand(ctx context.Context, command []byte) error {
	if !s.caps[CapCommandsRead] {
		return fmt.Errorf("%w: plugin %s cannot read commands", ErrExecutionDenied, s.pluginID)
	}
	if !s.header.HasCmdHook {
		return fmt.Errorf("%w: domus_handle_command", ErrNoHook)
	}
	return s.dispatchBytes(ctx, "domus_handle_command", command)
}

func (s *SandboxRuntime) dispatchBytes(ctx context.Context, hook string, payload []byte) error {
	if len(payload) > s.limits.MaxInputBytes {
		return fmt.Errorf("wasm: input of %d bytes exceeds limit %d", len(payload), s.limits.MaxInputBytes)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// One deadline covers alloc+hook+free so a hostile alloc cannot
	// stretch the total budget by chaining calls.
	ctx, cancel := context.WithTimeout(ctx, s.limits.CallTimeout)
	defer cancel()
	alloc, err := s.callLocked(ctx, "domus_alloc", uint64(len(payload)))
	if err != nil {
		return err
	}
	ptr := uint32(alloc[0])
	mem := s.instance.Memory()
	if mem == nil || !mem.Write(ptr, payload) {
		return fmt.Errorf("%w: domus_alloc returned out-of-bounds pointer %d for %d bytes",
			ErrExecutionDenied, ptr, len(payload))
	}
	results, err := s.callLocked(ctx, hook, uint64(ptr), uint64(len(payload)))
	if s.instance != nil && !s.instance.IsClosed() && s.instance.ExportedFunction("domus_free") != nil {
		_, _ = s.callLocked(ctx, "domus_free", uint64(ptr), uint64(len(payload)))
	}
	if err != nil {
		return err
	}
	if code := int32(results[0]); code != 0 {
		return fmt.Errorf("wasm: plugin %s %s returned error code %d", s.pluginID, hook, code)
	}
	return nil
}

// --- host functions (guest -> host, capability-gated) ---

func (s *SandboxRuntime) readGuest(m api.Module, ptr, length uint32, max int) ([]byte, bool) {
	if length > uint32(max) {
		return nil, false
	}
	mem := m.Memory()
	if mem == nil {
		return nil, false
	}
	data, ok := mem.Read(ptr, length)
	if !ok {
		return nil, false
	}
	return append([]byte(nil), data...), true
}

func (s *SandboxRuntime) hostLog(ctx context.Context, m api.Module, ptr, length uint32) int32 {
	if !s.caps[CapLogWrite] {
		return -1
	}
	data, ok := s.readGuest(m, ptr, length, 4096)
	if !ok || s.logged+len(data) > s.limits.MaxLogBytesPerCall {
		return -1
	}
	s.logged += len(data)
	line := sanitizeLog(string(data))
	if s.logSink != nil {
		s.logSink(line)
	} else {
		s.logger.Info("wasm plugin log", "plugin_id", s.pluginID, "message", line)
	}
	return 0
}

func sanitizeLog(line string) string {
	if !utf8.ValidString(line) {
		line = strings.ToValidUTF8(line, "?")
	}
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, line)
}

// hostPublish lets a guest emit events only under the plugin.* namespace
// with itself as source, so it cannot spoof system/entity events.
func (s *SandboxRuntime) hostPublish(ctx context.Context, m api.Module, typePtr, typeLen, payloadPtr, payloadLen uint32) int32 {
	if !s.caps[CapEventsWrite] || s.bus == nil {
		return -1
	}
	if s.published >= s.limits.MaxPublishedPerCall {
		return -1
	}
	typeBytes, ok := s.readGuest(m, typePtr, typeLen, 128)
	if !ok {
		return -1
	}
	eventType := string(typeBytes)
	if !validPluginEventType(eventType) {
		return -1
	}
	payloadBytes, ok := s.readGuest(m, payloadPtr, payloadLen, 16<<10)
	if !ok {
		return -1
	}
	var payload any
	if len(payloadBytes) > 0 {
		if !json.Valid(payloadBytes) {
			return -1
		}
		payload = json.RawMessage(payloadBytes)
	}
	pubCtx := s.callCtx
	if pubCtx == nil {
		pubCtx = ctx
	}
	err := s.bus.Publish(pubCtx, events.Event{
		Type:       events.EventType(eventType),
		Payload:    payload,
		OccurredAt: time.Now().UTC(),
		Source:     "wasm:" + s.pluginID,
	})
	if err != nil {
		return -1
	}
	s.published++
	return 0
}

func validPluginEventType(t string) bool {
	if !strings.HasPrefix(t, "plugin.") || len(t) <= len("plugin.") || len(t) > 128 {
		return false
	}
	for _, r := range t {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

func (s *SandboxRuntime) hostNowMS(ctx context.Context, m api.Module) int64 {
	if !s.caps[CapClockRead] {
		return -1
	}
	return time.Now().UnixMilli()
}
