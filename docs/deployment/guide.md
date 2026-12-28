# Deployment Guide

Installing on Linux servers: one node, a three-node cluster, upgrades. For
running the binary or the container by hand, backup and recovery, see
[Binary and Docker installation](binary-and-docker.md).

## Table of Contents

1. [Quick Start](#quick-start)
2. [Single Node Deployment](#single-node-deployment)
3. [Multi-Node Cluster](#multi-node-cluster)
4. [Docker Deployment](#docker-deployment)
5. [Kubernetes Deployment](#kubernetes-deployment)
6. [Production Checklist](#production-checklist)

## Quick Start

```bash
curl -fsSL https://raw.githubusercontent.com/AnubisWatch/anubiswatch/main/install.sh | bash
```

On Linux with systemd this installs the `anubis` service, starts it, enables it
at boot and prints the dashboard address and login. Set
`ANUBIS_ADMIN_PASSWORD` before the command to choose the password.

## Single Node Deployment

| What | Where |
|------|-------|
| Binary | `/usr/local/bin/anubis` |
| Config | `/etc/anubis/anubis.json` (`root:anubis`, 0640) |
| Extra settings | `/etc/anubis/anubis.env`, optional, `NAME=value` lines |
| Data and logs | `/var/lib/anubis` |
| Unit | `/etc/systemd/system/anubis.service`, runs as user `anubis` |

```bash
sudo systemctl restart anubis      # after changing the config
sudo journalctl -u anubis -f
sudo anubis status
sudo anubis login                  # then: sudo anubis watch https://example.com
```

The dashboard is served over plain HTTP on port 8080 of every interface. Put it
behind a TLS proxy, or set `server.tls`, before using it across an untrusted
network. Change the unit with `systemctl edit anubis`.

### Upgrade

```bash
sudo anubis upgrade --check
sudo anubis upgrade
```

The download is checked against the release's checksums. The service is stopped,
its data directory is copied to `/var/lib/anubis.backup-<version>-<time>`, and
the new version has to become ready. If it does not, the previous binary and
data are put back and the command fails; what the failed version wrote is kept
in `/var/lib/anubis/.failed-upgrade-<time>`. Copies are never deleted for you.

Versions before 0.3.9 have no `upgrade` command: run the installer again, which
does the same for an installation it finds at the paths above. If you wrote your
own unit, download the release and run
`sudo ./anubis-linux-amd64 upgrade --binary ./anubis-linux-amd64 --target /usr/local/bin/anubis --service <unit>`.

## Multi-Node Cluster

Multi-node operation is still experimental. Use three nodes: two cannot survive
losing one. They must reach each other on TCP 7946; keep that port closed to
everyone else.

Install the first server as above, then:

```bash
sudo anubis cluster init          # add --advertise-addr <ip> if it detects the wrong one
```

It prints the command for the other two, which installs and joins in one step:

```bash
curl -fsSL https://raw.githubusercontent.com/AnubisWatch/anubiswatch/main/install.sh | ANUBIS_JOIN=<token> bash
```

A server that already runs AnubisWatch joins with
`sudo anubis cluster join <token>`. The first node's accounts and monitors are
the cluster's; what a joining server had is backed up to
`/var/lib/anubis/backups` and replaced. The token contains the cluster secret:
treat it like a password. `sudo anubis cluster token` prints it again.

These commands write the node's settings to `/etc/anubis/anubis.env`. To run a
node some other way, pass the same settings yourself: `ANUBIS_CLUSTER_SECRET`,
and `anubis serve --cluster --node-name <name> --advertise-addr <ip>:7946` with
`--bootstrap` on the first node or `--join <first-ip>:7946` on the others.

Check any node:

```bash
curl -s localhost:8080/ready       # 200 once it joined and reaches the leader
sudo anubis login && sudo anubis necropolis
```

A load balancer in front of the nodes should check `/ready`.

**Upgrade** one node at a time with `sudo anubis upgrade`, waiting for `/ready`
before the next. If the new version does not come up, a cluster node gets its
previous binary back but keeps its data: a voter must not go back in time.

## Docker Deployment

### Single Node

```bash
docker run -d \
  --name anubis \
  -p 8080:8080 \
  -e ANUBIS_ADMIN_PASSWORD='<choose-a-strong-password>' \
  -v anubis-data:/data \
  ghcr.io/anubiswatch/anubiswatch:latest \
  serve --single
```

No `ANUBIS_CLUSTER_SECRET` is required in single-node mode. The
binary self-elects as leader and the gossip/join path is disabled.
Set the secret only when scaling to multiple nodes (see "Join
Additional Nodes" above).

### Multi-Node with Docker Compose

See `deploy/docker/docker-compose.yml`:

```bash
cd deploy/docker
docker-compose up -d
```

This creates a 3-node cluster with:
- Node 1: Bootstrap node (accessible on port 8080)
- Node 2: Joins node 1 (port 8081)
- Node 3: Joins node 1 (port 8082)

## Kubernetes Deployment

### Using Helm

```bash
# The chart is not in a Helm repository; use a checkout
git clone https://github.com/AnubisWatch/anubiswatch
cd anubiswatch

# Install with default values
helm install anubiswatch ./deploy/helm/anubiswatch \
  --namespace anubiswatch \
  --create-namespace \
  --set secrets.adminPassword="$ANUBIS_ADMIN_PASSWORD"

# Install with custom values
helm install anubiswatch ./deploy/helm/anubiswatch \
  --namespace anubiswatch \
  --create-namespace \
  -f values-production.yaml
```

### Using Raw Manifests

The raw manifests support one standalone replica. Create the credentials from a
secret manager before applying the workload; do not edit or commit plaintext
secrets.

```bash
kubectl apply -f deploy/k8s/namespace.yaml
kubectl apply -f deploy/k8s/configmap.yaml
kubectl create secret generic anubiswatch-secrets \
  --namespace anubiswatch \
  --from-literal=admin-password="$ANUBIS_ADMIN_PASSWORD" \
  --from-literal=encryption-key="$ANUBIS_ENCRYPTION_KEY" \
  --dry-run=client -o yaml | kubectl apply -f -
kubectl apply -f deploy/k8s/pvc.yaml \
  -f deploy/k8s/service.yaml \
  -f deploy/k8s/deployment.yaml
```

`deploy/k8s/ingress.yaml` is optional; set its host and TLS secret first.

### Production Helm Values

Start from `deploy/helm/anubiswatch/values-production.example.yaml`, copy it
to `values-production.yaml`, and keep the filled file out of version control.
Populate `secrets.*` from your deployment secret store before running preflight
or deploy. The supported chart topology is one standalone replica:

```yaml
replicaCount: 1

resources:
  limits:
    cpu: 2000m
    memory: 2Gi
  requests:
    cpu: 500m
    memory: 512Mi

persistence:
  size: 50Gi
  storageClass: fast-ssd

config:
  logging:
    level: warn
  storage:
    path: /data
    encryption:
      enabled: true
  necropolis:
    enabled: false

secrets:
  adminPassword: ""
  encryptionKey: ""

ingress:
  enabled: true
  hosts:
    - host: anubiswatch.example.com
      paths:
        - path: /
          pathType: Prefix
  tls:
    - hosts:
        - anubiswatch.example.com
      secretName: anubiswatch-tls
```

### Scaling Boundary

Do not scale the standalone Deployment above one replica and do not enable its
HPA: multiple processes cannot safely mutate the same embedded database/PVC.
The chart enforces this invariant and currently rejects
`config.necropolis.enabled=true` because deterministic ordinal bootstrap/join
and Raft mTLS are not yet supplied by the chart. Use a separately reviewed
cluster manifest only after target-environment formation, failover,
backup/restore, and peer-security validation.

## Production Checklist

For an operator-focused deployment, smoke-test, and rollback flow, use the
[Production Deployment Runbook](production-runbook.md).

### Security

- [ ] Enable TLS for all communications
- [ ] Use strong authentication (bcrypt + JWT)
- [ ] Configure rate limiting
- [ ] Set up firewall rules
- [ ] Enable audit logging
- [ ] Rotate secrets regularly
- [ ] Use RBAC for access control
- [ ] Configure CORS origins via `ANUBIS_CORS_ORIGINS` env var or `server.allowed_origins` config

### Reliability

- [ ] Keep the supported standalone Deployment at exactly one replica
- [ ] Snapshot and restore-test the `/data` PVC and encryption key together
- [ ] Verify startup, readiness, liveness, and graceful SIGTERM behavior
- [ ] Rehearse Helm rollback with the production smoke script
- [ ] Capacity-test WAL replay time and steady-state load against the target PVC
- [ ] Set up monitoring and alerting for readiness, restarts, disk, and latency

### Performance

- [ ] Use SSD storage
- [ ] Allocate sufficient CPU/memory
- [ ] Configure appropriate retention
- [ ] Validate outbound connection limits for the configured probe mix
- [ ] Measure startup WAL replay against the expected retained dataset
- [ ] Load test with expected traffic

### Monitoring

- [ ] Configure Prometheus metrics
- [ ] Set up Grafana dashboards
- [ ] Enable structured logging
- [ ] Configure log aggregation
- [ ] Set up alerting rules
- [ ] Monitor cluster health

### Backup & Recovery

```bash
# Works while the server runs; see docs/BACKUP.md
sudo anubis backup create --include-history --output ./backup.json.gz

# Restoring needs the server stopped
sudo anubis restore ./backup.json.gz
```

### CORS Configuration

If the dashboard is served from a different origin than the API, configure allowed origins:

```bash
# Via environment variable
ANUBIS_CORS_ORIGINS=https://dashboard.example.com

# Via config file
server:
  allowed_origins:
    - https://dashboard.example.com
```

If not configured, CORS defaults to deny all (production-safe default).

### Log Rotation

`logging.output` decides where logs go: `stdout` (the config default), `stderr`,
`file`, or `both` (stdout plus a file; `anubis init` writes `both`). The file is
`logging.file`, by default `<storage.path>/logs/anubis.log`.

AnubisWatch rotates that file itself — no logrotate needed:

```yaml
logging:
  output: both
  max_size_mb: 100   # rotate at this size (default 100)
  max_backups: 5     # keep anubis.log.1 … anubis.log.5 (default 5)
```

`anubis logs --follow` keeps following across a rotation. Do not also point
logrotate at this file: `copytruncate` races the built-in rotation.

**Via Docker:** keep `output: stdout` and let Docker's logging driver rotate,
e.g. `--log-opt max-size=50m --log-opt max-file=5`.

**In Kubernetes:** Use a sidecar or log collector (Fluentd, Fluent Bit, Vector).

### Troubleshooting

```bash
# Check node status
anubis necropolis

# View logs
kubectl logs -f anubiswatch-0 -n anubiswatch

# Check metrics
curl http://localhost:8080/metrics

# Health check
curl http://localhost:8080/health
curl http://localhost:8080/ready
```
