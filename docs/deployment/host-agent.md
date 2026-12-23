# Host agent: watching CPU, memory and disk

`anubis agent` runs on a server you want to watch. Every interval it reads CPU,
memory, swap, load and disk usage and pushes one sample to AnubisWatch. The
soul's thresholds turn a sustained problem into `degraded` or `dead`, and your
normal alert channels, SLA and status page take it from there. Design and limits:
[ADR-010](../adr/adr-010-host-agent.md).

What it is **not**: it never opens a port, the server never sends it commands,
and it collects only those few numbers (no processes, logs or traces). Linux
only.

## 1. Create the soul

In the dashboard: **Add Monitor**, type **Heartbeat**, tick *Watch this server's
CPU, memory and disk*, set the thresholds and the sample interval, save. The
monitor page then shows the ping token (Heartbeat panel) and, once samples arrive,
the resource charts. Through the API:

A host is a heartbeat soul with an `agent` block. The soul's `weight` is the
expected sample interval; `grace` is how late a sample may be before the host
is judged `dead` (no sample at all means the host or the agent is down).

```bash
curl -s -b cookies.txt -X POST https://anubis.example.com/api/v1/souls \
  -H 'Content-Type: application/json' -d '{
    "name": "web-01",
    "type": "heartbeat",
    "weight": "15s",
    "heartbeat": {"grace": "45s"},
    "agent": {
      "cpu_percent":    {"warn": 85, "crit": 98, "for": "5m"},
      "memory_percent": {"warn": 90, "crit": 97, "for": "5m"},
      "disk_percent":   {"warn": 85, "crit": 95}
    }
  }'
```

Each metric takes `warn` (soul turns `degraded`), `crit` (turns `dead`) and
`for`, how long the value must stay at or above the level before it counts, so
a short CPU spike does not page anyone. `0` or a missing level is off. Disk
thresholds apply to every mount separately, and the usage matches `df`.

Read the soul's token from its heartbeat details
(`GET /api/v1/souls/{id}/heartbeat`, owners and editors only).

## 2. Install the agent

```bash
sudo install -m 0755 anubis /usr/local/bin/anubis
sudo install -d -m 0755 /etc/anubis
echo 'THE-SOUL-TOKEN' | sudo install -m 0600 /dev/stdin /etc/anubis/agent.token
```

Try it before running it as a service:

```bash
anubis agent --print                      # one sample as JSON, pushes nothing
ANUBIS_AGENT_SERVER=https://anubis.example.com \
ANUBIS_AGENT_TOKEN_FILE=/etc/anubis/agent.token anubis agent --once
```

`--once` prints `sample pushed` or the server's answer. A `404` means the token
is wrong; a `400` that the soul has no `agent` block.

## 3. Run it as a service

Edit `ANUBIS_AGENT_SERVER` in [`deploy/systemd/anubis-agent.service`](../../deploy/systemd/anubis-agent.service),
then:

```bash
sudo cp deploy/systemd/anubis-agent.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now anubis-agent
journalctl -u anubis-agent -f
```

The unit runs as a dynamic unprivileged user with no capabilities and a
read-only file system; the token reaches it as a systemd credential.

## 4. Read the history

The soul page shows CPU, memory and swap, disk per mount and load for the last
1h, 6h, 24h or 7d (average line, with the peak dashed on CPU). The same data is
at `GET /api/v1/souls/{id}/metrics?range=24h`: 120 buckets of average and peak,
percentages except `load1`. History is kept as long as raw judgments are
(`storage.timeseries.retention.raw`, 90 days by default); at a 15 s interval
that is roughly 500,000 judgments per host, so use 60 s for large fleets.

## Behaviour worth knowing

- The token is not accepted as a command-line flag (it would show in `ps`);
  use `--token-file`, `ANUBIS_AGENT_TOKEN_FILE` or `ANUBIS_AGENT_TOKEN`.
- `--interval` is 5s to 5m (default 15s); keep the soul's `weight` equal to it.
  The server accepts 30 samples per token per minute.
- If the server is unreachable the agent keeps sampling, retries with an
  exponential backoff (up to 5 minutes, honouring `Retry-After`) and logs each
  failure. It never exits on a network error.
- Deleting the soul removes its stored samples. Rotating the token
  (`POST /api/v1/souls/{id}/heartbeat/rotate`) cuts the agent off at once;
  update the token file and restart the agent.
