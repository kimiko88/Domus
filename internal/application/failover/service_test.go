package failover

import (
	"context"
	"errors"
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

// HA has no heartbeat sender, VIP, WAL replication or fencing in production
// wiring, so status must say "disabled" and every operation must fail closed
// instead of simulating leadership.
func TestFailoverDisabledFailsClosed(t *testing.T) {
	bus := &mockFailoverBus{}
	for _, svc := range []*Service{
		NewService("hub_primary", RoleLeader, "", bus),
		NewService("hub_secondary", RoleStandby, "192.168.1.100:8080", bus),
		NewService("", "", "", nil),
	} {
		status := svc.GetStatus()
		if status.Health != HealthDisabled || status.Enabled {
			t.Fatalf("expected disabled HA, got health=%s enabled=%v", status.Health, status.Enabled)
		}
		if status.Role != RoleSingleNode {
			t.Fatalf("expected single_node role, got %s", status.Role)
		}
		if status.ReplicationEnabled || status.FencingEnabled {
			t.Fatalf("replication/fencing must not be claimed: %+v", status)
		}
		if status.ReplicationLagMs != nil {
			t.Fatalf("unknown replication lag must be null, got %d", *status.ReplicationLagMs)
		}
		if status.VirtualIP != "" || !status.LastHeartbeat.IsZero() || status.WALSequenceNumber != 0 {
			t.Fatalf("no VIP/heartbeat/WAL state may be invented: %+v", status)
		}
		if _, err := svc.ReceiveHeartbeat(HeartbeatPacket{SenderNodeID: "peer", SentAt: time.Now().UTC()}); !errors.Is(err, ErrNotConfigured) {
			t.Fatalf("heartbeat must fail closed, got %v", err)
		}
		if err := svc.PromoteToLeader("manual"); !errors.Is(err, ErrNotConfigured) {
			t.Fatalf("promotion must fail closed, got %v", err)
		}
		if err := svc.DemoteToStandby(); !errors.Is(err, ErrNotConfigured) {
			t.Fatalf("demotion must fail closed, got %v", err)
		}
		// Missed-heartbeat ticks must never auto-promote an unfenced node.
		for i := 0; i < 5; i++ {
			svc.CheckHeartbeatTick()
		}
		if svc.GetStatus().Role != RoleSingleNode {
			t.Fatal("heartbeat ticks must not change the role while HA is disabled")
		}
	}
	if len(bus.events) != 0 {
		t.Fatalf("disabled HA must not publish promotion events, got %d", len(bus.events))
	}
}
