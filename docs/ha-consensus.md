# HA consensus, replication and VIP

Domus HA has three modes, selected by environment. Unconfigured is the
default and is unchanged single-node operation.

| Mode | Configuration | Guarantees |
|---|---|---|
| Single-node (default) | none | Writes always allowed; status `disabled` |
| Lease (legacy) | `DOMUS_FAILOVER_PEER_URL`, `DOMUS_FAILOVER_TOKEN`, `DOMUS_FAILOVER_LEASE_PATH` (shared storage) | One lease holder writes; fencing epochs. See `ha-fencing.md` |
| Consensus | `DOMUS_FAILOVER_MEMBERS`, `DOMUS_FAILOVER_NODE_ID`, `DOMUS_FAILOVER_TOKEN` (+ paths below) | Majority election, leader lease, async snapshot+WAL replication, fencing on every mutating API request |

Invalid consensus configuration (bad membership, missing token, lease TTL
not shorter than the election timeout, ...) **fences writes** instead of
silently falling back to single-node: the node reports `standby`/`degraded`
with the reason in `GET /api/v1/system/failover/status`.

## Consensus mode

```sh
DOMUS_FAILOVER_NODE_ID=hub-a
DOMUS_FAILOVER_MEMBERS=hub-a=http://192.168.1.11:8080,hub-b=http://192.168.1.12:8080,hub-c=http://192.168.1.13:8080
DOMUS_FAILOVER_TOKEN=<shared secret, same on every node>
DOMUS_FAILOVER_STATE_PATH=/var/lib/domus/failover-state.json   # local disk
DOMUS_FAILOVER_REPLICA_PATH=/var/lib/domus/replica.db          # local disk
DOMUS_FAILOVER_DB_PATH=/var/lib/domus/domus.db                 # or DOMUS_DATABASE_PATH
```

Membership is static and identical on every node; use an odd count (3
recommended). Quorum is a majority of the *configured* membership.

- **Election**: randomized election timeouts; one persisted vote per term
  (state file is fsynced before a vote is granted, so a restart cannot
  double-vote); a voter refuses candidates whose replicated log is staler
  than its own applied state.
- **Leader lease**: the leader may accept writes only while a majority has
  acked it within the lease TTL. The lease TTL is enforced shorter than
  the minimum election timeout, so a new leader cannot be elected while
  the old lease is still valid. A partitioned minority can neither elect
  nor keep writing; the isolated leader steps down when its lease lapses.
- **Fencing**: every mutating API request checks the lease
  (`503 HA_STANDBY_FENCED` on standbys). Peer RPCs
  (`/api/v1/system/failover/{vote,append,snapshot}`, token-authenticated)
  and explicit promotion remain reachable on a fenced standby.
  `POST /api/v1/system/failover/promote` in consensus mode calls an
  election; the majority decides.

### Replication

The leader ships its SQLite state to standbys asynchronously:

1. **Snapshot**: `VACUUM INTO` image with size + SHA-256 manifest; the
   standby verifies the checksum and installs it atomically as the replica
   DB, dropping any stale replica WAL.
2. **WAL chunks**: subsequent WAL bytes in 256 KiB chunks, each with
   SHA-256, generation (WAL salt) and offset; apply is idempotent
   (re-delivery is a no-op) and gap/checksum/generation mismatches demand
   a fresh snapshot instead of splicing.
3. A checkpoint on the leader (WAL generation change/shrink) forces a new
   snapshot before further chunks, because checkpointed pages then exist
   only in the leader's main DB file.

The replica is a separate file (`DOMUS_FAILOVER_REPLICA_PATH`): a standby
serves reads from its own DB and never opens the replica while applying.
**Promotion to serving DB requires a restart** of the promoted node with
its database path pointed at the replica file (e.g. a systemd
`ExecStartPre`/notify step, or swapping the paths in the unit). Domus does
not hot-swap the serving DB in-process.

Limits, stated plainly:

- Replication is **asynchronous**: RPO is the replication lag. Writes acked
  to clients but not yet shipped can be lost if the leader dies.
- Log entries live in leader memory and are re-derived from the WAL /
  a fresh snapshot after restart; this is not durable Raft log replication.
- Background in-process writers that bypass the HTTP API are not
  individually fenced; fencing is enforced on the API write path and by
  leader step-down. Run automations/schedulers only where the API fence
  applies, or accept that residual on standbys.
- Snapshot transfer is a single RPC (bounded at 640 MiB); very large DBs
  need a chunked transfer that does not exist yet.

## VIP with keepalived (external)

Domus never binds a VIP and needs no privileges. Run keepalived outside
Domus (it needs `CAP_NET_ADMIN`); its track script polls the leader-only
health endpoint, which returns 200 only on the node allowed to write:

```
GET /health/leader   -> 200 {"leader":true} | 503 {"leader":false}
```

Generate the config with `failover.GenerateKeepalivedConfig`, or adapt
`deployments/keepalived/keepalived.conf.example`. All nodes run
`state BACKUP` + `nopreempt`; when the health script fails (lease lost /
standby), the instance faults and the VIP moves to the current leader.
Give each node the same `virtual_router_id`/VIP and a distinct priority
(preferred node highest). On networks without multicast, set
`unicast_peer` to the other node(s).

Deploy order: start Domus on all nodes with identical membership, verify
one leader in `/api/v1/system/failover/status` and `200` on exactly one
`/health/leader`, then start keepalived. Point clients at the VIP.
