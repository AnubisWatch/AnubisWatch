# ADR-010: Host agent (server metrics) without becoming an APM

- Status: Accepted (steps 1 to 3 implemented)
- Date: 2026-11-28

## Context

AnubisWatch answers "is it reachable from outside". Competitors also install an
agent on the server and watch CPU, memory and disk, so an operator learns that a
disk is 95% full *before* the HTTP check fails. We want that, but AnubisWatch
stays an uptime monitor: one binary, no external services, nothing to operate
beyond what it already is.

## Decision

### 1. A heartbeat soul with an `agent` block, not a new soul type

A heartbeat soul that carries an `agent` block is one server. (A separate
`agent` type was considered and dropped: about fifteen places already treat
heartbeat souls specially, and every one would have needed the new type too.) The agent is the same binary
(`anubis agent --server URL --token T`), runs as a service and **pushes**
a sample every 15 s (configurable, 5 s to 5 min). It reuses what heartbeat
already proved: a per-soul secret token (SHA-256 index, constant-time compare,
per-token rate limit), replicated latest state, judgment by the soul's owner,
and a `dead` judgment when samples stop for interval + grace.

Outbound HTTPS only. The server never connects to the agent, so there is no
inbound port, no agent-side listener and no firewall change.

### 2. What a sample contains (fixed, small)

CPU percent, load 1/5/15, memory used/total, swap used/total, per-mount disk
used/total (real filesystems only), uptime, agent version, hostname. Linux
first (`/proc`, `statfs`, no cgo); macOS and Windows later if asked. No process
list, no network sniffing, no log shipping. That is the line that keeps this a
monitor and not an APM.

### 3. Thresholds produce a status, existing alerting does the rest

`agent.thresholds` on the soul: `cpu_percent`, `memory_percent`,
`disk_percent` (per mount), each with `warn`, `crit` and `for` (sustained
duration, so a 5 s spike does not page). A warn breach judges the soul
`degraded`, a crit breach `dead`, with a message naming the metric, mount and
value. Alert rules, channels, dedup, flapping, SLA and the status page then work
unchanged because the result is an ordinary judgment.

### 4. Storage and cluster cost

Latest sample per soul is replicated (small, one key). History is not a
separate store: each sample's judgment carries a compact `host` reading
(percentages and load, not byte counts), so history rides the judgments the
soul already produces, with their retention (raw judgments, 90 days by
default) and no new Raft writes. `GET /api/v1/souls/:id/metrics?range=` buckets
those readings (1h, 6h, 24h, 7d; 120 buckets of average and peak) and the soul
page charts them. A separate 1-minute rollup was the first idea; it would have
added a writer to coordinate across nodes for no better answer.

Cost: one sample is two replicated writes: a single log entry that stores the
sample state and the ping record together (an `FSMBatch`, applied in order so
the owner finds the sample when it judges the ping), and the judgment. At 15 s
that is about 8 writes a minute per host; a fleet of hundreds should still use
a 60 s interval.

### 5. No remote execution in v1 ("müdahale")

The server never sends commands to an agent. A compromised server must not be a
fleet-wide remote shell. Automatic remediation, when we do it, is local and
opt-in: the agent's own config file lists allowlisted actions (for example
`systemctl restart nginx`) bound to its own thresholds. The server only sees
that an action ran. Until a user asks for it, the answer to "intervene" is the
alert channels we already have (webhook included).

The collector is `anubis agent` (see `docs/deployment/host-agent.md`). Any script can also push a sample by hand:

```bash
curl -fsS -X POST https://anubis.example.com/api/v1/agent/TOKEN \
  -H 'Content-Type: application/json' \
  -d '{"cpu_percent":42,"load1":0.4,"load5":0.3,"load15":0.2,
       "memory_used":4000,"memory_total":8000,"swap_used":0,"swap_total":0,
       "disks":[{"mount":"/","used":50,"total":100}]}'
```

## Build order (each step shippable alone)

1. `agent` soul type, token, push endpoint, latest state, threshold judging,
   dead-on-silence. Server side with tests, no agent binary yet (curl can push).
2. `anubis agent` collector (Linux) plus systemd unit and install docs.
3. Rollup history and `/metrics` endpoint, soul page charts.
4. Opt-in local actions, only on demand.

## Consequences

- Reusing heartbeat keeps the new surface small and its security model already
  reviewed (token-only, rate-limited, unknown token is a plain 404).
- Samples are advisory input to a judgment; a lying agent can only make its own
  soul look healthy or sick, never touch another soul.
- Not covered on purpose: per-process metrics, logs, traces, container
  orchestration discovery, custom user metrics.
