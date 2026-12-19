package failover

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

// End-to-end: a real SQLite WAL database on the leader is replicated to
// standbys as snapshot (VACUUM INTO) + WAL chunks; the replica file opens
// as a valid SQLite DB containing the leader's rows, including after a
// checkpoint (WAL generation change) forces a resync.
func TestConsensus_SQLiteReplicaIsOpenable(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "leader.db")
	db, err := sql.Open("sqlite", "file:"+dbPath+"?_journal_mode=WAL&_synchronous=NORMAL")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE t (id INTEGER PRIMARY KEY, v TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO t VALUES (1,'one'),(2,'two')`); err != nil {
		t.Fatal(err)
	}

	snapshot := func(ctx context.Context) ([]byte, error) {
		tmp := filepath.Join(dir, "snap.db")
		_ = os.Remove(tmp)
		if _, err := db.ExecContext(ctx, "VACUUM INTO '"+tmp+"'"); err != nil {
			return nil, err
		}
		return os.ReadFile(tmp)
	}
	nodes, _ := testCluster(t, func(id string, cfg *ClusterConfig) {
		cfg.ReplicaPath = filepath.Join(dir, id+"-replica.db")
		cfg.DBPath = dbPath
		cfg.SnapshotFunc = snapshot
	})
	waitFor(t, "leader", func() bool { id, _ := leaderOf(nodes); return id != "" })
	leaderID, _ := leaderOf(nodes)

	replicaRows := func(id string) (int, error) {
		rdb, err := sql.Open("sqlite", "file:"+filepath.Join(dir, id+"-replica.db")+"?mode=ro")
		if err != nil {
			return 0, err
		}
		defer rdb.Close()
		var n int
		err = rdb.QueryRow(`SELECT COUNT(*) FROM t`).Scan(&n)
		return n, err
	}
	assertFollowers := func(want int) {
		t.Helper()
		for id := range nodes {
			if id == leaderID {
				continue
			}
			waitFor(t, "replica rows", func() bool {
				n, err := replicaRows(id)
				return err == nil && n == want
			})
		}
	}
	assertFollowers(2)

	// More writes land in the WAL and ship incrementally.
	if _, err := db.Exec(`INSERT INTO t VALUES (3,'three')`); err != nil {
		t.Fatal(err)
	}
	assertFollowers(3)

	// Checkpoint truncates/resets the WAL generation; the next write must
	// trigger a snapshot resync, not a corrupt WAL splice.
	var busy, logPages, ckpt int
	if err := db.QueryRow(`PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &logPages, &ckpt); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO t VALUES (4,'four')`); err != nil {
		t.Fatal(err)
	}
	assertFollowers(4)
}
