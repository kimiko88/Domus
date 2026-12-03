package failover

import (
	"context"
	"testing"
	"time"

	"github.com/domus-hub/domus/internal/domain/events"
)

type mockFailoverBus struct {
	events []events.Event
}

func (m *mockFailoverBus) Publish(ctx context.Context, e events.Event) error {
	m.events = append(m.events, e)
	return nil
}
func (m *mockFailoverBus) Subscribe(t events.EventType, h events.Handler) func() { return func() {} }
func (m *mockFailoverBus) SubscribeAll(h events.Handler) func()                  { return func() {} }
func (m *mockFailoverBus) Close() error                                          { return nil }

func TestFailoverService_HeartbeatAndPromotion(t *testing.T) {
	bus := &mockFailoverBus{}
	svc := NewService("hub_primary", RoleLeader, "192.168.1.101:8080", bus)

	status := svc.GetStatus()
	if status.Role != RoleLeader {
		t.Errorf("expected role leader, got %s", status.Role)
	}

	// 1. Inbound Heartbeat from standby
	resp := svc.ReceiveHeartbeat(HeartbeatPacket{
		SenderNodeID:      "hub_secondary",
		SenderRole:        RoleStandby,
		WALSequenceNumber: 2000000,
		SentAt:            time.Now().UTC(),
	})
	if resp.SenderNodeID != "hub_primary" {
		t.Errorf("expected sender node hub_primary, got %s", resp.SenderNodeID)
	}

	// 2. Standby node test & Auto-failover
	standby := NewService("hub_secondary", RoleStandby, "192.168.1.100:8080", bus)
	if standby.GetStatus().Role != RoleStandby {
		t.Errorf("expected standby role")
	}

	// Simulate missed ticks
	standby.CheckHeartbeatTick()
	if standby.GetStatus().Role != RoleStandby {
		t.Errorf("still standby after 1 tick")
	}

	// Second missed tick triggers promotion
	standby.CheckHeartbeatTick()
	if standby.GetStatus().Role != RoleLeader {
		t.Errorf("expected promotion to leader after 2 missed ticks, got %s", standby.GetStatus().Role)
	}
}

func TestFailoverStatusDoesNotInventPeerHealthOrReplication(t *testing.T) {
	svc := NewService("hub_primary", RoleLeader, "192.168.1.101:8080", nil)
	status := svc.GetStatus()

	if status.Health != HealthDegraded {
		t.Fatalf("expected degraded status until first peer heartbeat, got %s", status.Health)
	}
	if !status.LastHeartbeat.IsZero() {
		t.Fatalf("expected no heartbeat timestamp before a packet arrives, got %s", status.LastHeartbeat)
	}
	if status.VirtualIP != "" {
		t.Fatalf("expected no virtual IP to be reported before takeover, got %q", status.VirtualIP)
	}
	if status.ReplicationLagMs != 0 || status.WALSequenceNumber != 0 {
		t.Fatalf("expected unknown replication metrics to remain zero, got lag=%d WAL=%d", status.ReplicationLagMs, status.WALSequenceNumber)
	}

	svc.ReceiveHeartbeat(HeartbeatPacket{
		SenderNodeID:      "hub_secondary",
		SenderRole:        RoleStandby,
		WALSequenceNumber: 2000000,
		SentAt:            time.Now().UTC(),
	})
	status = svc.GetStatus()
	if status.Health != HealthSynced {
		t.Fatalf("expected a fresh real heartbeat to mark peer as synced, got %s", status.Health)
	}
	if status.LastHeartbeat.IsZero() {
		t.Fatal("expected received heartbeat timestamp to be populated")
	}
}
