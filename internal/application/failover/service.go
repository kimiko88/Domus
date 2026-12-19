package failover

import (
	"errors"
	"sync"
	"time"

	"github.com/domus-hub/domus/internal/domain/events"
	"github.com/google/uuid"
)

// ErrNotConfigured is returned by every HA operation. Dual-hub high
// availability is not implemented in production wiring: there is no peer
// heartbeat sender, no Keepalived/VIP management, no WAL replication and no
// fencing that would stop a demoted node from accepting writes. Rather than
// simulate leadership, every operation fails closed and the status reports
// "disabled" until a real, fenced implementation exists.
var ErrNotConfigured = errors.New("failover: high availability is disabled (no peer heartbeat, VIP, WAL replication or fencing is configured)")

// NodeRole represents the current role of this node in the HA cluster.
type NodeRole string

const (
	RoleLeader     NodeRole = "leader"      // Primary node accepting traffic and write operations
	RoleStandby    NodeRole = "standby"     // Secondary node continuously synchronizing and monitoring leader
	RoleSingleNode NodeRole = "single_node" // HA disabled: this hub runs alone and claims no cluster role
)

// ClusterHealth represents the health state of the dual-hub cluster.
type ClusterHealth string

const (
	HealthDisabled   ClusterHealth = "disabled"    // HA is not configured/implemented; single-node operation
	HealthSynced     ClusterHealth = "synced"      // Both primary and standby communicating cleanly
	HealthDegraded   ClusterHealth = "degraded"    // Peer unreachable, running in single-node mode
	HealthFailedOver ClusterHealth = "failed_over" // Secondary took over after primary failure
)

// ClusterStatus represents the runtime status of the HA failover manager.
type ClusterStatus struct {
	NodeID              string        `json:"node_id"`
	Role                NodeRole      `json:"role"`
	Health              ClusterHealth `json:"health"`
	Enabled             bool          `json:"enabled"`
	ReplicationEnabled  bool          `json:"replication_enabled"`
	FencingEnabled      bool          `json:"fencing_enabled"`
	Reason              string        `json:"reason,omitempty"`
	PeerAddress         string        `json:"peer_address"`
	VirtualIP           string        `json:"virtual_ip,omitempty"`
	LastHeartbeat       time.Time     `json:"last_heartbeat"`
	HeartbeatIntervalMs int           `json:"heartbeat_interval_ms"`
	FailoverTimeoutMs   int           `json:"failover_timeout_ms"`
	MissedHeartbeats    int           `json:"missed_heartbeats"`
	// ReplicationLagMs is nil (JSON null) while replication is disabled:
	// an unknown lag must never be reported as a measured 0 ms.
	ReplicationLagMs  *int  `json:"replication_lag_ms"`
	WALSequenceNumber int64 `json:"wal_sequence_number"`
	UptimeSec         int64 `json:"uptime_sec"`
}

// HeartbeatPacket is exchanged between primary and standby hubs.
type HeartbeatPacket struct {
	SenderNodeID      string    `json:"sender_node_id"`
	SenderRole        NodeRole  `json:"sender_role"`
	WALSequenceNumber int64     `json:"wal_sequence_number"`
	SentAt            time.Time `json:"sent_at"`
}

// Service reports HA status. It deliberately performs no failover: see
// ErrNotConfigured.
type Service struct {
	mu                sync.RWMutex
	nodeID            string
	role              NodeRole
	peerAddress       string
	virtualIP         string
	lastHeartbeat     time.Time
	missedHeartbeats  int
	heartbeatInterval time.Duration
	failoverThreshold int // Max missed heartbeats before failover
	walSeq            int64
	startedAt         time.Time
	bus               events.Bus
	stopCh            chan struct{}
}

// NewService constructs the failover status service. The peer address is kept
// for diagnostics only; configuring it does not enable HA, because the
// heartbeat sender, VIP, replication and fencing do not exist yet.
func NewService(nodeID string, role NodeRole, peerAddress string, bus events.Bus) *Service {
	if nodeID == "" {
		nodeID = "node_" + uuid.NewString()[:8]
	}
	if role == "" {
		role = RoleSingleNode
	}

	return &Service{
		nodeID:            nodeID,
		role:              role,
		peerAddress:       peerAddress,
		virtualIP:         "",
		lastHeartbeat:     time.Time{},
		heartbeatInterval: 1000 * time.Millisecond,
		failoverThreshold: 2,
		walSeq:            0,
		startedAt:         time.Now().UTC(),
		bus:               bus,
		stopCh:            make(chan struct{}),
	}
}

// GetStatus returns the current High Availability status. It always reports
// disabled/single-node in this build; nothing here is measured from a peer.
func (s *Service) GetStatus() ClusterStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return ClusterStatus{
		NodeID:              s.nodeID,
		Role:                RoleSingleNode,
		Health:              HealthDisabled,
		Enabled:             false,
		ReplicationEnabled:  false,
		FencingEnabled:      false,
		Reason:              ErrNotConfigured.Error(),
		PeerAddress:         s.peerAddress,
		VirtualIP:           "",
		LastHeartbeat:       time.Time{},
		HeartbeatIntervalMs: int(s.heartbeatInterval.Milliseconds()),
		FailoverTimeoutMs:   int((s.heartbeatInterval * time.Duration(s.failoverThreshold)).Milliseconds()),
		MissedHeartbeats:    0,
		ReplicationLagMs:    nil,
		WALSequenceNumber:   0,
		UptimeSec:           int64(time.Since(s.startedAt).Seconds()),
	}
}

// ReceiveHeartbeat fails closed: accepting a heartbeat would imply a peer
// relationship, replication state and fencing that do not exist.
func (s *Service) ReceiveHeartbeat(pkt HeartbeatPacket) (HeartbeatPacket, error) {
	return HeartbeatPacket{}, ErrNotConfigured
}

// PromoteToLeader fails closed: changing an in-memory enum is not a failover,
// and without fencing it would risk two nodes accepting writes.
func (s *Service) PromoteToLeader(reason string) error {
	return ErrNotConfigured
}

// DemoteToStandby fails closed for the same reason as PromoteToLeader.
func (s *Service) DemoteToStandby() error {
	return ErrNotConfigured
}

// CheckHeartbeatTick is a no-op while HA is disabled: missed heartbeats must
// never auto-promote a node that has no fencing or replicated state.
func (s *Service) CheckHeartbeatTick() {}
