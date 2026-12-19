# keepalived VIP for Domus HA

External integration only: Domus itself never binds the VIP and runs
unprivileged. See `docs/ha-consensus.md` for the full deploy order and
`keepalived.conf.example` for the per-node config. Verify before starting
keepalived that exactly one node returns 200 on `/health/leader`.
