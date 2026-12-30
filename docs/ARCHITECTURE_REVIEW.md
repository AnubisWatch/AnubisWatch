# Architecture review and roadmap

Reviewed against repository baseline `3fdd5d8` on 2026-11-10. This is a
source and documentation review, not a penetration test, exhaustive bug
hunt, production certification, or a promise that unexamined paths are safe.
Existing tests cited below demonstrate intended scenarios, not universal
correctness. Priorities are proposed engineering priorities, not release
commitments. Re-check this document after changes to the referenced paths.

## System boundaries and ownership

| Area | What exists | Boundary / evidence |
| --- | --- | --- |
| Composition | One Go process assembles storage, auth, schedulers, HTTP, optional gRPC, cluster and telemetry. | `cmd/anubis/server.go` owns wiring, adapters, start and shutdown; this large composition root is a change-coupling hotspot. |
| Domain and configuration | Souls, judgments, journeys, channels, rules, incidents, workspaces and settings. | `internal/core/`; `LoadConfig` applies defaults, overrides and validation. Config files and stored/API-managed resources are distinct inputs. |
| Persistence | In-memory B+Tree of live values, checksummed WAL, checkpoints, workspace indexes and time-series summaries. | `internal/storage/`, [ADR-002](adr/adr-002-storage-engine.md). Memory and restart costs depend on retained data; this is not an on-disk B+Tree that pages an arbitrarily large dataset. |
| Probing | Per-soul runners and checker implementations; bounded concurrency and circuit breakers. Heartbeat is push-driven. | `internal/probe/engine.go`, `cmd/anubis/heartbeat.go`; protocol behavior and permissions differ, particularly ICMP. |
| Alerts | Rule evaluation, incidents, deduplication, routing and channel delivery with retries. | `internal/alert/manager.go`, `dispatchers.go`; external delivery is not a transactional consequence of a stored judgment. |
| Journeys | Stateful multi-step executions with extraction and assertions, stored as journey runs. | `internal/journey/executor.go`; scheduled runs reach the alert rules through `internal/journey/alerting.go`. |
| Interfaces | REST/OpenAPI, WebSocket, optional gRPC, MCP, dashboard and status pages. | `internal/api/`, `internal/grpcapi/`, `internal/dashboard/`, `web/`. Interface parity is not implied; generated gRPC fallback stubs are not evidence of missing implementations. |
| Tenancy and identity | Workspace-scoped records, RBAC, local/OIDC/LDAP; API keys and sessions. | `internal/auth/`, `internal/api/`, `cmd/anubis/quota.go`; enforcement is path-specific and must be checked for each interface. |
| Cluster | Custom Raft, membership, ownership and replicated state; optional redundant probing. | `internal/raft/`, `internal/cluster/`, `cmd/anubis/cluster_work.go`, [ADR-009](adr/adr-009-redundant-probing.md). Multi-node remains experimental under [production readiness](PRODUCTION_READINESS.md). |
| Operations | Metrics, health/readiness, OTLP, retention, backup, container and Helm assets. | `internal/telemetry/`, `internal/backup/`, `deploy/`, `scripts/`. An artifact or a CI definition is not proof that an operator's deployment has passed a drill. |

## Data and consistency contracts

1. **Configuration writes:** clustered REST adapters route supported mutations
   through `ApplyMutation` and Raft; standalone adapters write locally
   (`cmd/anubis/server.go:1089`). The manager forwards follower proposals to
   the leader (`internal/cluster/manager.go`). A successful quorum-committed
   mutation and ordinary reads from an arbitrary follower have different
   consistency properties. Do not infer linearizable reads everywhere.
2. **Scheduled judgments:** cluster owners enqueue judgments into the
   `cluster.Batcher`; queue acceptance is not a commit. Batches retry failed
   proposals; pending commands are in memory and the oldest are discarded
   above 10,000. A crash can lose uncommitted work; shutdown flush is bounded
   and may fail. See `cmd/anubis/cluster_work.go:458` and
   `internal/cluster/batcher.go`. The corresponding drop counter and logs
   should be monitored. These semantics also affect other asynchronous records.
3. **Journey runs:** scheduled clustered runs use the asynchronous batch path;
   manual `RunOnce` uses the synchronous saver (`cluster_work.go:274`,
   `journey/executor.go:53`). They therefore have different acknowledgment
   boundaries. Execution against an external system is not rolled back when
   persistence fails.
4. **Alert delivery:** standalone mode persists eligible rule, recovery and
   flapping per-channel records
   before dispatch and retries pending records after restart. A successful
   receiver response followed by failure to remove the record can cause a
   duplicate. Standalone rule-triggered incidents and their deliveries commit
   together, as do automatic resolution and recovery deliveries. A failed
   initial write creates neither; transition-triggered admissions are reevaluated
   on later judgments while status and rule remain unchanged using bounded,
   in-memory metadata. This state cannot survive process loss, and its
   10,000-entry cap can prevent new transition retries. A failed recovery write
   leaves the incident open for retry.
   Cluster mode continues to use an in-process channel of 1,000 events, drops
   on overflow and releases the dedup reservation. Neither path guarantees
   exactly-once delivery. Escalations, test sends and status-page mail use
   separate paths. See `internal/alert/outbox.go` and the
   [release plan](PRODUCT_RELEASE_PLAN.md).
5. **Live events:** WebSocket events are transient notifications; consumers
   must reload authoritative API state after disconnect or missed updates.
   See `internal/api/websocket.go` and `internal/api/live_events.go`.
6. **Redundant probes:** secondary results are votes; primary publishes the
   consolidated scheduled judgment. Freshness and quorum behavior, increased
   probe traffic, manual-check exception, and undeleted vote records are
   described in [ADR-009](adr/adr-009-redundant-probing.md). Heartbeats and
   journeys remain single-owner.

## Failure and capacity matrix

| Situation | Current behavior / consequence | Follow-up |
| --- | --- | --- |
| Quorum unavailable | Synchronous replicated mutation cannot complete; queued async work retries until it can be applied, overflows or the process exits. | Partition drill, alert on backlog/drop and define acceptable RPO. |
| Process killed | Standalone admitted notifications are replayed from the WAL-backed outbox; cluster nodes commit a notification to a majority before its first send, so the node that takes over sends it; one still waiting in the queue is raised again by the next failing check, except for rules that fire once. A send accepted just before its node dies or is cut off can be repeated. | Measure loss and duplication under kill/restart. |
| Alert burst / provider outage | Standalone pending deliveries retry on disk with capped backoff; backlog consumes storage and memory. Cluster nodes share undelivered notifications and the monitor's owner retries them; the queue before the first send can still drop. Provider-side duplicates remain possible. | Expose backlog and retry metrics, set capacity limits and delivery SLO; evaluate idempotency. |
| Storage growth | Live records and indexes use RAM, recovery replays persisted state, and every cluster member maintains state. | Establish workload-specific RAM/disk/restart benchmarks and retention budgets. |
| Target or DNS inaccessible | Probe returns a result subject to timeout, circuit breaker and network/SSRF policy; result does not by itself establish whether target or vantage point failed. | Exercise region failure and redundant-probe behavior. |
| SMTP not configured | Status subscription endpoint is unavailable; password recovery uses CLI. With mail configured, delivery is asynchronous. | Exercise confirmation, expiry, unsubscribe and relay failures. `cmd/anubis/server.go:764`, `internal/mail/`. |
| Node/leader loss | Ownership recomputation and Raft election are separate; followers can have lag, and probe continuity depends on eligible live owners. | Run sustained failover and real network partition experiments before claiming HA. |
| Backup or restore failure | A backup file alone does not establish recoverability, keys, matching config or usable identity state. | Regularly restore to an isolated environment and measure RPO/RTO. See [backup](BACKUP.md) and [runbook](deployment/production-runbook.md). |

## Prioritized engineering backlog

These are findings or design questions supported by the references, not claims
that every item is a reproduced defect.

| Priority | Opportunity or gap | Evidence / suggested acceptance |
| --- | --- | --- |
| P0 | Establish multi-node failure evidence before upgrading support status. | [Production readiness](PRODUCTION_READINESS.md) records incomplete multi-hour soak and real partition evidence. Run and retain reproducible results, including node recovery, quorum and acknowledged writes. |
| P0 | Make the loss and duplicate boundaries of monitoring and notifications operationally explicit. | Batcher and alert queues above. Set RPO/notification SLO; alert on queue pressure and drops; if requirements demand stronger guarantees, design a durable outbox and idempotent delivery. |
| P1 | Quantify custom storage and Raft cost and safety. | `internal/storage/`, `internal/raft/`: benchmark realistic cardinality, retention, restart, disk-full, corruption and checkpoint/restore; compare maintenance and operational cost with established embedded alternatives before any migration decision. |
| P1 | Reduce interface drift. | REST, gRPC and MCP expose different operations and authorization implementations. Create a resource × interface × role × workspace contract matrix and cross-interface tests, including error and redaction behavior. |
| Done | Define journey-to-alert product behavior. | See docs/CONFIGURATION.md, "Alerts for Journeys". |
| P1 | Review security trust boundaries under deployment settings. | Validate proxy CIDRs, allowed origins, SSRF allowed networks, TLS, API keys, peer authentication and workspace checks for each interface; clustered shared authentication currently requires local auth (`cmd/anubis/server.go:621`). This review is not a security audit. |
| P1 | Produce a supported-feature and config-effect matrix. | `tenants.isolation` non-strict modes warn and are not implemented (`cmd/anubis/server.go:2015`); ADR-009 identifies unused `rebalance_interval`. Trace each option to its consumer and test; reject or deprecate ineffective knobs. |
| P1 | Resolve documentation drift around quotas and mail. | `cmd/anubis/quota.go` implements admission for selected resource types; concurrent creates on different nodes can exceed count limits. Mail subscriptions are wired when configured. The binary/Docker guide previously said neither exists; validate their full scope end to end. |
| P2 | Decompose composition and duplicated adapters. | `cmd/anubis/server.go` mixes construction, lifecycle, persistence adapters and replication; split along explicit interfaces when changing behavior, guarded by integration tests. |
| P2 | Decide lifecycle for redundant vote records and scheduling behavior. | ADR-009 records undeleted votes, no per-soul staggering for a newly added soul, and manual checks that bypass consolidation. Specify cleanup and API semantics before altering them. |
| P2 | Review deployment and documentation surface. | Historical deployment examples, Helm, standalone docs, config docs and API schemas have different audiences and can drift. Define one canonical source per topic and automate link and example checks. |
| P2 | Assess whether parallel implementations are worth their upkeep. | Custom B+Tree/WAL, Raft, routing, several API surfaces and custom frontend state have ongoing testing and security costs. These are tradeoffs, not proven dead code; measure usage and migration cost before removal. |

## Verification and outstanding evidence

- Project commands: `go build ./...`, `go test ./...`, `go vet ./...`.
  CI configuration also defines frontend, security, chaos and other checks;
  consult [.github/workflows/ci.yml](../.github/workflows/ci.yml) for scope and
  triggers. The presence of a workflow does not establish its current result.
- `scripts/hasoak`, `scripts/production-preflight.sh` and deployment
  smoke/drill scripts provide starting points. An environment-specific,
  timestamped run with captured results is needed for a readiness claim.
- No full interface-by-interface authorization proof, measured capacity,
  production restore rehearsal or network-partition experiment was performed
  as part of this documentation review.
- Treat [ADR records](adr/README.md) as decisions and historical rationale,
  with explicit as-built notes where available; code and current support
  documentation take precedence over unverified aspirational claims.
