package failover

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/domus-hub/domus/internal/domain/events"
	"github.com/google/uuid"
)

// ErrNotConfigured is returned by HA operations while HA is not
// configured. The configured base (see HAConfig) provides peer heartbeat,
// a leadership lease and fencing epochs. It deliberately does NOT provide
// Keepalived/VIP or WAL replication: status keeps reporting those as
// disabled, and promotion is only possible by acquiring the lease.
var ErrNotConfigured = errors.New("failover: high availability is not configured (set peer URL, heartbeat token and lease path to enable heartbeat/lease/fencing; VIP and WAL replication remain unimplemented)")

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
	// LeaseEpoch is the current fencing epoch (0 while unconfigured).
	LeaseEpoch int64 `json:"lease_epoch"`
	// LeaseHolder is the node currently holding the leadership lease.
	LeaseHolder string `json:"lease_holder,omitempty"`
	// Consensus mode fields (zero in lease mode).
	Term         int64  `json:"term,omitempty"`
	LeaderID     string `json:"leader_id,omitempty"`
	AppliedIndex int64  `json:"applied_index,omitempty"`
	CommitIndex  int64  `json:"commit_index,omitempty"`
	ClusterSize  int    `json:"cluster_size,omitempty"`
}

// HeartbeatPacket is exchanged between primary and standby hubs.
type HeartbeatPacket struct {
	SenderNodeID      string    `json:"sender_node_id"`
	SenderRole        NodeRole  `json:"sender_role"`
	WALSequenceNumber int64     `json:"wal_sequence_number"`
	SentAt            time.Time `json:"sent_at"`
	// LeaseEpoch is the sender's fencing epoch when it holds the lease.
	LeaseEpoch int64 `json:"lease_epoch,omitempty"`
}

// HAConfig enables the heartbeat/lease/fencing base. All of PeerURL,
// Token and LeasePath are required; anything less stays disabled.
type HAConfig struct {
	PeerURL           string // base URL of the peer hub, e.g. http://192.168.1.101:8080
	Token             string // shared heartbeat token (X-Domus-Failover-Token)
	LeasePath         string // lease file; must be shared storage to fence across hosts
	HeartbeatInterval time.Duration
	LeaseTTL          time.Duration
	HTTPClient        *http.Client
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

	cfg        *HAConfig
	lease      *FileLease
	cluster    *ClusterNode
	clusterCfg *ClusterConfig
	// haBroken is set when cluster HA was configured but invalid: writes
	// stay fenced (fail closed) instead of silently becoming single-node.
	haBroken   string
	epoch      int64
	peerNodeID string
	peerEpoch  int64
	startOnce  sync.Once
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

// WithHAConfig enables heartbeat/lease/fencing. Incomplete configuration
// leaves the service disabled (fail closed) and is logged.
func (s *Service) WithHAConfig(cfg HAConfig) *Service {
	if strings.TrimSpace(cfg.PeerURL) == "" || strings.TrimSpace(cfg.Token) == "" || strings.TrimSpace(cfg.LeasePath) == "" {
		slog.Warn("failover: incomplete HA configuration, staying disabled (peer URL, token and lease path are all required)")
		return s
	}
	if cfg.HeartbeatInterval <= 0 {
		cfg.HeartbeatInterval = time.Second
	}
	if cfg.LeaseTTL <= 0 {
		cfg.LeaseTTL = 5 * time.Second
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 2 * time.Second}
	}
	s.mu.Lock()
	s.cfg = &cfg
	s.lease = &FileLease{Path: cfg.LeasePath}
	s.peerAddress = cfg.PeerURL
	s.heartbeatInterval = cfg.HeartbeatInterval
	s.mu.Unlock()
	return s
}

func (s *Service) configured() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg != nil && s.lease != nil
}

// GetStatus returns the current High Availability status. Unconfigured it
// reports disabled/single-node and invents nothing. Configured it reports
// the real lease holder/epoch and peer heartbeat freshness; replication
// and VIP stay explicitly disabled.
func (s *Service) GetStatus() ClusterStatus {
	s.mu.RLock()
	cfg, lease, epoch := s.cfg, s.lease, s.epoch
	lastHB, peerEpoch := s.lastHeartbeat, s.peerEpoch
	s.mu.RUnlock()

	base := ClusterStatus{
		NodeID:              s.nodeID,
		Role:                RoleSingleNode,
		Health:              HealthDisabled,
		Enabled:             false,
		ReplicationEnabled:  false,
		FencingEnabled:      false,
		Reason:              ErrNotConfigured.Error(),
		PeerAddress:         s.peerAddress,
		VirtualIP:           "",
		HeartbeatIntervalMs: int(s.heartbeatInterval.Milliseconds()),
		FailoverTimeoutMs:   int((s.heartbeatInterval * time.Duration(s.failoverThreshold)).Milliseconds()),
		ReplicationLagMs:    nil,
		UptimeSec:           int64(time.Since(s.startedAt).Seconds()),
	}
	s.mu.RLock()
	cluster, clusterCfg, haBroken := s.cluster, s.clusterCfg, s.haBroken
	s.mu.RUnlock()
	if haBroken != "" {
		base.Enabled = true
		base.FencingEnabled = true
		base.Role = RoleStandby
		base.Health = HealthDegraded
		base.Reason = "cluster HA configured but invalid, writes fenced: " + haBroken
		return base
	}
	if cluster != nil {
		st := cluster.Status()
		base.Enabled = true
		base.FencingEnabled = true
		base.Role = st.Role
		base.Term = st.Term
		base.LeaderID = st.LeaderID
		base.LeaseHolder = st.LeaderID
		base.LeaseEpoch = st.Term
		base.AppliedIndex = st.AppliedIndex
		base.CommitIndex = st.CommitIndex
		base.WALSequenceNumber = st.AppliedIndex
		base.ClusterSize = len(clusterCfg.Members)
		base.ReplicationEnabled = clusterCfg.ReplicaPath != "" || clusterCfg.DBPath != ""
		// ReplicationLagMs stays nil: lag here is measured in log
		// entries (AppliedIndex vs leader), not milliseconds.
		if st.LeaseValid || (st.Role == RoleStandby && st.LeaderID != "") {
			base.Health = HealthSynced
		} else {
			base.Health = HealthDegraded
		}
		base.Reason = "consensus election/lease/fencing active; async snapshot+WAL replication; VIP external (keepalived)"
		return base
	}
	if cfg == nil || lease == nil {
		return base
	}

	rec, _ := lease.Current()
	base.Enabled = true
	base.FencingEnabled = true
	base.LeaseHolder = rec.Holder
	base.LeaseEpoch = rec.Epoch
	base.LastHeartbeat = lastHB
	base.Reason = "heartbeat/lease/fencing active; VIP and WAL replication are not implemented"
	switch {
	case rec.Holder == s.nodeID && epoch == rec.Epoch && time.Now().UTC().Before(rec.ExpiresAt):
		base.Role = RoleLeader
	case rec.Holder != "" && rec.Holder != s.nodeID:
		base.Role = RoleStandby
	default:
		base.Role = RoleStandby
	}
	_ = peerEpoch
	if !lastHB.IsZero() && time.Since(lastHB) <= s.heartbeatInterval*time.Duration(s.failoverThreshold) {
		base.Health = HealthSynced
		base.MissedHeartbeats = 0
	} else {
		base.Health = HealthDegraded
		if !lastHB.IsZero() {
			base.MissedHeartbeats = int(time.Since(lastHB) / s.heartbeatInterval)
		}
	}
	return base
}

// ReceiveHeartbeat records a peer heartbeat. A peer advertising a higher
// fencing epoch fences this node: it steps down immediately.
func (s *Service) ReceiveHeartbeat(pkt HeartbeatPacket) (HeartbeatPacket, error) {
	if !s.configured() {
		return HeartbeatPacket{}, ErrNotConfigured
	}
	if pkt.SenderNodeID == "" || pkt.SenderNodeID == s.nodeID {
		return HeartbeatPacket{}, fmt.Errorf("failover: invalid heartbeat sender %q", pkt.SenderNodeID)
	}
	s.mu.Lock()
	s.lastHeartbeat = time.Now().UTC()
	s.missedHeartbeats = 0
	s.peerNodeID = pkt.SenderNodeID
	if pkt.LeaseEpoch > s.peerEpoch {
		s.peerEpoch = pkt.LeaseEpoch
	}
	fenced := s.epoch > 0 && pkt.LeaseEpoch > s.epoch
	if fenced {
		slog.Warn("failover: fenced by peer with higher epoch, stepping down",
			"peer", pkt.SenderNodeID, "peer_epoch", pkt.LeaseEpoch, "our_epoch", s.epoch)
		s.epoch = 0
		s.role = RoleStandby
	}
	epoch := s.epoch
	s.mu.Unlock()

	role := RoleStandby
	if epoch > 0 {
		role = RoleLeader
	}
	return HeartbeatPacket{
		SenderNodeID: s.nodeID, SenderRole: role,
		SentAt: time.Now().UTC(), LeaseEpoch: epoch,
	}, nil
}

// PromoteToLeader acquires the leadership lease. Without configuration it
// fails closed; while a peer holds a live lease it returns ErrLeaseHeld.
// There is no auto-promotion and no VIP/replication takeover.
func (s *Service) PromoteToLeader(reason string) error {
	s.mu.RLock()
	cluster := s.cluster
	s.mu.RUnlock()
	if cluster != nil {
		// Consensus promotion = call an election; majority decides.
		cluster.TriggerElection(context.Background())
		if !cluster.CanWrite() {
			return fmt.Errorf("%w: election did not produce a majority lease (yet)", ErrLeaseHeld)
		}
		return nil
	}
	if !s.configured() {
		return ErrNotConfigured
	}
	s.mu.RLock()
	lease, ttl := s.lease, s.cfg.LeaseTTL
	s.mu.RUnlock()
	rec, err := lease.Acquire(s.nodeID, ttl)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.epoch = rec.Epoch
	s.role = RoleLeader
	s.mu.Unlock()
	slog.Info("failover: leadership lease acquired", "node", s.nodeID, "epoch", rec.Epoch, "reason", reason)
	return nil
}

// DemoteToStandby releases the leadership lease.
func (s *Service) DemoteToStandby() error {
	s.mu.RLock()
	cluster := s.cluster
	s.mu.RUnlock()
	if cluster != nil {
		cluster.StepDown()
		return nil
	}
	if !s.configured() {
		return ErrNotConfigured
	}
	s.mu.RLock()
	lease, epoch := s.lease, s.epoch
	s.mu.RUnlock()
	if epoch == 0 {
		return nil
	}
	if err := lease.Release(s.nodeID, epoch); err != nil {
		return err
	}
	s.mu.Lock()
	s.epoch = 0
	s.role = RoleStandby
	s.mu.Unlock()
	return nil
}

// CheckFence reports whether this node still holds the lease at the epoch
// it acquired. Writers acting as leader must consult it; false means a
// newer leader exists (or the lease expired) and writes must stop.
func (s *Service) CheckFence() bool {
	s.mu.RLock()
	cluster := s.cluster
	s.mu.RUnlock()
	if cluster != nil {
		return cluster.CanWrite()
	}
	if !s.configured() {
		return false
	}
	s.mu.RLock()
	lease, epoch := s.lease, s.epoch
	s.mu.RUnlock()
	if epoch == 0 {
		return false
	}
	return lease.CheckFence(s.nodeID, epoch)
}

// Epoch returns this node's fencing epoch (0 when not leader).
func (s *Service) Epoch() int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.epoch
}

// Start launches the heartbeat sender + lease renewal loop. No-op while
// unconfigured. The loop stops when ctx is cancelled.
func (s *Service) Start(ctx context.Context) {
	s.mu.RLock()
	cluster := s.cluster
	s.mu.RUnlock()
	if cluster != nil {
		cluster.Start(ctx)
		return
	}
	if !s.configured() {
		return
	}
	s.startOnce.Do(func() {
		go s.loop(ctx)
	})
}

func (s *Service) loop(ctx context.Context) {
	s.mu.RLock()
	interval := s.cfg.HeartbeatInterval
	s.mu.RUnlock()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.tick(ctx)
		}
	}
}

// tick renews the lease (stepping down if fenced) and sends one heartbeat.
func (s *Service) tick(ctx context.Context) {
	s.mu.RLock()
	lease, epoch, cfg := s.lease, s.epoch, s.cfg
	s.mu.RUnlock()
	if epoch > 0 {
		if _, err := lease.Renew(s.nodeID, epoch, cfg.LeaseTTL); err != nil {
			slog.Warn("failover: lease renewal failed, stepping down", "error", err)
			s.mu.Lock()
			s.epoch = 0
			s.role = RoleStandby
			s.mu.Unlock()
			epoch = 0
		}
	}
	role := RoleStandby
	if epoch > 0 {
		role = RoleLeader
	}
	pkt := HeartbeatPacket{SenderNodeID: s.nodeID, SenderRole: role, SentAt: time.Now().UTC(), LeaseEpoch: epoch}
	body, err := json.Marshal(pkt)
	if err != nil {
		return
	}
	url := strings.TrimSuffix(cfg.PeerURL, "/") + "/api/v1/system/failover/heartbeat"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Domus-Failover-Token", cfg.Token)
	resp, err := cfg.HTTPClient.Do(req)
	if err != nil {
		s.mu.Lock()
		s.missedHeartbeats++
		s.mu.Unlock()
		slog.Debug("failover: heartbeat send failed", "error", err)
		return
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode != http.StatusOK {
		s.mu.Lock()
		s.missedHeartbeats++
		s.mu.Unlock()
		slog.Warn("failover: peer rejected heartbeat", "status", resp.StatusCode)
	}
}

// CheckHeartbeatTick is retained for compatibility. It never auto-promotes:
// promotion requires acquiring the lease (PromoteToLeader), so a partitioned
// standby cannot crown itself.
func (s *Service) CheckHeartbeatTick() {}

// CanWrite reports whether mutating operations may proceed. Unconfigured
// single-node deployments may write; configured HA nodes may write only
// while holding a live lease at their fencing epoch.
func (s *Service) CanWrite() bool {
	if s == nil {
		return true
	}
	s.mu.RLock()
	cluster, haBroken := s.cluster, s.haBroken
	s.mu.RUnlock()
	if haBroken != "" {
		return false // configured-but-invalid HA fences writes
	}
	if cluster != nil {
		return cluster.CanWrite()
	}
	if !s.configured() {
		return true
	}
	return s.CheckFence()
}

// Configured reports whether HA lease/fencing is enabled.
func (s *Service) Configured() bool {
	if s == nil {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cluster != nil || s.haBroken != "" || (s.cfg != nil && s.lease != nil)
}

// WithClusterConfig enables consensus HA. An invalid configuration fences
// writes (fail closed) rather than silently running single-node.
func (s *Service) WithClusterConfig(cfg ClusterConfig) *Service {
	node, err := NewClusterNode(cfg)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		slog.Error("failover: invalid cluster configuration, writes fenced", "error", err)
		s.haBroken = err.Error()
		return s
	}
	s.cluster = node
	c := cfg
	s.clusterCfg = &c
	s.nodeID = cfg.NodeID
	return s
}

// Cluster returns the consensus node, or nil in lease/single-node mode.
func (s *Service) Cluster() *ClusterNode {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cluster
}

// LeaderHealthy is the keepalived health predicate: true only on the node
// currently allowed to write (leader with fresh majority lease), or on an
// unconfigured single node.
func (s *Service) LeaderHealthy() bool {
	if s == nil || !s.Configured() {
		return true
	}
	return s.CanWrite()
}
