#!/bin/bash
# Installs, upgrades and rolls back a real systemd service with install.sh and
# `anubis upgrade`. It changes the machine: run it only on a disposable one
# (CI runner, container with systemd), as root.
set -euo pipefail

cd "$(dirname "$0")/.."
[ "$(id -u)" -eq 0 ] || { echo "run as root" >&2; exit 1; }
if [ -e /etc/anubis ] || [ -e /var/lib/anubis ] || [ -e /usr/local/bin/anubis ]; then
    echo "AnubisWatch is already installed here; refusing to touch it" >&2
    exit 1
fi

WORK="$(mktemp -d)"
trap 'rm -rf -- "$WORK"' EXIT
fail() { echo "FAIL: $*" >&2; journalctl -u anubis --no-pager -n 40 >&2 || true; exit 1; }
installed() { /usr/local/bin/anubis version --json | sed -n 's/.*"version": "\(.*\)".*/\1/p'; }

for v in v90.0.0 v90.0.1; do
    go build -ldflags "-X main.Version=$v" -o "$WORK/$v" ./cmd/anubis
done
# A release that runs, damages the data and never serves.
cat > "$WORK/broken" <<'BROKEN'
#!/bin/sh
if [ "$1" = version ]; then echo '{"version": "v90.0.2"}'; exit 0; fi
echo damaged >> /var/lib/anubis/wal.log
exit 1
BROKEN
chmod +x "$WORK/broken"

export ANUBIS_ADMIN_PASSWORD='Install-Test-2026!'
ANUBIS_BINARY="$WORK/v90.0.0" bash install.sh
systemctl is-enabled --quiet anubis || fail "not enabled at boot"
[ "$(ps -o user= -C anubis | head -n 1 | tr -d ' ')" = anubis ] || fail "not running as the anubis user"
printf '%s\n' "$ANUBIS_ADMIN_PASSWORD" | anubis login --password-stdin
anubis watch https://example.com --name install-test
# The output is captured first: grep -q would close the pipe early and make
# the command fail under pipefail.
judged() {
    local out
    for _ in 1 2 3 4 5 6 7 8 9 10; do
        out="$(anubis judge 2>&1 || true)"
        case "$out" in *install-test*) return 0 ;; esac
        sleep 1
    done
    printf '%s\n' "$out" >&2
    return 1
}
judged || fail "the monitor is missing after installation"

ANUBIS_BINARY="$WORK/v90.0.1" bash install.sh
[ "$(installed)" = v90.0.1 ] || fail "running the installer again did not upgrade"
judged || fail "the monitor is missing after the upgrade"

if anubis upgrade --binary "$WORK/broken"; then fail "a broken release was accepted"; fi
[ "$(installed)" = v90.0.1 ] || fail "the broken release was not rolled back"
systemctl is-active --quiet anubis || fail "not running after the rollback"
judged || fail "the monitor is missing after the rollback"
if grep -q damaged /var/lib/anubis/wal.log; then fail "the data was not rolled back"; fi

anubis backup create --output "$WORK/live.json.gz" || fail "no backup while the server runs"
systemctl stop anubis
anubis backup create >/dev/null || fail "no backup while the server is stopped"
echo y | anubis restore "$WORK/live.json.gz" || fail "the live backup does not restore"
systemctl start anubis
for _ in $(seq 30); do anubis health >/dev/null 2>&1 && break; sleep 1; done
anubis health || fail "the service cannot use its data after commands run by root"
printf '%s\n' "$ANUBIS_ADMIN_PASSWORD" | anubis login --password-stdin
judged || fail "the monitor is missing after the restore"

echo "install, upgrade, rollback, backup and restore: ok"
