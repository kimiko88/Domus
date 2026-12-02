package tuya_local

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ErrStateNotReported means the device acknowledged a command, but did not publish
// a matching DPS update before the confirmation deadline. The command may have
// been applied; callers must report it as accepted-but-unconfirmed, not rejected.
var ErrStateNotReported = errors.New("tuya: device acknowledged the command but did not report the requested DPS state")

// DeviceClient handles a persistent TCP connection to a single Tuya device on port 6668.
type commandWaiter struct {
	sequence uint32
	command uint32
	expected map[string]any
	ack chan error
	reported chan map[string]any
	confirmed chan map[string]any
	observed  map[string]any
}

type DeviceClient struct {
	DeviceID string
	IP       string
	LocalKey []byte
	Version  string
	Category DeviceCategory

	conn     net.Conn
	mu        sync.Mutex
	commandMu sync.Mutex
	pendingMu sync.Mutex
	pending   *commandWaiter
	seq       atomic.Uint32
	closed   atomic.Bool
	stopCh   chan struct{}
	stopOnce sync.Once
	onStatus func(dps map[string]any)

	stateMu   sync.RWMutex
	latestDPS map[string]any
}

// NewDeviceClient creates a new client for a Tuya device.
func NewDeviceClient(deviceID, ip string, localKey []byte, version string, cat DeviceCategory, onStatus func(map[string]any)) *DeviceClient {
	if version == "" {
		version = "3.3"
	}
	return &DeviceClient{
		DeviceID: deviceID,
		IP:       ip,
		LocalKey: localKey,
		Version:  version,
		Category: cat,
		stopCh:   make(chan struct{}),
		onStatus: onStatus,
	}
}

// Connect establishes the TCP connection and starts heartbeat + read loops.
func (c *DeviceClient) Connect(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.IP == "" {
		return errors.New("tuya: cannot connect without device IP")
	}

	if c.conn != nil {
		oldConn := c.conn
		c.conn = nil
		c.closed.Store(true)
		c.stopOnce.Do(func() { close(c.stopCh) })
		_ = oldConn.Close()
	}

	addr := net.JoinHostPort(c.IP, "6668")
	dialer := net.Dialer{Timeout: 5 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("tuya: failed to connect to %s: %w", addr, err)
	}

	c.conn = conn
	c.closed.Store(false)
	sessionStop := make(chan struct{})
	c.stopCh = sessionStop
	c.stopOnce = sync.Once{}

	go c.readLoop(conn)
	go c.heartbeatLoop(conn, sessionStop)
	go func() {
		statusCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = c.requestStatus(statusCtx)
	}()

	return nil
}

// Close disconnects the client.
func (c *DeviceClient) Close() error {
	c.mu.Lock()
	conn := c.conn
	c.conn = nil
	c.closed.Store(true)
	c.stopOnce.Do(func() { close(c.stopCh) })
	c.mu.Unlock()
	if conn != nil {
		return conn.Close()
	}
	return nil
}

// IsConnected reports whether the current TCP session is still owned by this client.
func (c *DeviceClient) IsConnected() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conn != nil && !c.closed.Load()
}

func (c *DeviceClient) markDisconnected(conn net.Conn) {
	c.mu.Lock()
	if c.conn == conn {
		c.conn = nil
		c.closed.Store(true)
		c.stopOnce.Do(func() { close(c.stopCh) })
	}
	c.mu.Unlock()
}

// SendCommand waits for the Tuya ACK and the reported DPS state. A successful
// TCP write alone is not proof that the device executed the requested action.
func (c *DeviceClient) SendCommand(ctx context.Context, dps map[string]any) (map[string]any, error) {
	if len(dps) == 0 {
		return nil, errors.New("tuya: refusing to send an empty DPS command")
	}
	c.commandMu.Lock()
	defer c.commandMu.Unlock()
	payload, err := BuildControlPayload(c.DeviceID, dps)
	if err != nil {
		return nil, err
	}
	seq := c.seq.Add(1)
	frame, err := EncodePacket(seq, CmdControl, payload, c.LocalKey, c.Version)
	if err != nil {
		return nil, err
	}
	waiter := &commandWaiter{
		sequence: seq, command: CmdControl, expected: cloneDPS(dps),
		ack: make(chan error, 1), reported: make(chan map[string]any, 1),
		confirmed: make(chan map[string]any, 1), observed: make(map[string]any),
	}
	c.pendingMu.Lock()
	c.pending = waiter
	c.pendingMu.Unlock()
	defer func() {
		c.pendingMu.Lock()
		if c.pending == waiter {
			c.pending = nil
		}
		c.pendingMu.Unlock()
	}()
	c.mu.Lock()
	if c.conn == nil || c.closed.Load() {
		c.mu.Unlock()
		if err := c.Connect(ctx); err != nil {
			return nil, fmt.Errorf("tuya: failed to reconnect before command: %w", err)
		}
		c.mu.Lock()
	}
	if c.conn == nil {
		c.mu.Unlock()
		return nil, errors.New("tuya: connection is nil")
	}
	_ = c.conn.SetWriteDeadline(time.Now().Add(5*time.Second))
	_, err = c.conn.Write(frame)
	if err != nil {
		failedConn := c.conn
		_ = failedConn.Close()
		c.conn = nil
		c.closed.Store(true)
		c.stopOnce.Do(func() { close(c.stopCh) })
		c.mu.Unlock()
		return nil, fmt.Errorf("tuya: command write failed: %w", err)
	}
	c.mu.Unlock()
	timer := time.NewTimer(7*time.Second)
	defer timer.Stop()
	ackReceived := false
	var reported map[string]any
	var confirmed map[string]any
	for !ackReceived || confirmed == nil {
		select {
		case ackErr := <-waiter.ack:
			if ackErr != nil {
				return reported, ackErr
			}
			ackReceived = true
			_ = c.requestStatus(ctx)
		case status := <-waiter.reported:
			reported = status
		case status := <-waiter.confirmed:
			reported = status
			confirmed = status
		case <-ctx.Done():
			return reported, fmt.Errorf("tuya: command outcome unconfirmed: %w", ctx.Err())
		case <-timer.C:
			if !ackReceived {
				return reported, errors.New("tuya: device acknowledgement timeout; command delivery is unconfirmed")
			}
			if reported != nil {
				return reported, fmt.Errorf("tuya: device reported DPS state %v, which does not match requested values %v", reported, dps)
			}
			return map[string]any{
				"acknowledged":  true,
				"confirmed":     false,
				"requested_dps": cloneDPS(dps),
			}, ErrStateNotReported
		}
	}
	return confirmed, nil
}

func cloneDPS(dps map[string]any) map[string]any {
	copy := make(map[string]any, len(dps))
	for key, value := range dps {
		copy[key] = value
	}
	return copy
}

// LatestDPS returns the most recently observed merged DPS snapshot.
func (c *DeviceClient) LatestDPS() map[string]any {
	c.stateMu.RLock()
	defer c.stateMu.RUnlock()
	return cloneDPS(c.latestDPS)
}

// requestStatus asks the device for an updated DPS snapshot.
func (c *DeviceClient) requestStatus(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	command := CmdDpQuery
	if c.Version == "3.4" || c.Version == "3.5" {
		command = CmdDpQueryNew
	}
	sequence := c.seq.Add(1)
	frame, err := EncodePacket(sequence, command, nil, c.LocalKey, c.Version)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil || c.closed.Load() {
		return errors.New("tuya: cannot query status on a closed connection")
	}
	_ = c.conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
	if _, err := c.conn.Write(frame); err != nil {
		return fmt.Errorf("tuya: status query failed: %w", err)
	}
	return nil
}

func publishLatestDPS(ch chan map[string]any, state map[string]any) {
	select {
	case <-ch:
	default:
	}
	select {
	case ch <- cloneDPS(state):
	default:
	}
}

func dpsContainsKeys(expected, actual map[string]any) bool {
	for key := range expected {
		if _, ok := actual[key]; !ok {
			return false
		}
	}
	return true
}

func dpsMatch(expected, actual map[string]any) bool {
	for key, want := range expected {
		got, ok := actual[key]
		if !ok || !sameDPSValue(want, got) {
			return false
		}
	}
	return true
}

func sameDPSValue(a, b any) bool {
	if af, ok := numericDPSValue(a); ok {
		if bf, ok := numericDPSValue(b); ok {
			return math.Abs(af-bf) < 0.000001
		}
	}
	return fmt.Sprint(a) == fmt.Sprint(b)
}

func numericDPSValue(value any) (float64, bool) {
	switch number := value.(type) {
	case int:
		return float64(number), true
	case int64:
		return float64(number), true
	case float64:
		return number, true
	case float32:
		return float64(number), true
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(number), 64)
		return parsed, err == nil
	default:
		return 0, false
	}
}

func (c *DeviceClient) heartbeatLoop(conn net.Conn, stopCh <-chan struct{}) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-stopCh:
			return
		case <-ticker.C:
			if c.closed.Load() {
				return
			}
			seq := c.seq.Add(1)
			frame, err := EncodePacket(seq, CmdHeartbeat, nil, c.LocalKey, c.Version)
			if err != nil {
				continue
			}

			c.mu.Lock()
			if c.conn != conn || c.closed.Load() {
				c.mu.Unlock()
				return
			}
			_ = conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
			_, writeErr := conn.Write(frame)
			c.mu.Unlock()
			if writeErr != nil {
				c.markDisconnected(conn)
				return
			}
		}
	}
}

func (c *DeviceClient) readLoop(conn net.Conn) {
	defer c.markDisconnected(conn)
	readBuf := make([]byte, 4096)
	pending := make([]byte, 0, 8192)

	for {
		if c.closed.Load() {
			return
		}
		c.mu.Lock()
		current := c.conn == conn && !c.closed.Load()
		c.mu.Unlock()
		if !current {
			return
		}

		_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
		n, err := conn.Read(readBuf)
		if err != nil {
			if errors.Is(err, io.EOF) || c.closed.Load() {
				return
			}
			if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
				continue
			}
			return
		}
		pending = append(pending, readBuf[:n]...)

		// TCP is a byte stream: one Read may contain a partial frame or several
		// coalesced frames. Extract complete 55AA packets before decoding.
		for {
			prefixAt := bytes.Index(pending, PrefixHeader)
			if prefixAt < 0 {
				if len(pending) > len(PrefixHeader)-1 {
					pending = append(pending[:0], pending[len(pending)-(len(PrefixHeader)-1):]...)
				}
				break
			}
			if prefixAt > 0 {
				pending = pending[prefixAt:]
			}
			if len(pending) < 16 {
				break
			}
			payloadLen := binary.BigEndian.Uint32(pending[12:16])
			if payloadLen < 8 || payloadLen > 1<<20 {
				pending = pending[1:]
				continue
			}
			frameLen := 16 + int(payloadLen)
			if len(pending) < frameLen {
				break
			}
			frame := append([]byte(nil), pending[:frameLen]...)
			pending = pending[frameLen:]
			packet, decodeErr := DecodeResponsePacket(frame, c.LocalKey)
			if decodeErr != nil {
				continue
			}
			c.handleResponsePacket(packet)
		}
	}
}

func (c *DeviceClient) handleResponsePacket(packet *Packet) {
	var dps map[string]any
	if len(packet.Payload) > 0 {
		var resp struct {
			DPS map[string]any `json:"dps"`
			Data struct {
				DPS map[string]any `json:"dps"`
			} `json:"data"`
		}
		if err := json.Unmarshal(packet.Payload, &resp); err == nil {
			dps = resp.DPS
			if len(dps) == 0 {
				dps = resp.Data.DPS
			}
		}
	}
	if len(dps) > 0 {
		c.stateMu.Lock()
		if c.latestDPS == nil {
			c.latestDPS = make(map[string]any)
		}
		for key, value := range dps {
			c.latestDPS[key] = value
		}
		c.stateMu.Unlock()
		if c.onStatus != nil {
			c.onStatus(dps)
		}
	}

	c.pendingMu.Lock()
	waiter := c.pending
	if waiter != nil {
		if packet.Sequence == waiter.sequence && packet.Command == waiter.command {
			if packet.ReturnCode != 0 {
				select {
				case waiter.ack <- fmt.Errorf("tuya: device rejected command with return code %d", packet.ReturnCode):
				default:
				}
			} else {
				select {
				case waiter.ack <- nil:
				default:
				}
			}
		}
		if len(dps) > 0 {
			// Tuya firmware can split a logical status report into several frames.
			for key, value := range dps {
				waiter.observed[key] = value
			}
			publishLatestDPS(waiter.reported, waiter.observed)
			if dpsContainsKeys(waiter.expected, waiter.observed) &&
				dpsMatch(waiter.expected, waiter.observed) {
				publishLatestDPS(waiter.confirmed, waiter.observed)
			}
		}
	}
	c.pendingMu.Unlock()
}
