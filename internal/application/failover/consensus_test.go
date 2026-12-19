package failover

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// inProcessTransport delivers RPCs directly between ClusterNodes, with a
// partition matrix for split-brain tests.
type inProcessTransport struct {
	mu      sync.Mutex
	nodes   map[string]*ClusterNode
	blocked map[[2]string]bool // {from,to}
	from    string
}

func (t *inProcessTransport) block(a, b string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.blocked[[2]string{a, b}] = true
	t.blocked[[2]string{b, a}] = true
}

func (t *inProcessTransport) peer(m Member) (*ClusterNode, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.blocked[[2]string{t.from, m.ID}] {
		return nil, errors.New("partitioned")
	}
	n := t.nodes[m.ID]
	if n == nil {
		return nil, errors.New("unknown peer")
	}
	return n, nil
}

func (t *inProcessTransport) RequestVote(_ context.Context, m Member, req VoteRequest) (VoteResponse, error) {
	n, err := t.peer(m)
	if err != nil {
		return VoteResponse{}, err
	}
	return n.HandleRequestVote(req), nil
}

func (t *inProcessTransport) AppendEntries(_ context.Context, m Member, req AppendRequest) (AppendResponse, error) {
	n, err := t.peer(m)
	if err != nil {
		return AppendResponse{}, err
	}
	return n.HandleAppendEntries(req), nil
}

func (t *inProcessTransport) InstallSnapshot(_ context.Context, m Member, req SnapshotRequest) (SnapshotResponse, error) {
	n, err := t.peer(m)
	if err != nil {
		return SnapshotResponse{}, err
	}
	return n.HandleInstallSnapshot(req), nil
}

func testCluster(t *testing.T, mutate func(id string, cfg *ClusterConfig)) (map[string]*ClusterNode, *inProcessTransport) {
	t.Helper()
	ids := []string{"n1", "n2", "n3"}
	members := []Member{{ID: "n1", URL: "inproc://n1"}, {ID: "n2", URL: "inproc://n2"}, {ID: "n3", URL: "inproc://n3"}}
	shared := &inProcessTransport{nodes: map[string]*ClusterNode{}, blocked: map[[2]string]bool{}}
	nodes := map[string]*ClusterNode{}
	for _, id := range ids {
		cfg := ClusterConfig{
			NodeID: id, Members: members, Token: "test-token",
			StatePath:          filepath.Join(t.TempDir(), id+"-state.json"),
			ElectionTimeoutMin: 300 * time.Millisecond,
			ElectionTimeoutMax: 600 * time.Millisecond,
			HeartbeatInterval:  25 * time.Millisecond,
			LeaseTTL:           200 * time.Millisecond,
			Transport:          &inProcessTransport{nodes: shared.nodes, blocked: shared.blocked, from: id},
		}
		// Share the partition matrix: point every transport at the same map
		// via the shared struct's fields (maps are reference types, but
		// block() mutates through shared; keep one mutex by using shared
		// itself with per-node from via wrapper below).
		cfg.Transport = &fromTransport{shared: shared, from: id}
		if mutate != nil {
			mutate(id, &cfg)
		}
		node, err := NewClusterNode(cfg)
		if err != nil {
			t.Fatal(err)
		}
		nodes[id] = node
		shared.nodes[id] = node
	}
	for _, n := range nodes {
		n.Start(context.Background())
		t.Cleanup(n.Stop)
	}
	return nodes, shared
}

type fromTransport struct {
	shared *inProcessTransport
	from   string
}

func (f *fromTransport) peer(m Member) (*ClusterNode, error) {
	f.shared.mu.Lock()
	defer f.shared.mu.Unlock()
	if f.shared.blocked[[2]string{f.from, m.ID}] {
		return nil, errors.New("partitioned")
	}
	return f.shared.nodes[m.ID], nil
}
func (f *fromTransport) RequestVote(_ context.Context, m Member, req VoteRequest) (VoteResponse, error) {
	n, err := f.peer(m)
	if err != nil {
		return VoteResponse{}, err
	}
	return n.HandleRequestVote(req), nil
}
func (f *fromTransport) AppendEntries(_ context.Context, m Member, req AppendRequest) (AppendResponse, error) {
	n, err := f.peer(m)
	if err != nil {
		return AppendResponse{}, err
	}
	return n.HandleAppendEntries(req), nil
}
func (f *fromTransport) InstallSnapshot(_ context.Context, m Member, req SnapshotRequest) (SnapshotResponse, error) {
	n, err := f.peer(m)
	if err != nil {
		return SnapshotResponse{}, err
	}
	return n.HandleInstallSnapshot(req), nil
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", what)
}

func leaderOf(nodes map[string]*ClusterNode) (string, *ClusterNode) {
	for id, n := range nodes {
		if n.CanWrite() {
			return id, n
		}
	}
	return "", nil
}

func TestConsensus_ElectsSingleLeaderWithLease(t *testing.T) {
	nodes, _ := testCluster(t, nil)
	waitFor(t, "a leader with valid lease", func() bool {
		id, _ := leaderOf(nodes)
		return id != ""
	})
	writers := 0
	for _, n := range nodes {
		if n.CanWrite() {
			writers++
		}
	}
	if writers != 1 {
		t.Fatalf("exactly one node may write, got %d", writers)
	}
}

func TestConsensus_SplitBrainMinorityCannotWrite(t *testing.T) {
	nodes, shared := testCluster(t, nil)
	waitFor(t, "initial leader", func() bool { id, _ := leaderOf(nodes); return id != "" })
	leaderID, leader := leaderOf(nodes)
	oldTerm := leader.Status().Term

	// Isolate the leader: minority of 1 vs majority of 2.
	for id := range nodes {
		if id != leaderID {
			shared.block(leaderID, id)
		}
	}
	// Majority side must elect a new leader at a higher term; the isolated
	// leader's lease must expire and fence its writes. Poll throughout:
	// never two writers at once.
	deadline := time.Now().Add(5 * time.Second)
	newLeader := ""
	for time.Now().Before(deadline) {
		writers := 0
		for id, n := range nodes {
			if n.CanWrite() {
				writers++
				if id != leaderID {
					newLeader = id
				}
			}
		}
		if writers > 1 {
			t.Fatal("split-brain: two nodes could write simultaneously")
		}
		if newLeader != "" && !leader.CanWrite() {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if newLeader == "" {
		t.Fatal("majority partition did not elect a new leader")
	}
	if leader.CanWrite() {
		t.Fatal("isolated former leader still able to write after lease expiry")
	}
	if nodes[newLeader].Status().Term <= oldTerm {
		t.Fatalf("new leader term %d must exceed old %d", nodes[newLeader].Status().Term, oldTerm)
	}
}

func TestConsensus_VotePersistedAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	cfg := ClusterConfig{
		NodeID: "n1", Token: "tok", StatePath: filepath.Join(dir, "state.json"),
		Members: []Member{{ID: "n1", URL: "x"}, {ID: "n2", URL: "y"}, {ID: "n3", URL: "z"}},
	}
	n, err := NewClusterNode(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if resp := n.HandleRequestVote(VoteRequest{Term: 5, CandidateID: "n2"}); !resp.VoteGranted {
		t.Fatal("first vote in term 5 must be granted")
	}
	// Restart: same state file, a different candidate in the same term
	// must be refused (one vote per term, persisted).
	n2, err := NewClusterNode(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if resp := n2.HandleRequestVote(VoteRequest{Term: 5, CandidateID: "n3"}); resp.VoteGranted {
		t.Fatal("second candidate in same term must not get a vote after restart")
	}
	if resp := n2.HandleRequestVote(VoteRequest{Term: 4, CandidateID: "n3"}); resp.VoteGranted {
		t.Fatal("stale term must not get a vote")
	}
}

func TestConsensus_StaleCandidateRefused(t *testing.T) {
	dir := t.TempDir()
	cfg := ClusterConfig{
		NodeID: "n1", Token: "tok", StatePath: filepath.Join(dir, "state.json"),
		Members: []Member{{ID: "n1", URL: "x"}, {ID: "n2", URL: "y"}, {ID: "n3", URL: "z"}},
	}
	n, err := NewClusterNode(cfg)
	if err != nil {
		t.Fatal(err)
	}
	n.state.AppliedIndex = 10
	n.state.AppliedTerm = 3
	if resp := n.HandleRequestVote(VoteRequest{Term: 4, CandidateID: "n2", LastLogTerm: 3, LastLogIndex: 5}); resp.VoteGranted {
		t.Fatal("candidate with staler log must be refused")
	}
	if resp := n.HandleRequestVote(VoteRequest{Term: 4, CandidateID: "n2", LastLogTerm: 3, LastLogIndex: 10}); !resp.VoteGranted {
		t.Fatal("equally up-to-date candidate must be granted")
	}
}

func walFile(t *testing.T, path string, salt uint64, payload string) []byte {
	t.Helper()
	hdr := make([]byte, 32)
	binary.BigEndian.PutUint64(hdr[16:24], salt)
	data := append(hdr, []byte(payload)...)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return data
}

func TestConsensus_ReplicationSnapshotPlusWALCatchUp(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "leader.db")
	snapshot := []byte("SNAPSHOT-V1")
	var mu sync.Mutex
	nodes, _ := testCluster(t, func(id string, cfg *ClusterConfig) {
		cfg.ReplicaPath = filepath.Join(dir, id+"-replica.db")
		cfg.DBPath = dbPath
		cfg.SnapshotFunc = func(context.Context) ([]byte, error) {
			mu.Lock()
			defer mu.Unlock()
			return append([]byte(nil), snapshot...), nil
		}
	})
	wal := walFile(t, dbPath+"-wal", 111, "frame-one")
	waitFor(t, "leader", func() bool { id, _ := leaderOf(nodes); return id != "" })
	leaderID, _ := leaderOf(nodes)

	// Followers catch up: replica DB = snapshot, replica WAL = leader WAL.
	for id := range nodes {
		if id == leaderID {
			continue
		}
		replica := filepath.Join(dir, id+"-replica.db")
		waitFor(t, "follower "+id+" catch-up", func() bool {
			db, err1 := os.ReadFile(replica)
			w, err2 := os.ReadFile(replica + "-wal")
			return err1 == nil && err2 == nil && string(db) == "SNAPSHOT-V1" && string(w) == string(wal)
		})
	}

	// Append WAL bytes: shipped incrementally.
	f, _ := os.OpenFile(dbPath+"-wal", os.O_APPEND|os.O_WRONLY, 0o600)
	_, _ = f.WriteString("-frame-two")
	_ = f.Close()
	want, _ := os.ReadFile(dbPath + "-wal")
	for id := range nodes {
		if id == leaderID {
			continue
		}
		replica := filepath.Join(dir, id+"-replica.db")
		waitFor(t, "follower "+id+" incremental WAL", func() bool {
			w, err := os.ReadFile(replica + "-wal")
			return err == nil && string(w) == string(want)
		})
	}

	// Checkpoint simulation: WAL generation changes and shrinks. Leader
	// must snapshot again; followers resync to the new snapshot+WAL.
	mu.Lock()
	snapshot = []byte("SNAPSHOT-V2")
	mu.Unlock()
	wal2 := walFile(t, dbPath+"-wal", 222, "fresh")
	for id := range nodes {
		if id == leaderID {
			continue
		}
		replica := filepath.Join(dir, id+"-replica.db")
		waitFor(t, "follower "+id+" resync after checkpoint", func() bool {
			db, err1 := os.ReadFile(replica)
			w, err2 := os.ReadFile(replica + "-wal")
			return err1 == nil && err2 == nil && string(db) == "SNAPSHOT-V2" && string(w) == string(wal2)
		})
	}
}

func TestConsensus_ApplyChecksumAndIdempotence(t *testing.T) {
	dir := t.TempDir()
	cfg := ClusterConfig{
		NodeID: "n1", Token: "tok", StatePath: filepath.Join(dir, "state.json"),
		ReplicaPath: filepath.Join(dir, "replica.db"),
		Members:     []Member{{ID: "n1", URL: "x"}, {ID: "n2", URL: "y"}, {ID: "n3", URL: "z"}},
	}
	n, err := NewClusterNode(cfg)
	if err != nil {
		t.Fatal(err)
	}
	good := LogEntry{Index: 1, Term: 1, Kind: EntryWAL, Generation: 7, Offset: 0, Data: []byte("abc")}
	good.Checksum = CalculateChecksum(good.Data)
	bad := good
	bad.Checksum = CalculateChecksum([]byte("tampered"))
	resp := n.HandleAppendEntries(AppendRequest{Term: 1, LeaderID: "n2", Entries: []LogEntry{bad}})
	if resp.Success || n.state.AppliedIndex != 0 {
		t.Fatal("checksum-mismatched chunk must be rejected without applying")
	}
	resp = n.HandleAppendEntries(AppendRequest{Term: 1, LeaderID: "n2", Entries: []LogEntry{good}})
	if !resp.Success || resp.AppliedIndex != 1 {
		t.Fatalf("good chunk must apply: %+v", resp)
	}
	// Re-delivery is a no-op success (idempotent).
	resp = n.HandleAppendEntries(AppendRequest{Term: 1, LeaderID: "n2", Entries: []LogEntry{good}})
	if !resp.Success || resp.AppliedIndex != 1 {
		t.Fatalf("duplicate chunk must be idempotent: %+v", resp)
	}
	// Gap demands snapshot.
	gap := LogEntry{Index: 5, Term: 1, Kind: EntryWAL, Generation: 7, Offset: 3, Data: []byte("x")}
	gap.Checksum = CalculateChecksum(gap.Data)
	resp = n.HandleAppendEntries(AppendRequest{Term: 1, LeaderID: "n2", Entries: []LogEntry{gap}})
	if resp.Success || !resp.NeedSnapshot {
		t.Fatalf("gap must demand snapshot: %+v", resp)
	}
	// Snapshot with wrong checksum refused; correct one installs.
	data := []byte("DB-IMAGE")
	sum := sha256.Sum256(data)
	resp2 := n.HandleInstallSnapshot(SnapshotRequest{Term: 1, LeaderID: "n2", LastIncludedIndex: 5, LastIncludedTerm: 1, Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:]), Data: []byte("DB-IMAGX")})
	if resp2.Success {
		t.Fatal("snapshot checksum mismatch must be refused")
	}
	resp2 = n.HandleInstallSnapshot(SnapshotRequest{Term: 1, LeaderID: "n2", LastIncludedIndex: 5, LastIncludedTerm: 1, Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:]), Data: data})
	if !resp2.Success || resp2.AppliedIndex != 5 {
		t.Fatalf("valid snapshot must install: %+v", resp2)
	}
	got, err := os.ReadFile(cfg.ReplicaPath)
	if err != nil || string(got) != "DB-IMAGE" {
		t.Fatalf("replica DB wrong: %q %v", got, err)
	}
	if _, err := os.Stat(cfg.ReplicaPath + "-wal"); !os.IsNotExist(err) {
		t.Fatal("stale replica WAL must be dropped on snapshot install")
	}
	// Stale-term leader fenced.
	resp = n.HandleAppendEntries(AppendRequest{Term: 0, LeaderID: "n3"})
	if resp.Success {
		t.Fatal("stale-term append must be fenced")
	}
}

func TestService_InvalidClusterConfigFencesWrites(t *testing.T) {
	svc := NewService("n1", RoleStandby, "", nil).WithClusterConfig(ClusterConfig{
		NodeID: "n1", Token: "tok", StatePath: filepath.Join(t.TempDir(), "s.json"),
		Members: []Member{{ID: "n1", URL: "x"}}, // too small
	})
	if svc.CanWrite() {
		t.Fatal("configured-but-invalid HA must fence writes")
	}
	if svc.LeaderHealthy() {
		t.Fatal("invalid HA node must not pass leader health")
	}
	if st := svc.GetStatus(); !st.Enabled || st.Role != RoleStandby {
		t.Fatalf("status must report fenced standby: %+v", st)
	}
	// Unconfigured single-node default unchanged.
	if !NewService("solo", RoleSingleNode, "", nil).CanWrite() {
		t.Fatal("single-node default must keep writing")
	}
}

func TestKeepalivedConfigGeneration(t *testing.T) {
	cfg, err := GenerateKeepalivedConfig(KeepalivedParams{
		VIP: "192.168.1.50/24", Interface: "eth0", RouterID: 51, Priority: 150,
		HealthURL: "http://127.0.0.1:8080/health/leader", AuthPass: "s3cret",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"192.168.1.50/24", "virtual_router_id 51", "chk_domus_leader", "/health/leader", "state BACKUP"} {
		found := false
		for _, line := range []string{cfg} {
			if strings.Contains(line, want) {
				found = true
			}
		}
		if !found {
			t.Fatalf("config missing %q:\n%s", want, cfg)
		}
	}
	for _, bad := range []KeepalivedParams{
		{VIP: "999.0.0.1", Interface: "eth0", RouterID: 51, Priority: 100, HealthURL: "http://x/health/leader"},
		{VIP: "10.0.0.5", Interface: "eth0; rm -rf /", RouterID: 51, Priority: 100, HealthURL: "http://x/health/leader"},
		{VIP: "10.0.0.5", Interface: "eth0", RouterID: 999, Priority: 100, HealthURL: "http://x/health/leader"},
		{VIP: "10.0.0.5", Interface: "eth0", RouterID: 51, Priority: 100, HealthURL: "http://x/;evil"},
	} {
		if _, err := GenerateKeepalivedConfig(bad); err == nil {
			t.Fatalf("invalid params must be rejected: %+v", bad)
		}
	}
}
