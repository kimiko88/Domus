package failover

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// Regression tests for audit C02 base: real lease/fencing/heartbeat,
// honest non-claims for VIP/replication.

func TestFileLease_MutualExclusionEpochFencing(t *testing.T) {
	lease := &FileLease{Path: filepath.Join(t.TempDir(), "lease.json")}
	now := time.Now().UTC()
	lease.Now = func() time.Time { return now }

	rec, err := lease.Acquire("hub_a", time.Minute)
	if err != nil || rec.Epoch != 1 {
		t.Fatalf("acquire a: %+v %v", rec, err)
	}
	if _, err := lease.Acquire("hub_b", time.Minute); !errors.Is(err, ErrLeaseHeld) {
		t.Fatalf("second holder must be refused, got %v", err)
	}
	if !lease.CheckFence("hub_a", 1) || lease.CheckFence("hub_b", 1) {
		t.Fatal("fence check wrong while a holds epoch 1")
	}
	// Lease expires: b takes over at epoch 2, a is fenced.
	now = now.Add(2 * time.Minute)
	rec, err = lease.Acquire("hub_b", time.Minute)
	if err != nil || rec.Epoch != 2 {
		t.Fatalf("acquire b after expiry: %+v %v", rec, err)
	}
	if lease.CheckFence("hub_a", 1) {
		t.Fatal("stale holder a must be fenced")
	}
	if _, err := lease.Renew("hub_a", 1, time.Minute); !errors.Is(err, ErrFenced) {
		t.Fatalf("stale renew must be fenced, got %v", err)
	}
	if _, err := lease.Renew("hub_b", 2, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := lease.Release("hub_b", 2); err != nil {
		t.Fatal(err)
	}
	rec, err = lease.Acquire("hub_a", time.Minute)
	if err != nil || rec.Epoch != 3 {
		t.Fatalf("epoch must keep increasing after release: %+v %v", rec, err)
	}
}

func configuredService(t *testing.T, node, peerURL, leasePath string) *Service {
	t.Helper()
	return NewService(node, RoleStandby, "", nil).WithHAConfig(HAConfig{
		PeerURL: peerURL, Token: "test-token-123456", LeasePath: leasePath,
		HeartbeatInterval: 50 * time.Millisecond, LeaseTTL: time.Second,
	})
}

func TestFailoverConfigured_PromoteFenceHeartbeat(t *testing.T) {
	leasePath := filepath.Join(t.TempDir(), "lease.json")
	var heartbeats atomic.Int32
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Domus-Failover-Token") != "test-token-123456" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		heartbeats.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer peer.Close()

	a := configuredService(t, "hub_a", peer.URL, leasePath)
	b := configuredService(t, "hub_b", peer.URL, leasePath)

	if err := a.PromoteToLeader("test"); err != nil {
		t.Fatal(err)
	}
	if !a.CheckFence() || a.Epoch() != 1 {
		t.Fatalf("a fence/epoch wrong: epoch=%d", a.Epoch())
	}
	if err := b.PromoteToLeader("test"); !errors.Is(err, ErrLeaseHeld) {
		t.Fatalf("b promotion while a holds lease: %v", err)
	}
	st := a.GetStatus()
	if !st.Enabled || !st.FencingEnabled || st.ReplicationEnabled || st.VirtualIP != "" {
		t.Fatalf("status must enable fencing only, no replication/VIP claims: %+v", st)
	}
	if st.Role != RoleLeader || st.LeaseHolder != "hub_a" || st.LeaseEpoch != 1 {
		t.Fatalf("leader status wrong: %+v", st)
	}
	if st.ReplicationLagMs != nil {
		t.Fatal("replication lag must stay null")
	}

	// Heartbeat sender really posts to the peer.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.Start(ctx)
	deadline := time.Now().Add(2 * time.Second)
	for heartbeats.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if heartbeats.Load() == 0 {
		t.Fatal("no heartbeat sent to peer")
	}

	// Peer heartbeat with higher epoch fences a.
	if _, err := a.ReceiveHeartbeat(HeartbeatPacket{SenderNodeID: "hub_b", LeaseEpoch: 5, SentAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if a.Epoch() != 0 || a.CheckFence() {
		t.Fatal("higher peer epoch must fence this node")
	}
	if a.GetStatus().Health != HealthSynced {
		t.Fatalf("fresh peer heartbeat must report synced, got %+v", a.GetStatus())
	}
}

func TestFailoverIncompleteConfigStaysDisabled(t *testing.T) {
	svc := NewService("hub_a", RoleStandby, "", nil).WithHAConfig(HAConfig{PeerURL: "http://peer:8080"})
	if svc.GetStatus().Enabled {
		t.Fatal("incomplete HA config must stay disabled")
	}
	if err := svc.PromoteToLeader("test"); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("promote while disabled: %v", err)
	}
}
