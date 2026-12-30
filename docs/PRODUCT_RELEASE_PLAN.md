# Product release plan: standalone monitoring

Status: working plan, 2026-11-10. Scope and priorities below follow the
current product direction; acceptance boxes are not evidence of completion.
For implementation and failure boundaries, see
[architecture review](ARCHITECTURE_REVIEW.md) and
[production readiness](PRODUCTION_READINESS.md). Earlier readiness evidence
may belong to a different build or environment.

## Product and first release boundary

**Audience:** operators, DevOps engineers and small platform teams who host
monitoring themselves and need to know whether their services are reachable.

**Core promise:** install one instance, add a service, understand its state,
receive a useful failure/recovery notification and share selected health
information. The operator owns its deployment and data.

**Release candidate scope:** one binary or Docker container, persistent local
storage, local administrator authentication, browser dashboard, HTTP monitor,
one tested notification path (webhook), and public status page. Other protocols,
channels, identity providers and interfaces may remain available, but do not
inherit this candidate's acceptance evidence. The specific interface, provider
and configuration tested must be recorded.

**Explicit boundaries:**

- Multi-node HA remains experimental; the standalone release is not an HA
  claim. A single node, its host and its storage can fail.
- A successful webhook response is evidence that the receiver accepted the
  request, not that a human read the notification.
- Standalone rule, recovery and flapping notifications use a persistent
  per-channel outbox after successful admission. Channel tests
  and status-page mail use separate paths. Cluster notifications and replication batches still use memory
  queues. Persistence, receiver acknowledgement and process failure have
  distinct boundaries; do not claim exactly-once or lossless notifications.
- Scheduled Journey runs go through the alert rules; the contract is in
  docs/CONFIGURATION.md, "Alerts for Journeys".
- REST, gRPC, MCP and UI feature/authorization parity is not assumed.
- Optional SMTP, OIDC/LDAP, alternative check types, other notification
  providers, Kubernetes and HA require their own tests before a support claim.

## Ordered work

| Order | Work | Done when | Dependencies |
| --- | --- | --- | --- |
| 1 | Establish product and support boundary | This plan names target user, core promise, scope, limits and measurable acceptance. Review after new evidence. | Architecture review |
| 2 | Validate first-run flow end to end | On a clean isolated install: login, create HTTP Soul, observe result, configure webhook + rule, test delivery, induce failure and recovery, observe both receiver deliveries and incident lifecycle, publish a status page. Capture errors, timing and exact build. | 1 |
| 3 | Address verified first-run gaps | Reproduce each failure, fix narrowly, add a meaningful regression for consequential behavior, repeat the same acceptance flow. | 2 |
| 4 | Define and strengthen notification reliability | Decide accepted queue-loss and duplicate behavior; expose actionable failure/drop signals; design durable delivery only if required by the product contract. Verify crash, queue pressure, provider outage/recovery and duplicate handling. | 2–3 |
| 5 | Harden standalone operations | Repeatable binary and Docker install, first-run instructions, upgrade/rollback and backup-to-isolated-restore, with recorded image/binary identity, persistent data and key handling. | 3–4 |
| 6 | Security and interface contracts | Check role/workspace boundaries, redaction, SSRF, TLS, auth and session handling on the interfaces claimed for release; run appropriate code and dependency checks and remediate confirmed findings. | 3 |
| 7 | Release candidate verification | Run the required build/test/vet and frontend/browser checks against the exact candidate, plus scoped operational tests; publish a support matrix and known limitations with results. | 4–6 |
| 8 | Expand scope | Define Journey alerts, additional integrations and HA independently, each with ownership, contract and acceptance. HA requires sustained failover and real network partition evidence. | 7 for standalone release |

## First-run acceptance checklist

Run against a newly built candidate, in an isolated temporary environment.
Record build identity, config (without secrets), commands, results, platform and
time. Use a controllable local HTTP target and webhook receiver; no external
provider or production data is needed. For Docker, use a separate persistent
volume and clean up only resources created by the test.

- [ ] Start from an empty data directory; find the dashboard and securely obtain
      the initial admin credentials using the chosen installation method.
- [ ] Log in through the browser; invalid credentials give actionable feedback.
- [ ] Create an HTTP Soul through the UI and see a successful judgment.
- [ ] Create a webhook destination and alert rule; the receiver actually sees
      the test notification, with a clear success or failure in the UI.
- [ ] Change the target to failure; see a failed judgment, incident and
      corresponding webhook delivery. Capture expected versus actual time.
- [ ] Restore the target; see recovery and corresponding delivery, and confirm
      incident status matches the intended lifecycle.
- [ ] Create a public status page linked to the Soul and view it without an
      authenticated session; private pages must remain protected.
- [ ] Restart with the same data directory and verify persisted configuration,
      Soul, judgments and the relevant incident state.
- [ ] Exercise a bad destination, unreachable monitored target and no relay
      configuration, and verify actionable, non-secret error reporting.
- [ ] Create a backup, restore it into an isolated instance, and verify login
      and representative configuration/history according to the documented
      restore scope.

Browser coverage exists in `web/e2e/login.spec.ts`, `create-soul.spec.ts`,
`trigger-alert.spec.ts` and `status-page.spec.ts`. On 2026-11-10, the four
files passed 10 tests against a freshly built binary. The alert test was then
extended against a local webhook receiver and a controllable target: it checks
test, failure and recovery deliveries and incident resolution. These are
separate slices; API-created setup does not prove the whole flow can be
configured through the UI, and restart/restore remain unverified.

## Release evidence

| Evidence | Required record | Current status |
| --- | --- | --- |
| Backend | Candidate commit/worktree identity; `go build ./...`, `go vet ./...`, `go test ./...` with results. | Earlier documentation review passed these commands; rerun for the candidate. |
| Browser flow | Exact candidate, browser and results for all checklist items. | Partial Chromium tests passed on 2026-11-10; a local webhook received test, failure and recovery messages. Full connected UI flow remains outstanding. |
| Notification failure | Queue capacity/drop visibility, provider outage, process restart and recovery; duplicates and loss limits stated. | Standalone outbox implemented; integration coverage and operational evidence still required. Cluster remains memory-queued. |
| Recovery | Backup, isolated restore and upgrade/rollback, including encryption keys and auth as applicable. | Automated encrypted logical-backup test verifies restored outbox delivery to a local webhook and alert-selection behavior; environment-specific restore and upgrade/rollback proof remain outstanding. |
| Security | Scope and results for supported interfaces, roles, workspace access and dependency checks. | No complete security audit claimed here. |
| Capacity | Workload, retention, memory/disk, restart time and observed limits. | Set from representative workload; historical results do not establish this candidate's capacity. |
| HA | Long-duration failover and real partition evidence. | Outside standalone gate; experimental until separately accepted. |

## Decision log and open questions

- **Chosen for this plan:** standalone binary and Docker first; webhook is the
  initial delivery acceptance path; HA is a later independent gate. This does
  not remove existing features.
- **Recovery behavior:** when a non-triggered healthy judgment auto-resolves
  an open incident, its rule queues one recovery notification. Repeated healthy
  judgments do not queue more; a later incident can send its own recovery even
  during the rule cooldown. In standalone mode incident resolution and pending
  recovery deliveries commit together; failed commits leave the incident open
  for a later healthy judgment to retry. Successfully admitted deliveries are
  retried, but filtering, changed destinations and provider failures can delay
  or prevent delivery. Rules that trigger on recovery are evaluated separately
  and can send additional notifications.
- **Queue observability:** `/metrics` exposes per-process
  `anubis_alert_queue_pending`, `anubis_alert_queue_capacity` and
  `anubis_alert_queue_dropped_total` for the in-memory path, plus
  `anubis_alert_outbox_pending` and
  `anubis_alert_outbox_persist_failed_total` for the standalone outbox, and
  `anubis_alert_transition_retry_pending` and
  `anubis_alert_transition_retry_capacity` for volatile transition retries.
  `anubis_alert_transition_retry_dropped_total` counts failed retry retention
  attempts due to capacity, including repeated attempts for the same transition;
  it is not a count of unique notifications. The
  outbox gauge is approximate and reflects the last completed scan; it starts
  at zero before the first scan and can become stale. A nonzero increase in dropped events
  indicates delivery loss; high pending/capacity warns of pressure. Counters
  reset on process restart, and events lost in a crash cannot be counted. These
  metrics do not make the queue durable.
- **Standalone outbox:** `internal/storage/alert_outbox.go` stores one
  workspace-scoped pending record per event and channel; each channel is sent to
  on its own, so one that does not answer does not delay the others; failed
  deliveries are retried with capped backoff and
  only the delivered channel's record is removed.
  Records are dropped, with a warning in the log, after 24 hours or when their
  channel is deleted. Changing a channel fences its pending records until the
  original configuration is restored; newer alerts do not wait for them. A receiver can get duplicates if it accepts a
  message before completion is persisted. On a standalone node, opening or
  updating a rule-triggered incident and admitting its deliveries commit in
  one WAL batch, as do automatic resolution and recovery deliveries. Judgments
  and in-memory dedup claims remain outside that transaction. A failed initial
  write leaves no incident or delivery. Transition-triggered failures are
  reevaluated on later judgments while the status and rule remain unchanged;
  stale transitions are discarded when either changes or the probe is
  unassigned. A check already in flight is cleaned up again when its runner
  exits, including for an in-flight manual check; a manual check of a removed
  or replaced assignment returns cancellation if it observes the removal,
  even if its judgment was saved earlier. Already-admitted outbox deliveries
  remain. Retry metadata is held
  only in memory, limited to 10,000 entries, and cannot survive a process
  restart. Admission failures and retry capacity exhaustion need operator
  attention. Channel tests and status-page mail
  do not use this outbox. Logical backups include pending records even without
  history; restoring alerts replays them. Restoring an older backup can repeat
  notifications already delivered since the backup.
- **Cluster notifications:** a cluster node commits the same kind of pending
  record, with the rule's cooldown entry, to a majority and then sends. A record
  that was not delivered is retried by the monitor's primary owner, so a takeover
  continues it; one whose first send was under way waits 35 seconds. Without a
  majority nothing is sent. A send accepted just before its node dies or is cut
  off can be repeated. Correcting a channel drops its pending records, and
  the next failing check notifies again.
- **To decide using evidence:** acceptable alert loss window, retries and
  duplicate tolerance; supported minimum configuration and tested capacity;
  Journey failure/recovery semantics; interface and authentication support
  matrix; who owns release evidence and support.
- Do not attach calendar deadlines or production-readiness claims without an
  owner, candidate identity and completed evidence.
