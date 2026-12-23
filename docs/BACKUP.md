# AnubisWatch Backup and Disaster Recovery Guide

## Overview

This guide covers backup strategies, recovery procedures, and disaster recovery planning for AnubisWatch deployments.

---

## What to Backup

### Physical data and credentials

CobaltDB stores its durable records in `<storage.path>/wal.log` and rebuilds an
in-memory B+Tree from that log. Soul/history/alert keys are logical namespaces,
not per-entity JSON directories. Back up the entire stopped data directory,
including local session state, together with config and separately preserved
encryption keys. Cluster recovery additionally needs coordinated Raft/auth
state; it is not the standalone entity export procedure.

See [Binary and Docker installation](deployment/binary-and-docker.md#backup-and-rollback)
for the current cold-volume recovery and persisted-format rollback boundaries.
RPO/RTO must be measured for the actual host and backup schedule.

Standalone rule-notification outbox records are included in logical backups
even when history is excluded; they are restored when alerts are selected.
After the restored server starts, it retries pending deliveries using the
restored channel configuration. Restoring an older backup can resend a message
already delivered after that backup was taken. During a restore rehearsal,
isolate outbound notification traffic or use test-only destinations; changing
a destination fences its old pending messages until the original configuration
is restored or they are 24 hours old, when they are dropped. Existing in-memory cluster queues are not included in an archive.

---

## Backup Strategies

### Strategy 1: `anubis backup create` (recommended)

Works while the server runs, on a standalone node and on any cluster node:

```bash
sudo anubis backup create --output /backup/anubis-$(date +%Y%m%d-%H%M%S).json.gz
```

The archive holds monitors, channels, rules, status pages, journeys, dashboards,
incidents and user accounts; `--include-history` adds the last 7 days of
results. It is plain JSON with your channel secrets in it, so store it as
carefully as the data directory. It does not contain the config file: copy
`/etc/anubis` too.

The running server writes the file itself, asked through a Unix socket in
`<data>/control`, which only root and the server's user can open. The server
keeps accepting changes meanwhile, so a change made during the backup may or may
not be in it. Without `--output` the archive stays in `<data>/backups`.

Restore with the server stopped:

```bash
sudo systemctl stop anubis
sudo anubis restore /backup/anubis-20261223-020000.json.gz
sudo systemctl start anubis
```

On another machine add `--allow-unsigned`: the archive is signed with
`<data>/backup.key`, which only the original server has.

### Strategy 2: Copy of the data directory

An exact copy, including history. The server must be stopped while copying:

```bash
sudo systemctl stop anubis
sudo cp -a /var/lib/anubis "/backup/anubis-$(date +%Y%m%d-%H%M%S)"
sudo systemctl start anubis
```

`anubis upgrade` makes such a copy by itself before every upgrade.

### Strategy 3: Cluster Backup (Multi-Node)

For clustered deployments, backup from the leader:

```bash
#!/bin/bash
# cluster-backup-anubis.sh

ANUBIS_API="${ANUBIS_API:-http://localhost:8080}"
BACKUP_DIR="/backup/anubis-cluster"
TIMESTAMP=$(date +%Y%m%d-%H%M%S)

# Get cluster state via API
curl -s -H "Authorization: Bearer $API_TOKEN" \
    "$ANUBIS_API/api/v1/cluster/status" > \
    "$BACKUP_DIR/cluster-status-$TIMESTAMP.json"

# Backup all known nodes. Set this from your inventory or service discovery.
for node in ${ANUBIS_CLUSTER_NODES:-anubis-1:22 anubis-2:22 anubis-3:22}; do
    NODE_DIR="$BACKUP_DIR/node-${node%:*}"
    mkdir -p "$NODE_DIR"
    
    # SSH to node and rsync data
    ssh "anubis@$node" "tar -cf - /var/lib/anubis" | \
        tar -xf - -C "$NODE_DIR"
done

# Compress
tar -czf "$BACKUP_DIR/cluster-backup-$TIMESTAMP.tar.gz" \
    "$BACKUP_DIR"
```

---

## Scheduled Backups

### systemd Timer

Create `/etc/systemd/system/anubis-backup.service`:

```ini
[Unit]
Description=AnubisWatch Backup
After=anubis.service

[Service]
Type=oneshot
UMask=0077
ExecStartPre=/bin/mkdir -p /backup
ExecStart=/bin/sh -c 'exec /usr/local/bin/anubis backup create --output /backup/anubis-$$(date +%%Y%%m%%d-%%H%%M%%S).json.gz'
```

Create `/etc/systemd/system/anubis-backup.timer`:

```ini
[Unit]
Description=Run AnubisWatch backup daily

[Timer]
OnCalendar=daily
Persistent=true

[Install]
WantedBy=timers.target
```

Enable the timer:
```bash
systemctl enable anubis-backup.timer
systemctl start anubis-backup.timer
```

### Cron Job

```bash
# /etc/cron.d/anubis-backup
# Daily backup at 2:00 AM
0 2 * * * root /usr/local/bin/anubis backup create --output /backup/anubis-$(date +\%Y\%m\%d).json.gz >> /var/log/anubis-backup.log 2>&1
```

---

## Logical Backups (`anubis backup create` / `anubis restore`)

`anubis backup create` writes a JSON archive of workspaces, souls, alerts,
status pages, journeys and users (`--include-history` adds judgments).
Every archive is authenticated: an encrypted archive by its AES-GCM key, a
plain one by an HMAC signature under the node's backup key
(`<data>/backup.key`, or `ANUBIS_BACKUP_ENCRYPTION_KEY` when set).

**Keep the backup key with your backups, separately from the data
directory.** Restoring onto a replacement node needs it: put it in
`<data>/backup.key` or export `ANUBIS_BACKUP_ENCRYPTION_KEY`. `anubis restore`
refuses an archive it cannot verify (unsigned, signature removed, or no key
on this node). `--allow-unsigned` restores it anyway; use it only for
archives written before signed backups or whose source you trust. A wrong
signature is always refused.

---

## Recovery Procedures

### Full Recovery (Single Node)

1. **Stop the service:**
   ```bash
   systemctl stop anubis
   ```

2. **Remove corrupted data:**
   ```bash
   rm -rf /var/lib/anubis/*
   ```

3. **Restore from backup:**
   ```bash
   tar -xzf /backup/anubis/anubis-backup-20260405-020000.tar.gz \
       -C /var/lib/anubis/
   ```

4. **Restore config:**
   ```bash
   cp /backup/anubis/anubis-backup-20260405-020000/anubis.yaml \
       /etc/anubis/
   ```

5. **Set permissions:**
   ```bash
   chown -R anubis:anubis /var/lib/anubis
   chmod -R 750 /var/lib/anubis
   ```

6. **Start the service:**
   ```bash
   systemctl start anubis
   ```

### Partial Recovery (Specific Soul)

To restore a single soul:

```bash
# Stop AnubisWatch
systemctl stop anubis

# Restore specific soul file
cp /backup/anubis/latest/data/default/souls/soul_abc123.json \
   /var/lib/anubis/default/souls/

# Restart
systemctl start anubis
```

### Cluster Recovery

**Scenario: Leader node failure**

1. **Promote a follower:**
   ```bash
   # On a follower node
   anubis banish <failed-leader-id>
   ```

2. **Restore the failed node:**
   ```bash
   # After hardware fix
   anubis serve --cluster --bootstrap=false
   ```

3. **Rejoin cluster:**
   ```bash
   # From healthy node
   anubis summon <restored-node-address>
   ```

**Scenario: Complete cluster failure**

1. **Identify node with most recent data:**
   ```bash
   # Check raft logs on each node
   cat /var/lib/anubis/raft/raft.log | tail -20
   ```

2. **Restore that node first** (see Full Recovery)

3. **Start as bootstrap leader:**
   ```bash
   anubis serve --bootstrap
   ```

4. **Re-add other nodes one at a time**

---

## Disaster Recovery Plan

### Recovery Time Objectives (RTO)

| Scenario | Target RTO |
|----------|------------|
| Single node failure | < 5 minutes |
| Full cluster failure | < 30 minutes |
| Data center loss | < 4 hours |
| Complete rebuild | < 24 hours |

### Recovery Point Objectives (RPO)

| Data Type | Target RPO |
|-----------|------------|
| Configuration | 24 hours |
| Alert history | 24 hours |
| Metrics data | 7 days (acceptable loss) |

### DR Runbook

#### Immediate Response (0-15 minutes)

1. **Assess the damage**
   - Check service status: `systemctl status anubis`
   - Check logs: `journalctl -u anubis -f`
   - Identify failure type (hardware, software, network)

2. **Failover (if clustered)**
   - Verify leader election: `anubis necropolis`
   - Update DNS/load balancer if needed

3. **Notify stakeholders**
   - Send incident notification
   - Create incident ticket

#### Short-term Recovery (15-60 minutes)

1. **Restore service**
   - Apply appropriate recovery procedure
   - Verify functionality

2. **Validate data integrity**
   - Check souls: `anubis judge`
   - Verify alerts are firing
   - Test API endpoints

3. **Document incident**
   - Record timeline
   - Note any data loss

#### Long-term Recovery (1-24 hours)

1. **Root cause analysis**
   - Analyze logs
   - Identify prevention measures

2. **Implement fixes**
   - Apply patches
   - Update configuration

3. **Update DR plan**
   - Document lessons learned
   - Adjust RTO/RPO if needed

---

## Testing Backups

### Monthly Backup Verification

```bash
#!/bin/bash
# test-backup.sh

BACKUP_FILE="$1"
TEST_DIR="/tmp/anubis-backup-test-$$"

# Create test directory
mkdir -p "$TEST_DIR"

# Extract backup
tar -xzf "$BACKUP_FILE" -C "$TEST_DIR"

# Verify structure
for dir in souls channels rules workspaces; do
    if [ ! -d "$TEST_DIR/data/default/$dir" ]; then
        echo "ERROR: Missing $dir directory"
        exit 1
    fi
done

# Verify config
if [ ! -f "$TEST_DIR/anubis.yaml" ]; then
    echo "ERROR: Missing config file"
    exit 1
fi

# Validate JSON files
for f in $(find "$TEST_DIR" -name "*.json"); do
    if ! jq empty "$f" 2>/dev/null; then
        echo "ERROR: Invalid JSON: $f"
        exit 1
    fi
done

# Cleanup
rm -rf "$TEST_DIR"

echo "Backup verification passed: $BACKUP_FILE"
```

### Annual DR Drill

1. **Schedule maintenance window**
2. **Simulate complete failure** (stop all nodes)
3. **Execute DR runbook**
4. **Measure actual RTO vs target**
5. **Document gaps**
6. **Update procedures**

---

## Cloud-Specific Considerations

### AWS

```bash
# EBS Snapshot
aws ec2 create-snapshot \
    --volume-id vol-xxxxxxxx \
    --description "AnubisWatch backup $(date +%Y%m%d)"

# S3 Backup
aws s3 cp /backup/anubis/ \
    s3://my-anubis-backups/ \
    --recursive
```

### Azure

```bash
# Managed Disk Snapshot
az snapshot create \
    --resource-group my-rg \
    --name anubis-backup-$(date +%Y%m%d) \
    --source /subscriptions/xxx/resourceGroups/my-rg/providers/Microsoft.Compute/disks/anubis-data

# Blob Storage Backup
az storage blob upload-batch \
    --destination anubis-backups \
    --source /backup/anubis/
```

### GCP

```bash
# Persistent Disk Snapshot
gcloud compute disks snapshot anubis-data \
    --snapshot-names=anubis-backup-$(date +%Y%m%d) \
    --zone=us-central1-a

# GCS Backup
gsutil -m cp -r /backup/anubis/ gs://my-anubis-backups/
```

---

## Encryption

### Backup Encryption with GPG

```bash
# Encrypt backup
gpg --encrypt \
    --recipient backup-key@company.com \
    --trust-model always \
    --output anubis-backup-$(date +%Y%m%d).tar.gz.gpg \
    anubis-backup-$(date +%Y%m%d).tar.gz

# Decrypt for restore
gpg --decrypt \
    --output anubis-backup-20260405.tar.gz \
    anubis-backup-20260405.tar.gz.gpg
```

### Encryption at Rest

For sensitive data, enable storage encryption:

```yaml
# anubis.yaml
storage:
  path: "/var/lib/anubis"
  encryption:
    enabled: true
    key: "${ANUBIS_ENCRYPTION_KEY}"  # 32-byte key
```

---

## Monitoring Backup Health

### Backup Status Endpoint

Add to your monitoring:

```bash
#!/bin/bash
# check-backup-status.sh

BACKUP_DIR="/backup/anubis"
MAX_AGE_HOURS=25

# Find latest backup
LATEST=$(ls -t "$BACKUP_DIR"/anubis-backup-*.tar.gz 2>/dev/null | head -1)

if [ -z "$LATEST" ]; then
    echo "CRITICAL: No backups found"
    exit 2
fi

# Check age
BACKUP_AGE=$(( ($(date +%s) - $(stat -c %Y "$LATEST")) / 3600 ))

if [ "$BACKUP_AGE" -gt "$MAX_AGE_HOURS" ]; then
    echo "WARNING: Last backup is $BACKUP_AGE hours old"
    exit 1
fi

echo "OK: Last backup is $BACKUP_AGE hours old"
exit 0
```

---

## Checklist

### Pre-Deployment

- [ ] Backup script created and tested
- [ ] Backup storage configured
- [ ] Retention policy defined
- [ ] Encryption keys generated (if needed)
- [ ] Monitoring alerts configured

### Ongoing Operations

- [ ] Daily backups running successfully
- [ ] Monthly backup verification completed
- [ ] Quarterly DR drill conducted
- [ ] Annual DR drill with full failover

### Post-Incident

- [ ] Backup integrity verified
- [ ] Recovery procedure documented
- [ ] RTO/RPO metrics recorded
- [ ] DR plan updated

---

*Last updated: 2026-04-05*
