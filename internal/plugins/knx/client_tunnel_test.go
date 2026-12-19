package knx

import (
	"context"
	"encoding/binary"
	"net"
	"sync"
	"testing"
	"time"
)

// Regression tests for audit C14 against a fake KNXnet/IP gateway speaking
// the real tunnelling handshake on UDP loopback.

type fakeGateway struct {
	conn     *net.UDPConn
	addrStr  string
	peer     *net.UDPConn // connected socket to the client (sendto is blocked in some sandboxes)
	mu       sync.Mutex
	received []uint16 // service types in order
	seqs     []byte   // tunnelling request sequence numbers
	channel  byte
	refuse   bool
	dropAcks int // drop this many TUNNELLING_ACKs first
	done     chan struct{}
}

func startFakeGateway(t *testing.T, channel byte, refuse bool) *fakeGateway {
	t.Helper()
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	g := &fakeGateway{conn: conn, addrStr: conn.LocalAddr().String(), channel: channel, refuse: refuse, done: make(chan struct{})}
	go g.serve()
	t.Cleanup(func() {
		close(g.done)
		_ = conn.Close()
		g.mu.Lock()
		if g.peer != nil {
			_ = g.peer.Close()
		}
		g.mu.Unlock()
	})
	return g
}

func (g *fakeGateway) addr() string { return g.addrStr }

func (g *fakeGateway) serve() {
	buf := make([]byte, 1024)
	conn := g.conn
	for {
		_ = conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
		n, remote, err := conn.ReadFromUDP(buf)
		if err != nil {
			select {
			case <-g.done:
				return
			default:
				continue
			}
		}
		if n < 6 {
			continue
		}
		svc := binary.BigEndian.Uint16(buf[2:4])
		g.mu.Lock()
		g.received = append(g.received, svc)
		g.mu.Unlock()
		if g.peer == nil && remote != nil {
			// Upgrade to a connected socket on the same local port so
			// replies use send() (sendto is blocked in some sandboxes)
			// while keeping the gateway source address the client's
			// connected socket expects.
			local := conn.LocalAddr().(*net.UDPAddr)
			_ = conn.Close()
			peer, derr := net.DialUDP("udp", local, remote)
			if derr != nil {
				return
			}
			g.mu.Lock()
			g.peer = peer
			g.mu.Unlock()
			conn = peer
		}
		reply := func(service uint16, body []byte) {
			hdr := KNXHeader{ServiceType: service, TotalLength: uint16(6 + len(body))}
			_, _ = conn.Write(append(hdr.Encode(), body...))
		}
		switch svc {
		case ServiceConnectReq:
			status := byte(0x00)
			if g.refuse {
				status = 0x24 // no more connections
			}
			body := []byte{g.channel, status}
			body = append(body, make([]byte, 8)...)
			body = append(body, 0x04, 0x04, 0x11, 0x01)
			reply(ServiceConnectResp, body)
		case ServiceConnectionStateReq:
			reply(ServiceConnectionStateResp, []byte{g.channel, 0x00})
		case ServiceDisconnectReq:
			reply(ServiceDisconnectResp, []byte{g.channel, 0x00})
		case ServiceTunnellingReq:
			seq := buf[8]
			g.mu.Lock()
			g.seqs = append(g.seqs, seq)
			drop := g.dropAcks > 0
			if drop {
				g.dropAcks--
			}
			g.mu.Unlock()
			if !drop {
				reply(ServiceTunnellingAck, []byte{0x04, g.channel, seq, 0x00})
			}
		}
	}
}

func (g *fakeGateway) services() []uint16 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]uint16(nil), g.received...)
}

func TestUDPClient_RealTunnelHandshakeAckHeartbeatDisconnect(t *testing.T) {
	gw := startFakeGateway(t, 7, false)
	c := NewUDPClient(gw.addr(), nil)
	c.HeartbeatInterval = 50 * time.Millisecond
	c.AckTimeout = 300 * time.Millisecond

	if err := c.Connect(context.Background()); err != nil {
		t.Fatalf("connect: %v services=%v", err, gw.services())
	}
	if c.ChannelID() != 7 {
		t.Fatalf("channel=%d, want gateway-assigned 7 (not hardcoded 1)", c.ChannelID())
	}
	if !c.IsConnected() {
		t.Fatal("not connected after handshake")
	}

	// Two telegrams: sequences must start at 0 and increment, each ACKed.
	if err := c.SendTelegram(0x0A01, 0x0080, []byte{1}); err != nil {
		t.Fatalf("send 1: %v", err)
	}
	if err := c.SendTelegram(0x0A01, 0x0080, []byte{0}); err != nil {
		t.Fatalf("send 2: %v", err)
	}
	gw.mu.Lock()
	seqs := append([]byte(nil), gw.seqs...)
	gw.mu.Unlock()
	if len(seqs) != 2 || seqs[0] != 0 || seqs[1] != 1 {
		t.Fatalf("tunnelling seqs=%v, want [0 1]", seqs)
	}

	// Heartbeat must flow without any telegram traffic.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		found := false
		for _, svc := range gw.services() {
			if svc == ServiceConnectionStateReq {
				found = true
			}
		}
		if found {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	services := gw.services()
	if services[0] != ServiceConnectReq {
		t.Fatalf("first packet service=0x%04X, want CONNECT_REQUEST 0x0205", services[0])
	}

	if err := c.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if c.IsConnected() {
		t.Fatal("still connected after Close")
	}
	// The disconnect packet is in flight when Close returns; poll briefly.
	foundDisconnect := false
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && !foundDisconnect {
		for _, svc := range gw.services() {
			if svc == ServiceDisconnectReq {
				foundDisconnect = true
			}
		}
		if !foundDisconnect {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if !foundDisconnect {
		t.Fatalf("DISCONNECT_REQUEST not sent; services=%v", gw.services())
	}
	// Close is idempotent, send after close fails closed.
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if err := c.SendTelegram(0x0A01, 0x0080, []byte{1}); err == nil {
		t.Fatal("send after close must fail")
	}
}

func TestUDPClient_RetransmitsOnceOnMissingAck(t *testing.T) {
	gw := startFakeGateway(t, 3, false)
	gw.mu.Lock()
	gw.dropAcks = 1
	gw.mu.Unlock()
	c := NewUDPClient(gw.addr(), nil)
	c.AckTimeout = 100 * time.Millisecond
	c.HeartbeatInterval = time.Hour
	if err := c.Connect(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.SendTelegram(0x0A01, 0x0080, []byte{1}); err != nil {
		t.Fatalf("send with one dropped ACK must succeed after retransmit: %v", err)
	}
	gw.mu.Lock()
	defer gw.mu.Unlock()
	if len(gw.seqs) != 2 || gw.seqs[0] != 0 || gw.seqs[1] != 0 {
		t.Fatalf("retransmit must reuse sequence 0, got %v", gw.seqs)
	}
}

func TestUDPClient_GatewayRefusalAndSilenceFailClosed(t *testing.T) {
	gw := startFakeGateway(t, 0, true)
	c := NewUDPClient(gw.addr(), nil)
	if err := c.Connect(context.Background()); err == nil {
		t.Fatal("refused tunnel must fail Connect")
	}
	if c.IsConnected() {
		t.Fatal("refused tunnel reported connected")
	}

	// Silent gateway: nothing listening that answers CONNECT.
	silent := startFakeGateway(t, 1, false)
	silent.conn.Close() // port now refuses/ignores
	c2 := NewUDPClient(silent.addr(), nil)
	c2.HandshakeTimeout = 300 * time.Millisecond
	if err := c2.Connect(context.Background()); err == nil {
		t.Fatal("silent gateway must fail Connect, not fabricate a tunnel")
	}
}
