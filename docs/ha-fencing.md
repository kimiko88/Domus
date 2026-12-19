# High availability: fencing, VIP and replication

> Consensus mode (majority election, leader lease, snapshot+WAL
> replication, keepalived VIP) is documented in `ha-consensus.md`. This
> file describes the legacy shared-storage lease mode.

Domus HA in lease mode provides peer heartbeat, a shared-storage leadership
lease and fencing epochs. When HA is configured, mutating API requests are
rejected with `503 HA_STANDBY_FENCED` unless the node holds a live lease;
reads, heartbeat and explicit promotion remain available.

Not provided by Domus itself:

- **VIP / floating IP**: use keepalived, a load balancer, or DNS failover
  operated outside Domus. Point it at the lease holder only.
- **Database replication / consensus**: Domus does not replicate SQLite or
  run Raft. The lease file must be on shared storage visible to both nodes;
  the database itself needs an external replicated filesystem or a single
  shared volume with its own fencing. Running two writers on independent
  database copies will diverge even with lease fencing.
- **Automatic promotion**: promotion is explicit (`POST
  /api/v1/system/failover/promote`) after the lease is free/expired, so a
  partitioned standby cannot crown itself.

Operational rule: exactly one node holds the lease and accepts writes; the
other is read-only at the API layer until promoted.
