package tuya_local

import (
	"net"
	"testing"
	"time"
)

func TestDeviceClientReportsDisconnectedAfterPeerCloses(t *testing.T) {
	clientConn, peerConn := net.Pipe()
	defer peerConn.Close()
	client := NewDeviceClient("test", "127.0.0.1", []byte("0123456789abcdef"), "3.3", CategorySwitch, nil)
	client.mu.Lock()
	client.conn = clientConn
	client.closed.Store(false)
	client.mu.Unlock()
	go client.readLoop(clientConn)
	if !client.IsConnected() { t.Fatal("client should be connected before peer closes") }
	_ = peerConn.Close()
	deadline := time.Now().Add(time.Second)
	for client.IsConnected() && time.Now().Before(deadline) { time.Sleep(time.Millisecond) }
	if client.IsConnected() { t.Fatal("client must report disconnected after EOF") }
	_ = client.Close()
}
