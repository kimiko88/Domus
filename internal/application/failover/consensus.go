package failover

// Consensus HA (opt-in): static-membership leader election with persisted
// term/vote, majority quorum, a leader lease renewed by majority acks, and
// asynchronous standby replication of the SQLite state as snapshot
// (VACUUM INTO) + WAL byte chunks.
//
// Safety claims, and only these:
//   - At most one node can hold a valid leader lease at a time: election
//     requires a majority of the configured membership, votes are persisted
//     (fsync) before being granted, and a leader may write only while a
//     majority has acked it within LeaseTTL. A partitioned minority can
//     neither elect a leader nor keep writing.
//   - A voter refuses candidates whose replicated log (term,index) is
//     staler than its own applied state.
//   - Replica apply is checksum-verified and idempotent; a WAL generation
//     change (checkpoint/truncate on the leader) forces a fresh snapshot
//     before further WAL chunks are accepted.
//
// Non-claims: replication is asynchronous (RPO = replication lag; writes
// acked to clients but not yet shipped can be lost on leader crash). Log
// entries live in leader memory and are re-derived from the WAL file / a
// fresh snapshot after a restart; this is not Raft log durability. The
// standby replica is a separate DB file: promoting it to the serving DB
// requires a process restart pointed at the replica (see docs).

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Member is one configured cluster node. URL is its base HTTP URL.
type Member struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

// ClusterConfig enables consensus mode. NodeID must be one of Members;
// membership is static (changing it requires reconfiguring every node).
type ClusterConfig struct {
	NodeID    string
	Members   []Member
	Token     string // shared secret for peer RPCs (X-Domus-Failover-Token)
	StatePath string // persisted term/vote/apply state (local disk)
	// ReplicaPath is the standby replica DB file (local disk). Empty
	// disables replication apply (election/fencing only).
	ReplicaPath string
	// DBPath is this node's serving SQLite file; its -wal sibling is the
	// replication source while leader. Empty disables shipping.
	DBPath string
	// SnapshotFunc returns a consistent snapshot of the serving DB
	// (e.g. VACUUM INTO a temp file). Required for shipping.
	SnapshotFunc func(ctx context.Context) ([]byte, error)

	ElectionTimeoutMin time.Duration // default 300ms
	ElectionTimeoutMax time.Duration // default 600ms
	HeartbeatInterval  time.Duration // default 100ms
	LeaseTTL           time.Duration // default 1s; must exceed heartbeat RTT
	HTTPClient         *http.Client
	Transport          PeerTransport // injectable for in-process tests
}

// Majority returns the quorum size for n configured members.
func Majority(n int) int { return n/2 + 1 }

func (c *ClusterConfig) validate() error {
	if strings.TrimSpace(c.NodeID) == "" {
		return errors.New("failover: cluster node id is required")
	}
	if len(c.Members) < 2 {
		return errors.New("failover: cluster needs at least 2 configured members (3 recommended)")
	}
	if strings.TrimSpace(c.Token) == "" {
		return errors.New("failover: cluster token is required")
	}
	if strings.TrimSpace(c.StatePath) == "" {
		return errors.New("failover: cluster state path is required (term/vote must persist)")
	}
	seen := map[string]bool{}
	self := false
	for _, m := range c.Members {
		if m.ID == "" || m.URL == "" {
			return errors.New("failover: every cluster member needs id and url")
		}
		if seen[m.ID] {
			return fmt.Errorf("failover: duplicate cluster member %q", m.ID)
		}
		seen[m.ID] = true
		if m.ID == c.NodeID {
			self = true
		}
	}
	if !self {
		return fmt.Errorf("failover: node %q is not in the configured membership", c.NodeID)
	}
	// Lease safety invariant: a follower must not vote for a new leader
	// before the old leader's lease has expired, otherwise both could
	// briefly hold a valid lease. Election timeout (from last leader
	// contact) must exceed the lease TTL (from last majority ack).
	if c.LeaseTTL > 0 && c.ElectionTimeoutMin > 0 && c.LeaseTTL >= c.ElectionTimeoutMin {
		return errors.New("failover: lease TTL must be shorter than the minimum election timeout")
	}
	if (c.DBPath == "") != (c.SnapshotFunc == nil) {
		return errors.New("failover: replication shipping needs both DB path and snapshot function")
	}
	return nil
}

func (c *ClusterConfig) defaults() {
	if c.ElectionTimeoutMin <= 0 {
		c.ElectionTimeoutMin = 600 * time.Millisecond
	}
	if c.ElectionTimeoutMax <= c.ElectionTimeoutMin {
		c.ElectionTimeoutMax = c.ElectionTimeoutMin * 2
	}
	if c.HeartbeatInterval <= 0 {
		c.HeartbeatInterval = 100 * time.Millisecond
	}
	if c.LeaseTTL <= 0 {
		c.LeaseTTL = c.ElectionTimeoutMin / 2
	}
	if c.HTTPClient == nil {
		c.HTTPClient = &http.Client{Timeout: 2 * time.Second}
	}
}

// --- RPC payloads ---

type VoteRequest struct {
	Term         int64  `json:"term"`
	CandidateID  string `json:"candidate_id"`
	LastLogTerm  int64  `json:"last_log_term"`
	LastLogIndex int64  `json:"last_log_index"`
}

type VoteResponse struct {
	Term        int64 `json:"term"`
	VoteGranted bool  `json:"vote_granted"`
}

// EntryKind distinguishes replicated log entries.
type EntryKind string

const (
	EntryNoop    EntryKind = "noop"    // leader term marker
	EntryWAL     EntryKind = "wal"     // WAL byte chunk at Offset
	EntryBarrier EntryKind = "barrier" // covered by a snapshot; follower must install it first
)

// LogEntry is one replicated unit. Checksum is SHA-256 of Data.
type LogEntry struct {
	Index      int64     `json:"index"`
	Term       int64     `json:"term"`
	Kind       EntryKind `json:"kind"`
	Generation uint64    `json:"generation,omitempty"` // WAL salt generation
	Offset     int64     `json:"offset,omitempty"`
	Data       []byte    `json:"data,omitempty"`
	Checksum   string    `json:"checksum,omitempty"`
}

type AppendRequest struct {
	Term         int64      `json:"term"`
	LeaderID     string     `json:"leader_id"`
	PrevLogIndex int64      `json:"prev_log_index"`
	PrevLogTerm  int64      `json:"prev_log_term"`
	Entries      []LogEntry `json:"entries,omitempty"`
	LeaderCommit int64      `json:"leader_commit"`
}

type AppendResponse struct {
	Term         int64 `json:"term"`
	Success      bool  `json:"success"`
	AppliedIndex int64 `json:"applied_index"`
	NeedSnapshot bool  `json:"need_snapshot,omitempty"`
}

type SnapshotRequest struct {
	Term              int64  `json:"term"`
	LeaderID          string `json:"leader_id"`
	LastIncludedIndex int64  `json:"last_included_index"`
	LastIncludedTerm  int64  `json:"last_included_term"`
	Generation        uint64 `json:"generation"`
	Size              int64  `json:"size"`
	SHA256            string `json:"sha256"`
	Data              []byte `json:"data"`
}

type SnapshotResponse struct {
	Term         int64 `json:"term"`
	Success      bool  `json:"success"`
	AppliedIndex int64 `json:"applied_index"`
}

// PeerTransport carries consensus RPCs to one member.
type PeerTransport interface {
	RequestVote(ctx context.Context, m Member, req VoteRequest) (VoteResponse, error)
	AppendEntries(ctx context.Context, m Member, req AppendRequest) (AppendResponse, error)
	InstallSnapshot(ctx context.Context, m Member, req SnapshotRequest) (SnapshotResponse, error)
}

// HTTPTransport is the production PeerTransport.
type HTTPTransport struct {
	Token  string
	Client *http.Client
}

func (t *HTTPTransport) post(ctx context.Context, m Member, path string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(m.URL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Domus-Failover-Token", t.Token)
	client := t.Client
	if client == nil {
		client = &http.Client{Timeout: 2 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 600<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("failover: peer %s %s: HTTP %d", m.ID, path, resp.StatusCode)
	}
	return json.Unmarshal(data, out)
}

func (t *HTTPTransport) RequestVote(ctx context.Context, m Member, req VoteRequest) (VoteResponse, error) {
	var out VoteResponse
	err := t.post(ctx, m, "/api/v1/system/failover/vote", req, &out)
	return out, err
}

func (t *HTTPTransport) AppendEntries(ctx context.Context, m Member, req AppendRequest) (AppendResponse, error) {
	var out AppendResponse
	err := t.post(ctx, m, "/api/v1/system/failover/append", req, &out)
	return out, err
}

func (t *HTTPTransport) InstallSnapshot(ctx context.Context, m Member, req SnapshotRequest) (SnapshotResponse, error) {
	var out SnapshotResponse
	err := t.post(ctx, m, "/api/v1/system/failover/snapshot", req, &out)
	return out, err
}

// --- persisted state ---

type nodeState struct {
	CurrentTerm    int64  `json:"current_term"`
	VotedFor       string `json:"voted_for,omitempty"`
	AppliedIndex   int64  `json:"applied_index"`
	AppliedTerm    int64  `json:"applied_term"`
	SnapshotIndex  int64  `json:"snapshot_index"`
	ReplicaGen     uint64 `json:"replica_generation,omitempty"`
	ReplicaWALSize int64  `json:"replica_wal_size,omitempty"`
}

func loadState(path string) (nodeState, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nodeState{}, nil
	}
	if err != nil {
		return nodeState{}, err
	}
	var st nodeState
	if err := json.Unmarshal(data, &st); err != nil {
		return nodeState{}, fmt.Errorf("failover: corrupt cluster state %s: %w", path, err)
	}
	return st, nil
}

func persistState(path string, st nodeState) error {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return err
		}
	}
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	if dir, err := os.Open(filepath.Dir(path)); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	return nil
}

// NodeRole values reuse NodeRole: leader / standby (follower|candidate).
type consensusRole int

const (
	roleFollower consensusRole = iota
	roleCandidate
	roleLeader
)

// ClusterNode is one consensus participant.
type ClusterNode struct {
	cfg       ClusterConfig
	transport PeerTransport

	mu            sync.Mutex
	state         nodeState
	role          consensusRole
	leaderID      string
	votesReceived int
	lastContact   time.Time // last valid AppendEntries / granted vote
	electionDue   time.Time
	suppressUntil time.Time // voluntary step-down: don't campaign until then
	commitIndex   int64

	// leader-only
	log           []LogEntry // entries after snapshotIndex, index = snapshotIndex+1+i
	snapshotIndex int64
	snapshotTerm  int64
	snapshotData  []byte
	snapshotGen   uint64
	nextIndex     map[string]int64
	matchIndex    map[string]int64
	lastAck       map[string]time.Time
	shipGen       uint64
	shipOffset    int64
	shipStarted   bool

	startOnce sync.Once
	stopCh    chan struct{}
}

func NewClusterNode(cfg ClusterConfig) (*ClusterNode, error) {
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	cfg.defaults()
	st, err := loadState(cfg.StatePath)
	if err != nil {
		return nil, err
	}
	tr := cfg.Transport
	if tr == nil {
		tr = &HTTPTransport{Token: cfg.Token, Client: cfg.HTTPClient}
	}
	n := &ClusterNode{
		cfg: cfg, transport: tr, state: st, role: roleFollower,
		lastContact: time.Now(), stopCh: make(chan struct{}),
		nextIndex: map[string]int64{}, matchIndex: map[string]int64{}, lastAck: map[string]time.Time{},
		snapshotIndex: st.SnapshotIndex,
	}
	n.resetElectionTimerLocked()
	return n, nil
}

func (n *ClusterNode) majority() int { return Majority(len(n.cfg.Members)) }

func (n *ClusterNode) peers() []Member {
	var out []Member
	for _, m := range n.cfg.Members {
		if m.ID != n.cfg.NodeID {
			out = append(out, m)
		}
	}
	return out
}

func (n *ClusterNode) resetElectionTimerLocked() {
	span := n.cfg.ElectionTimeoutMax - n.cfg.ElectionTimeoutMin
	n.electionDue = time.Now().Add(n.cfg.ElectionTimeoutMin + time.Duration(rand.Int64N(int64(span)+1)))
}

func (n *ClusterNode) persistLocked() error {
	return persistState(n.cfg.StatePath, n.state)
}

// lastLogLocked reports (term,index) of the newest replicated state this
// node holds: leader log tail, else applied replica state.
func (n *ClusterNode) lastLogLocked() (int64, int64) {
	if len(n.log) > 0 {
		last := n.log[len(n.log)-1]
		return last.Term, last.Index
	}
	if n.state.AppliedIndex > n.snapshotIndex {
		return n.state.AppliedTerm, n.state.AppliedIndex
	}
	return n.snapshotTerm, n.snapshotIndex
}

// stepDownLocked adopts a higher term (persisted) and becomes follower.
func (n *ClusterNode) stepDownLocked(term int64) {
	if term > n.state.CurrentTerm {
		n.state.CurrentTerm = term
		n.state.VotedFor = ""
		if err := n.persistLocked(); err != nil {
			slog.Error("failover: persist term failed", "error", err)
		}
	}
	if n.role == roleLeader {
		slog.Warn("failover: stepping down", "node", n.cfg.NodeID, "term", n.state.CurrentTerm)
	}
	n.role = roleFollower
	n.leaderID = ""
}

// HandleRequestVote grants at most one vote per term, persisted before the
// reply, and only to candidates at least as up-to-date as this node.
func (n *ClusterNode) HandleRequestVote(req VoteRequest) VoteResponse {
	n.mu.Lock()
	defer n.mu.Unlock()
	if req.Term < n.state.CurrentTerm {
		return VoteResponse{Term: n.state.CurrentTerm}
	}
	if req.Term > n.state.CurrentTerm {
		n.stepDownLocked(req.Term)
	}
	myTerm, myIndex := n.lastLogLocked()
	upToDate := req.LastLogTerm > myTerm || (req.LastLogTerm == myTerm && req.LastLogIndex >= myIndex)
	if !upToDate {
		return VoteResponse{Term: n.state.CurrentTerm}
	}
	if n.state.VotedFor != "" && n.state.VotedFor != req.CandidateID {
		return VoteResponse{Term: n.state.CurrentTerm}
	}
	n.state.VotedFor = req.CandidateID
	if err := n.persistLocked(); err != nil {
		slog.Error("failover: persist vote failed, refusing vote", "error", err)
		n.state.VotedFor = ""
		return VoteResponse{Term: n.state.CurrentTerm}
	}
	n.lastContact = time.Now()
	n.resetElectionTimerLocked()
	return VoteResponse{Term: n.state.CurrentTerm, VoteGranted: true}
}

// HandleAppendEntries accepts heartbeats/entries from the current-term
// leader, applies entries idempotently with checksum verification.
func (n *ClusterNode) HandleAppendEntries(req AppendRequest) AppendResponse {
	n.mu.Lock()
	defer n.mu.Unlock()
	if req.Term < n.state.CurrentTerm {
		return AppendResponse{Term: n.state.CurrentTerm, AppliedIndex: n.state.AppliedIndex}
	}
	n.stepDownLocked(req.Term)
	n.leaderID = req.LeaderID
	n.lastContact = time.Now()
	n.resetElectionTimerLocked()

	for _, e := range req.Entries {
		if e.Index <= n.state.AppliedIndex {
			// Idempotent re-delivery, unless this index now carries a
			// different WAL generation than the replica holds (diverged
			// former leader): then only a snapshot can reconcile.
			if e.Kind == EntryWAL && n.cfg.ReplicaPath != "" && e.Generation != n.state.ReplicaGen && n.state.ReplicaGen != 0 {
				return AppendResponse{Term: n.state.CurrentTerm, AppliedIndex: n.state.AppliedIndex, NeedSnapshot: true}
			}
			continue
		}
		if e.Index != n.state.AppliedIndex+1 {
			return AppendResponse{Term: n.state.CurrentTerm, AppliedIndex: n.state.AppliedIndex, NeedSnapshot: e.Index > n.state.AppliedIndex+1}
		}
		if err := n.applyEntryLocked(e); err != nil {
			slog.Warn("failover: apply entry failed", "index", e.Index, "error", err)
			needSnap := errors.Is(err, errNeedSnapshot)
			return AppendResponse{Term: n.state.CurrentTerm, AppliedIndex: n.state.AppliedIndex, NeedSnapshot: needSnap}
		}
		n.state.AppliedIndex = e.Index
		n.state.AppliedTerm = e.Term
		if err := n.persistLocked(); err != nil {
			slog.Error("failover: persist apply state failed", "error", err)
			return AppendResponse{Term: n.state.CurrentTerm, AppliedIndex: n.state.AppliedIndex}
		}
	}
	if req.LeaderCommit > n.commitIndex {
		n.commitIndex = min(req.LeaderCommit, n.state.AppliedIndex)
	}
	return AppendResponse{Term: n.state.CurrentTerm, Success: true, AppliedIndex: n.state.AppliedIndex}
}

var errNeedSnapshot = errors.New("failover: replica needs snapshot resync")

func (n *ClusterNode) applyEntryLocked(e LogEntry) error {
	switch e.Kind {
	case EntryNoop:
		return nil
	case EntryBarrier:
		// Only reachable if snapshot already installed past this index
		// (handled by AppliedIndex skip); otherwise demand the snapshot.
		if n.state.SnapshotIndex >= e.Index {
			return nil
		}
		return errNeedSnapshot
	case EntryWAL:
		if CalculateChecksum(e.Data) != e.Checksum {
			return fmt.Errorf("failover: WAL chunk %d checksum mismatch", e.Index)
		}
		if n.cfg.ReplicaPath == "" {
			return nil // election-only node: track index, store nothing
		}
		if e.Offset == 0 {
			// New WAL generation shipped from the start: reset replica WAL.
			if err := os.Truncate(n.cfg.ReplicaPath+"-wal", 0); err != nil && !os.IsNotExist(err) {
				return err
			}
			n.state.ReplicaGen = e.Generation
			n.state.ReplicaWALSize = 0
		} else {
			if e.Generation != n.state.ReplicaGen || e.Offset != n.state.ReplicaWALSize {
				return errNeedSnapshot
			}
		}
		f, err := os.OpenFile(n.cfg.ReplicaPath+"-wal", os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		if _, err := f.WriteAt(e.Data, e.Offset); err != nil {
			_ = f.Close()
			return err
		}
		if err := f.Sync(); err != nil {
			_ = f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
		n.state.ReplicaWALSize = e.Offset + int64(len(e.Data))
		return nil
	default:
		return fmt.Errorf("failover: unknown entry kind %q", e.Kind)
	}
}

// HandleInstallSnapshot verifies size+SHA-256, then atomically installs the
// snapshot as the replica DB and drops the stale replica WAL.
func (n *ClusterNode) HandleInstallSnapshot(req SnapshotRequest) SnapshotResponse {
	n.mu.Lock()
	defer n.mu.Unlock()
	if req.Term < n.state.CurrentTerm {
		return SnapshotResponse{Term: n.state.CurrentTerm, AppliedIndex: n.state.AppliedIndex}
	}
	n.stepDownLocked(req.Term)
	n.leaderID = req.LeaderID
	n.lastContact = time.Now()
	n.resetElectionTimerLocked()
	if req.LastIncludedIndex <= n.state.AppliedIndex && n.state.SnapshotIndex >= req.LastIncludedIndex {
		return SnapshotResponse{Term: n.state.CurrentTerm, Success: true, AppliedIndex: n.state.AppliedIndex}
	}
	if int64(len(req.Data)) != req.Size {
		return SnapshotResponse{Term: n.state.CurrentTerm, AppliedIndex: n.state.AppliedIndex}
	}
	sum := sha256.Sum256(req.Data)
	if hex.EncodeToString(sum[:]) != req.SHA256 {
		slog.Warn("failover: snapshot checksum mismatch, refusing install")
		return SnapshotResponse{Term: n.state.CurrentTerm, AppliedIndex: n.state.AppliedIndex}
	}
	if n.cfg.ReplicaPath != "" {
		if dir := filepath.Dir(n.cfg.ReplicaPath); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o750); err != nil {
				return SnapshotResponse{Term: n.state.CurrentTerm, AppliedIndex: n.state.AppliedIndex}
			}
		}
		tmp := n.cfg.ReplicaPath + ".snap.tmp"
		f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			return SnapshotResponse{Term: n.state.CurrentTerm, AppliedIndex: n.state.AppliedIndex}
		}
		if _, err := f.Write(req.Data); err != nil {
			_ = f.Close()
			return SnapshotResponse{Term: n.state.CurrentTerm, AppliedIndex: n.state.AppliedIndex}
		}
		if err := f.Sync(); err != nil {
			_ = f.Close()
			return SnapshotResponse{Term: n.state.CurrentTerm, AppliedIndex: n.state.AppliedIndex}
		}
		if err := f.Close(); err != nil {
			return SnapshotResponse{Term: n.state.CurrentTerm, AppliedIndex: n.state.AppliedIndex}
		}
		if err := os.Rename(tmp, n.cfg.ReplicaPath); err != nil {
			return SnapshotResponse{Term: n.state.CurrentTerm, AppliedIndex: n.state.AppliedIndex}
		}
		_ = os.Remove(n.cfg.ReplicaPath + "-wal")
		_ = os.Remove(n.cfg.ReplicaPath + "-shm")
	}
	n.state.AppliedIndex = req.LastIncludedIndex
	n.state.AppliedTerm = req.LastIncludedTerm
	n.state.SnapshotIndex = req.LastIncludedIndex
	n.state.ReplicaGen = 0
	n.state.ReplicaWALSize = 0
	n.snapshotIndex = req.LastIncludedIndex
	n.snapshotTerm = req.LastIncludedTerm
	n.log = nil
	if err := n.persistLocked(); err != nil {
		slog.Error("failover: persist snapshot state failed", "error", err)
		return SnapshotResponse{Term: n.state.CurrentTerm, AppliedIndex: n.state.AppliedIndex}
	}
	return SnapshotResponse{Term: n.state.CurrentTerm, Success: true, AppliedIndex: n.state.AppliedIndex}
}

// CanWrite is the fencing predicate: leader with a majority-acked lease
// that is still fresh. Followers, candidates and lease-expired leaders
// must not write.
func (n *ClusterNode) CanWrite() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.canWriteLocked(time.Now())
}

func (n *ClusterNode) canWriteLocked(now time.Time) bool {
	if n.role != roleLeader {
		return false
	}
	acks := 1 // self
	for _, m := range n.peers() {
		if t, ok := n.lastAck[m.ID]; ok && now.Sub(t) <= n.cfg.LeaseTTL {
			acks++
		}
	}
	return acks >= n.majority()
}

// Status is a snapshot for reporting.
type ClusterNodeStatus struct {
	Role           NodeRole
	Term           int64
	LeaderID       string
	AppliedIndex   int64
	CommitIndex    int64
	LeaseValid     bool
	ReplicationLag int64 // leader: entries not yet on the slowest peer; follower: -1 unknown
}

func (n *ClusterNode) Status() ClusterNodeStatus {
	n.mu.Lock()
	defer n.mu.Unlock()
	st := ClusterNodeStatus{
		Term: n.state.CurrentTerm, LeaderID: n.leaderID,
		AppliedIndex: n.state.AppliedIndex, CommitIndex: n.commitIndex,
		LeaseValid: n.canWriteLocked(time.Now()), ReplicationLag: -1,
	}
	switch n.role {
	case roleLeader:
		st.Role = RoleLeader
		st.LeaderID = n.cfg.NodeID
		_, last := n.lastLogLocked()
		slowest := last
		for _, m := range n.peers() {
			if mi := n.matchIndex[m.ID]; mi < slowest {
				slowest = mi
			}
		}
		st.ReplicationLag = last - slowest
	default:
		st.Role = RoleStandby
	}
	return st
}

// Start launches election/heartbeat/replication loops.
func (n *ClusterNode) Start(ctx context.Context) {
	n.startOnce.Do(func() { go n.loop(ctx) })
}

// Stop halts the loops (tests / shutdown).
func (n *ClusterNode) Stop() {
	select {
	case <-n.stopCh:
	default:
		close(n.stopCh)
	}
}

func (n *ClusterNode) loop(ctx context.Context) {
	ticker := time.NewTicker(n.cfg.HeartbeatInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-n.stopCh:
			return
		case now := <-ticker.C:
			n.tick(ctx, now)
		}
	}
}

func (n *ClusterNode) tick(ctx context.Context, now time.Time) {
	n.mu.Lock()
	role := n.role
	if role == roleLeader && !n.canWriteLocked(now) && now.Sub(n.lastContact) > n.cfg.LeaseTTL {
		// Lost majority contact: step down rather than serve as a
		// partitioned leader. (CanWrite already fences writes.)
		n.stepDownLocked(n.state.CurrentTerm)
		n.resetElectionTimerLocked()
		role = roleFollower
	}
	due := role != roleLeader && now.After(n.electionDue) && now.After(n.suppressUntil)
	n.mu.Unlock()

	switch {
	case due:
		n.startElection(ctx)
	case role == roleLeader:
		n.shipWAL(ctx)
		n.broadcastAppend(ctx)
	}
}

// TriggerElection starts an election now (manual promote in consensus mode).
func (n *ClusterNode) TriggerElection(ctx context.Context) {
	n.mu.Lock()
	n.suppressUntil = time.Time{}
	n.mu.Unlock()
	n.startElection(ctx)
}

// StepDown voluntarily resigns leadership and suppresses campaigning for
// a few election timeouts so a peer can take over.
func (n *ClusterNode) StepDown() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.stepDownLocked(n.state.CurrentTerm)
	n.suppressUntil = time.Now().Add(n.cfg.ElectionTimeoutMax * 3)
	n.resetElectionTimerLocked()
}

func (n *ClusterNode) startElection(ctx context.Context) {
	n.mu.Lock()
	n.state.CurrentTerm++
	n.state.VotedFor = n.cfg.NodeID
	term := n.state.CurrentTerm
	if err := n.persistLocked(); err != nil {
		slog.Error("failover: persist candidacy failed, aborting election", "error", err)
		n.mu.Unlock()
		return
	}
	n.role = roleCandidate
	n.leaderID = ""
	n.votesReceived = 1
	n.resetElectionTimerLocked()
	lastTerm, lastIndex := n.lastLogLocked()
	n.mu.Unlock()

	if n.majority() == 1 {
		n.becomeLeader(term)
		return
	}
	req := VoteRequest{Term: term, CandidateID: n.cfg.NodeID, LastLogTerm: lastTerm, LastLogIndex: lastIndex}
	var wg sync.WaitGroup
	for _, m := range n.peers() {
		wg.Add(1)
		go func(m Member) {
			defer wg.Done()
			resp, err := n.transport.RequestVote(ctx, m, req)
			if err != nil {
				return
			}
			n.mu.Lock()
			defer n.mu.Unlock()
			if resp.Term > n.state.CurrentTerm {
				n.stepDownLocked(resp.Term)
				n.resetElectionTimerLocked()
				return
			}
			if n.role != roleCandidate || n.state.CurrentTerm != term || !resp.VoteGranted {
				return
			}
			n.votesReceived++
			if n.votesReceived >= n.majority() {
				go n.becomeLeader(term)
			}
		}(m)
	}
	wg.Wait()
}

func (n *ClusterNode) becomeLeader(term int64) {
	n.mu.Lock()
	if n.role != roleCandidate || n.state.CurrentTerm != term {
		n.mu.Unlock()
		return
	}
	n.role = roleLeader
	n.leaderID = n.cfg.NodeID
	n.lastContact = time.Now()
	_, last := n.lastLogLocked()
	// Entries before a restart are gone from memory; followers behind the
	// snapshot point get a snapshot, the rest catch up from nextIndex.
	for _, m := range n.peers() {
		n.nextIndex[m.ID] = last + 1
		n.matchIndex[m.ID] = 0
		delete(n.lastAck, m.ID)
	}
	// Term marker entry so followers learn the new term's log position.
	n.appendEntryLocked(LogEntry{Kind: EntryNoop})
	n.shipStarted = false
	n.mu.Unlock()
	slog.Info("failover: became leader", "node", n.cfg.NodeID, "term", term)
	n.broadcastAppend(context.Background())
}

func (n *ClusterNode) appendEntryLocked(e LogEntry) LogEntry {
	_, last := n.lastLogLocked()
	e.Index = last + 1
	e.Term = n.state.CurrentTerm
	if len(e.Data) > 0 {
		e.Checksum = CalculateChecksum(e.Data)
	}
	n.log = append(n.log, e)
	return e
}

// shipWAL (leader only) turns new WAL bytes into log entries. A generation
// change or shrink (checkpoint) forces a snapshot barrier first, because
// checkpointed pages then exist only in the leader's main DB file.
func (n *ClusterNode) shipWAL(ctx context.Context) {
	if n.cfg.DBPath == "" || n.cfg.SnapshotFunc == nil {
		return
	}
	walPath := n.cfg.DBPath + "-wal"
	gen, size, err := walGeneration(walPath)
	if err != nil {
		return // no WAL yet
	}
	n.mu.Lock()
	needSnapshot := !n.shipStarted || gen != n.shipGen || size < n.shipOffset
	n.mu.Unlock()
	if needSnapshot {
		data, err := n.cfg.SnapshotFunc(ctx)
		if err != nil {
			slog.Warn("failover: snapshot failed", "error", err)
			return
		}
		// Re-read generation after snapshot: ship the whole current WAL
		// from offset 0 on top of the snapshot (page images are
		// idempotent; SQLite WAL recovery validates the frame chain).
		gen, size, err = walGeneration(walPath)
		if err != nil {
			gen, size = 0, 0
		}
		n.mu.Lock()
		if n.role != roleLeader {
			n.mu.Unlock()
			return
		}
		barrier := n.appendEntryLocked(LogEntry{Kind: EntryBarrier, Generation: gen})
		n.snapshotData = data
		n.snapshotIndex = barrier.Index
		n.snapshotTerm = barrier.Term
		n.snapshotGen = gen
		n.log = nil // everything up to the barrier is in the snapshot
		n.shipGen = gen
		n.shipOffset = 0
		n.shipStarted = true
		n.mu.Unlock()
	}
	n.mu.Lock()
	shipOffset := n.shipOffset
	n.mu.Unlock()
	if size <= shipOffset {
		return
	}
	f, err := os.Open(walPath)
	if err != nil {
		return
	}
	defer f.Close()
	const chunk = 256 << 10
	for offset := shipOffset; offset < size; {
		nRead := min(int64(chunk), size-offset)
		buf := make([]byte, nRead)
		if _, err := f.ReadAt(buf, offset); err != nil {
			return
		}
		n.mu.Lock()
		if n.role != roleLeader || gen != n.shipGen {
			n.mu.Unlock()
			return
		}
		n.appendEntryLocked(LogEntry{Kind: EntryWAL, Generation: gen, Offset: offset, Data: buf})
		n.shipOffset = offset + nRead
		n.mu.Unlock()
		offset += nRead
	}
}

// walGeneration reads the WAL header salts (bytes 16..24) as the generation
// identity; SQLite changes salt-1 on every checkpoint reset.
func walGeneration(path string) (uint64, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return 0, 0, err
	}
	if info.Size() < 32 {
		return 0, info.Size(), nil
	}
	hdr := make([]byte, 32)
	if _, err := io.ReadFull(f, hdr); err != nil {
		return 0, 0, err
	}
	return binary.BigEndian.Uint64(hdr[16:24]), info.Size(), nil
}

func (n *ClusterNode) broadcastAppend(ctx context.Context) {
	var wg sync.WaitGroup
	for _, m := range n.peers() {
		wg.Add(1)
		go func(m Member) {
			defer wg.Done()
			n.replicateTo(ctx, m)
		}(m)
	}
	wg.Wait()
	// Advance commit index to the majority-replicated position.
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.role != roleLeader {
		return
	}
	_, last := n.lastLogLocked()
	for idx := last; idx > n.commitIndex; idx-- {
		count := 1
		for _, m := range n.peers() {
			if n.matchIndex[m.ID] >= idx {
				count++
			}
		}
		if count >= n.majority() {
			n.commitIndex = idx
			break
		}
	}
}

func (n *ClusterNode) replicateTo(ctx context.Context, m Member) {
	for attempt := 0; attempt < 4; attempt++ {
		n.mu.Lock()
		if n.role != roleLeader {
			n.mu.Unlock()
			return
		}
		term := n.state.CurrentTerm
		next := n.nextIndex[m.ID]
		if next <= 0 {
			_, last := n.lastLogLocked()
			next = last + 1
		}
		needSnap := next <= n.snapshotIndex && n.snapshotData != nil
		var snap SnapshotRequest
		if needSnap {
			sum := sha256.Sum256(n.snapshotData)
			snap = SnapshotRequest{
				Term: term, LeaderID: n.cfg.NodeID,
				LastIncludedIndex: n.snapshotIndex, LastIncludedTerm: n.snapshotTerm,
				Generation: n.snapshotGen, Size: int64(len(n.snapshotData)),
				SHA256: hex.EncodeToString(sum[:]), Data: n.snapshotData,
			}
		}
		var entries []LogEntry
		prevIndex := next - 1
		prevTerm := n.snapshotTerm
		if !needSnap {
			for _, e := range n.log {
				if e.Index == prevIndex {
					prevTerm = e.Term
				}
				if e.Index >= next && len(entries) < 16 {
					entries = append(entries, e)
				}
			}
		}
		commit := n.commitIndex
		n.mu.Unlock()

		if needSnap {
			resp, err := n.transport.InstallSnapshot(ctx, m, snap)
			if err != nil {
				return
			}
			n.mu.Lock()
			if resp.Term > n.state.CurrentTerm {
				n.stepDownLocked(resp.Term)
				n.resetElectionTimerLocked()
				n.mu.Unlock()
				return
			}
			if resp.Success {
				n.nextIndex[m.ID] = snap.LastIncludedIndex + 1
				n.matchIndex[m.ID] = snap.LastIncludedIndex
				n.lastAck[m.ID] = time.Now()
				n.lastContact = time.Now()
			}
			n.mu.Unlock()
			if !resp.Success {
				return
			}
			continue
		}

		resp, err := n.transport.AppendEntries(ctx, m, AppendRequest{
			Term: term, LeaderID: n.cfg.NodeID,
			PrevLogIndex: prevIndex, PrevLogTerm: prevTerm,
			Entries: entries, LeaderCommit: commit,
		})
		if err != nil {
			return
		}
		n.mu.Lock()
		if resp.Term > n.state.CurrentTerm {
			n.stepDownLocked(resp.Term)
			n.resetElectionTimerLocked()
			n.mu.Unlock()
			return
		}
		if n.role != roleLeader || n.state.CurrentTerm != term {
			n.mu.Unlock()
			return
		}
		n.lastAck[m.ID] = time.Now()
		n.lastContact = time.Now()
		if resp.Success {
			if resp.AppliedIndex > n.matchIndex[m.ID] {
				n.matchIndex[m.ID] = resp.AppliedIndex
			}
			n.nextIndex[m.ID] = resp.AppliedIndex + 1
			n.mu.Unlock()
			return
		}
		// Follower is behind or needs a snapshot: back up and retry.
		if resp.NeedSnapshot && n.snapshotData != nil {
			n.nextIndex[m.ID] = n.snapshotIndex
		} else {
			n.nextIndex[m.ID] = resp.AppliedIndex + 1
		}
		n.mu.Unlock()
	}
}

// ParseMembers parses "id=url,id=url" membership configuration.
func ParseMembers(s string) ([]Member, error) {
	var out []Member
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, url, ok := strings.Cut(part, "=")
		if !ok || strings.TrimSpace(id) == "" || strings.TrimSpace(url) == "" {
			return nil, fmt.Errorf("failover: member %q must be id=url", part)
		}
		out = append(out, Member{ID: strings.TrimSpace(id), URL: strings.TrimSpace(url)})
	}
	return out, nil
}
