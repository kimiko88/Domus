package knx

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"time"
)

// InboundHandler is called when a cEMI telegram is received from the KNX bus.
type InboundHandler func(frame *CEMIFrame)

// Client is the interface for interacting with a KNXnet/IP router or interface.
type Client interface {
	Connect(ctx context.Context) error
	Close() error
	IsConnected() bool
	SendTelegram(dstGroupAddr uint16, apci uint16, data []byte) error
	SetInboundHandler(handler InboundHandler)
}

// KNXnet/IP tunnelling (audit C14): a real tunnel is negotiated, not assumed.
// Connect sends CONNECT_REQUEST and uses the channel ID the gateway assigns;
// a CONNECTIONSTATE heartbeat keeps the tunnel alive (gateways drop silent
// tunnels after ~120s); every TUNNELLING_REQ waits for its TUNNELLING_ACK
// with one retransmission of the same sequence number; Close sends
// DISCONNECT_REQUEST. If the gateway refuses or never answers, Connect
// fails closed instead of reporting a fictional connection.

// UDPClient implements KNXnet/IP tunneling over UDP.
type UDPClient struct {
	addr   string
	logger *slog.Logger

	// Tunables (tests shorten them).
	HandshakeTimeout  time.Duration
	AckTimeout        time.Duration
	HeartbeatInterval time.Duration

	mu          sync.Mutex
	conn        *net.UDPConn
	channelID   byte
	connected   bool
	inboundFn   InboundHandler
	stopChan    chan struct{}
	seqCounter  byte // next outbound sequence, starts at 0 per spec
	expectSeq   byte // next expected inbound sequence
	seenInbound bool
	pendingAck  map[byte]chan byte

	sendMu sync.Mutex // serializes telegrams so sequence/ACK pairing is exact
	wg     sync.WaitGroup
}

// NewUDPClient creates a new KNXnet/IP UDP client.
func NewUDPClient(addr string, logger *slog.Logger) *UDPClient {
	if logger == nil {
		logger = slog.Default()
	}
	return &UDPClient{
		addr:              addr,
		logger:            logger.With("component", "knx_client"),
		HandshakeTimeout:  3 * time.Second,
		AckTimeout:        time.Second,
		HeartbeatInterval: 60 * time.Second,
		pendingAck:        make(map[byte]chan byte),
	}
}

// SetInboundHandler registers the callback for incoming KNX telegrams.
func (c *UDPClient) SetInboundHandler(handler InboundHandler) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.inboundFn = handler
}

func hpai(addr *net.UDPAddr) []byte {
	b := make([]byte, 8)
	b[0] = 0x08 // structure length
	b[1] = 0x01 // UDP/IPv4
	if ip4 := addr.IP.To4(); ip4 != nil {
		copy(b[2:6], ip4)
	}
	binary.BigEndian.PutUint16(b[6:8], uint16(addr.Port))
	return b
}

func buildPacket(service uint16, body []byte) []byte {
	hdr := KNXHeader{ServiceType: service, TotalLength: uint16(6 + len(body))}
	return append(hdr.Encode(), body...)
}

// Connect resolves the address, opens the UDP socket and negotiates a real
// tunnelling channel with the gateway.
func (c *UDPClient) Connect(ctx context.Context) error {
	c.mu.Lock()
	if c.connected && c.conn != nil {
		c.mu.Unlock()
		return nil
	}
	c.mu.Unlock()

	raddr, err := net.ResolveUDPAddr("udp", c.addr)
	if err != nil {
		return fmt.Errorf("knx: resolve udp addr %s failed: %w", c.addr, err)
	}
	conn, err := net.DialUDP("udp", nil, raddr)
	if err != nil {
		return fmt.Errorf("knx: dial udp failed: %w", err)
	}
	local, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok {
		_ = conn.Close()
		return errors.New("knx: cannot determine local UDP address for HPAI")
	}

	// CONNECT_REQUEST: control HPAI + data HPAI + CRI (tunnel, link layer).
	cri := []byte{0x04, 0x04, 0x02, 0x00}
	body := append(append(hpai(local), hpai(local)...), cri...)
	if _, err := conn.Write(buildPacket(ServiceConnectReq, body)); err != nil {
		_ = conn.Close()
		return fmt.Errorf("knx: send CONNECT_REQUEST: %w", err)
	}

	deadline := time.Now().Add(c.HandshakeTimeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetReadDeadline(deadline)
	buf := make([]byte, 1024)
	var channelID byte
	for {
		n, err := conn.Read(buf)
		if err != nil {
			_ = conn.Close()
			return fmt.Errorf("knx: no CONNECT_RESPONSE from gateway %s (tunnel not established): %w", c.addr, err)
		}
		hdr, err := DecodeKNXHeader(buf[:n])
		if err != nil || hdr.ServiceType != ServiceConnectResp {
			continue
		}
		if n < 8 {
			_ = conn.Close()
			return errors.New("knx: truncated CONNECT_RESPONSE")
		}
		channelID = buf[6]
		if status := buf[7]; status != 0x00 {
			_ = conn.Close()
			return fmt.Errorf("knx: gateway refused tunnel, CONNECT_RESPONSE status 0x%02X", status)
		}
		break
	}
	_ = conn.SetReadDeadline(time.Time{})

	c.mu.Lock()
	c.conn = conn
	c.channelID = channelID
	c.connected = true
	c.seqCounter = 0
	c.expectSeq = 0
	c.seenInbound = false
	c.pendingAck = make(map[byte]chan byte)
	c.stopChan = make(chan struct{})
	stop := c.stopChan
	c.mu.Unlock()

	c.wg.Add(2)
	go c.listenLoop(conn, stop)
	go c.heartbeatLoop(conn, stop)
	c.logger.Info("knx tunnel established", "addr", c.addr, "channel_id", channelID)
	return nil
}

// Close sends DISCONNECT_REQUEST and tears the tunnel down. Idempotent.
func (c *UDPClient) Close() error {
	c.mu.Lock()
	if !c.connected {
		c.mu.Unlock()
		return nil
	}
	c.connected = false
	conn := c.conn
	channelID := c.channelID
	stop := c.stopChan
	c.conn = nil
	c.mu.Unlock()

	if conn != nil {
		if local, ok := conn.LocalAddr().(*net.UDPAddr); ok {
			body := append([]byte{channelID, 0x00}, hpai(local)...)
			_, _ = conn.Write(buildPacket(ServiceDisconnectReq, body))
		}
	}
	if stop != nil {
		close(stop)
	}
	var err error
	if conn != nil {
		err = conn.Close()
	}
	c.wg.Wait()
	return err
}

// IsConnected returns connection status.
func (c *UDPClient) IsConnected() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.connected && c.conn != nil
}

// ChannelID returns the gateway-assigned channel (0 when not connected).
func (c *UDPClient) ChannelID() byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.channelID
}

// SendTelegram sends a cEMI frame via TUNNELLING_REQ and waits for the
// gateway's TUNNELLING_ACK, retransmitting once with the same sequence
// number on timeout (per KNXnet/IP tunnelling rules).
func (c *UDPClient) SendTelegram(dstGroupAddr uint16, apci uint16, data []byte) error {
	c.sendMu.Lock()
	defer c.sendMu.Unlock()

	c.mu.Lock()
	conn, connected, channelID, seq := c.conn, c.connected, c.channelID, c.seqCounter
	if !connected || conn == nil {
		c.mu.Unlock()
		return errors.New("knx: client not connected (no tunnel)")
	}
	ackCh := make(chan byte, 1)
	c.pendingAck[seq] = ackCh
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pendingAck, seq)
		c.mu.Unlock()
	}()

	req := BuildTunnellingRequest(channelID, seq, BuildCEMIFrame(0x0000, dstGroupAddr, apci, data))
	for attempt := 0; attempt < 2; attempt++ {
		if _, err := conn.Write(req); err != nil {
			return fmt.Errorf("knx: write tunnelling req: %w", err)
		}
		timer := time.NewTimer(c.AckTimeout)
		select {
		case status := <-ackCh:
			timer.Stop()
			if status != 0x00 {
				return fmt.Errorf("knx: TUNNELLING_ACK status 0x%02X for seq %d", status, seq)
			}
			c.mu.Lock()
			c.seqCounter = seq + 1
			c.mu.Unlock()
			return nil
		case <-timer.C:
			// retransmit identical packet (same sequence) once
		}
	}
	return fmt.Errorf("knx: no TUNNELLING_ACK from gateway for seq %d after retransmission", seq)
}

func (c *UDPClient) heartbeatLoop(conn *net.UDPConn, stop chan struct{}) {
	defer c.wg.Done()
	interval := c.HeartbeatInterval
	if interval <= 0 {
		interval = 60 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			c.mu.Lock()
			channelID, connected := c.channelID, c.connected
			c.mu.Unlock()
			if !connected {
				return
			}
			local, ok := conn.LocalAddr().(*net.UDPAddr)
			if !ok {
				return
			}
			body := append([]byte{channelID, 0x00}, hpai(local)...)
			if _, err := conn.Write(buildPacket(ServiceConnectionStateReq, body)); err != nil {
				c.logger.Warn("knx: heartbeat send failed", "error", err)
				c.markDisconnected(conn)
				return
			}
		}
	}
}

// markDisconnected records tunnel loss so HealthCheck/SendTelegram fail
// closed instead of writing into a dead tunnel.
func (c *UDPClient) markDisconnected(conn *net.UDPConn) {
	c.mu.Lock()
	if c.conn == conn {
		c.connected = false
	}
	c.mu.Unlock()
}

func (c *UDPClient) listenLoop(conn *net.UDPConn, stop chan struct{}) {
	defer c.wg.Done()
	buf := make([]byte, 1024)
	for {
		select {
		case <-stop:
			return
		default:
		}
		_ = conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		n, err := conn.Read(buf)
		if err != nil {
			if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
				continue
			}
			select {
			case <-stop:
			default:
				c.markDisconnected(conn)
			}
			return
		}
		if n < 6 {
			continue
		}
		hdr, err := DecodeKNXHeader(buf[:6])
		if err != nil {
			continue
		}
		switch hdr.ServiceType {
		case ServiceTunnellingAck:
			if n < 10 {
				continue
			}
			seq, status := buf[8], buf[9]
			c.mu.Lock()
			ch := c.pendingAck[seq]
			c.mu.Unlock()
			if ch != nil {
				select {
				case ch <- status:
				default:
				}
			}
		case ServiceConnectionStateResp:
			if n >= 8 && buf[7] != 0x00 {
				c.logger.Warn("knx: gateway reports tunnel connection state error", "status", buf[7])
				c.markDisconnected(conn)
			}
		case ServiceDisconnectResp:
			c.markDisconnected(conn)
		case ServiceTunnellingReq:
			if n < 10 {
				continue
			}
			// Connection header: [len, channel, seq, reserved] at buf[6:10]
			channelID, seqCounter := buf[7], buf[8]
			c.mu.Lock()
			ours := c.channelID
			duplicate := c.seenInbound && seqCounter != c.expectSeq
			if !duplicate {
				c.seenInbound = true
				c.expectSeq = seqCounter + 1
			}
			fn := c.inboundFn
			c.mu.Unlock()
			if channelID != ours {
				continue
			}
			// ACK immediately, including duplicates (gateway retransmits
			// until ACKed), but deliver each sequence only once.
			_, _ = conn.Write(BuildTunnellingAck(channelID, seqCounter, 0x00))
			if duplicate {
				continue
			}
			frame, err := ParseCEMIFrame(buf[10:n])
			if err != nil {
				c.logger.Debug("failed to parse inbound cemi frame", "err", err)
				continue
			}
			if fn != nil {
				fn(frame)
			}
		}
	}
}
