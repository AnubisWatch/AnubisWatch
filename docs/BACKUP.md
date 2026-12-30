# Backup and Recovery

## What to keep

| What | Where | Why |
|---|---|---|
| A backup archive | `anubis backup create` | monitors, channels, rules, status pages, journeys, dashboards, maintenance windows, incidents, user accounts |
| The settings | `/etc/anubis` | the config file and `anubis.env`; not part of the archive |
| The storage encryption key | your secret store | only if you set `ANUBIS_ENCRYPTION_KEY` or `storage.encryption` |

Keep copies on another machine. The archive is readable JSON with your channel
secrets and password hashes in it, even when the storage is encrypted: protect
it like the data directory, or encrypt it before it leaves the server
(`gpg --encrypt --recipient you@example.com anubis.json.gz`).

## Back up

Works while the server runs, on a single server and on any node of a cluster:

```bash
sudo anubis backup create --output /backup/                    # settings and accounts
sudo anubis backup create --output /backup/ --include-history  # and the last 7 days of results
sudo cp -a /etc/anubis /backup/
```

`--output` takes a directory (end it with `/` or create it first) or a file
name. Without it the archive stays in `/var/lib/anubis/backups`, on the disk you
want to be safe from; `anubis backup list` shows those. Look into any archive
with:

```bash
sudo anubis backup info /backup/<file>.json.gz
```

The running server writes the archive itself, asked through a Unix socket in
`<data>/control` that only root and the server's user can open. A change made
during the backup may or may not be in it. Login sessions, password-reset links
and open invitations are never included.

**Archives made before v0.5.7 lack the passwords and roles of every user
account except the administrator.** Make a new one after upgrading.

### Every night

`/etc/systemd/system/anubis-backup.service`:

```ini
[Unit]
Description=AnubisWatch backup
After=anubis.service

[Service]
Type=oneshot
ExecStart=/usr/local/bin/anubis backup create --output /backup/
ExecStart=/usr/bin/find /backup -name "anubis_backup_*.json.gz" -mtime +30 -delete
```

`/etc/systemd/system/anubis-backup.timer`:

```ini
[Unit]
Description=Nightly AnubisWatch backup

[Timer]
OnCalendar=*-*-* 02:00:00
Persistent=true

[Install]
WantedBy=timers.target
```

```bash
sudo mkdir -p -m 700 /backup
sudo systemctl daemon-reload
sudo systemctl enable --now anubis-backup.timer
sudo systemctl start anubis-backup && ls -l /backup    # try it once
```

A failed backup removes nothing, since the second command runs only after the
first succeeded. To hear about a backup that stopped running, add a heartbeat
monitor and let the service call its URL with a third
`ExecStart=/usr/bin/curl -fsS <heartbeat URL>`.

## Restore

### On the same server

```bash
sudo systemctl stop anubis
sudo anubis restore /backup/<file>.json.gz
sudo systemctl start anubis
```

Records in the archive replace those with the same ID; others are kept.
Everybody is signed out.

### On a new server

Install AnubisWatch, then restore into it:

```bash
curl -fsSL https://raw.githubusercontent.com/AnubisWatch/anubiswatch/main/install.sh | bash
sudo systemctl stop anubis
sudo anubis restore /backup/<file>.json.gz --allow-unsigned
sudo systemctl start anubis
```

`--allow-unsigned` is needed because the archive is signed with a key only the
old server had; use it for archives whose origin you know. To have the signature
checked instead, keep `/var/lib/anubis/backup.key` with your backups and export
its content as `ANUBIS_BACKUP_ENCRYPTION_KEY` for the restore. An archive that
was changed is always refused when the key is there.

A new server that has already made a backup has a key of its own, and refuses
the old server's archive even with `--allow-unsigned`. Use the old key as above,
or, if it is lost, move `/var/lib/anubis/backup.key` away first.

Signing in afterwards:

- Members use their passwords from the backup.
- The administrator uses the password the installer printed on the new server.
  A password in the config file that differs from the old server's wins over the
  one in the backup. If you copied the old `/etc/anubis/anubis.json`, the
  password is the one from the backup.
- Neither works? `sudo anubis admin reset-password`, with the server stopped.

Settings from the old config file, such as `security.allow_private_targets`,
must be set again unless you copied it.

Notifications that were waiting when the backup was made are sent after the
restore, and may repeat a message that was already delivered. For a rehearsal,
keep the server from reaching your real channels, or use `--skip-alerts`.

### A cluster

One lost node needs no backup: remove it with `sudo anubis banish <node-id>`
(`sudo anubis necropolis` lists them) and join a new one with the command that
`sudo anubis cluster token` prints on a remaining node.

If every node is lost, restore on one new server as above, then:

```bash
sudo anubis cluster init      # prints the command for the other servers
```

The servers that join receive the restored data and accounts. Do not restore an
archive into one node while the others run: they would not learn of it. Cluster
operation is experimental; see the
[production runbook](deployment/production-runbook.md) for restoring complete
data directories.

## Copy of the data directory

An exact copy, with all history and login sessions. The server must be stopped:

```bash
sudo systemctl stop anubis
sudo cp -a /var/lib/anubis "/backup/anubis-$(date +%Y%m%d-%H%M%S)"
sudo systemctl start anubis
```

Put it back the same way, into an empty `/var/lib/anubis`, with the same or a
newer version and the same encryption key. `anubis upgrade` makes such a copy
before every upgrade. A copy taken while the server runs, including a volume
snapshot, may miss the last writes. See
[Binary and Docker installation](deployment/binary-and-docker.md#backup-and-rollback)
for rolling back to an older version.

## Rehearse

A backup counts once it was restored. Every few months, restore the latest one
on a spare machine, sign in as a member, and compare the monitors, channels and
status pages. Note how long it took: that is your recovery time.
