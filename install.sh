#!/bin/bash
# AnubisWatch installer for Linux and macOS.
#
#   curl -fsSL https://raw.githubusercontent.com/AnubisWatch/anubiswatch/main/install.sh | bash
#
# On Linux with systemd it installs and starts the "anubis" service (its own
# user, config in /etc/anubis, data in /var/lib/anubis). Run again, it upgrades
# that installation: the data is copied first and a version that does not come
# up is rolled back. Elsewhere it installs the binary only.
#
#   VERSION=v0.5.13             install this release instead of the latest
#   ANUBIS_NO_SERVICE=1         install the binary only
#   ANUBIS_ADMIN_PASSWORD=...   initial admin password (default: generated)
#   ANUBIS_JOIN=<token>         join a cluster ("anubis cluster token" prints it)
#   ANUBIS_BINARY=/path/anubis  install this file instead of downloading
#   ANUBIS_SKIP_CHECKSUM=1      do not verify the download (not recommended)

set -euo pipefail

REPO="AnubisWatch/anubiswatch"
BIN="/usr/local/bin/anubis"
CONFIG_DIR="/etc/anubis"
CONFIG="${CONFIG_DIR}/anubis.json"
DATA_DIR="/var/lib/anubis"
UNIT="/etc/systemd/system/anubis.service"
VERSION="${VERSION:-latest}"
WORK=""
SUDO=""

info() { printf '  %s\n' "$*"; }
ok() { printf '✓ %s\n' "$*"; }
die() { printf '✗ %s\n' "$*" >&2; exit 1; }
cleanup() { if [ -n "$WORK" ]; then rm -rf -- "$WORK"; fi; }
trap cleanup EXIT

fetch() { # url dest
    if command -v curl >/dev/null 2>&1; then
        curl -fsSL "$1" -o "$2"
    elif command -v wget >/dev/null 2>&1; then
        wget -q "$1" -O "$2"
    else
        die "curl or wget is required"
    fi
}

detect_platform() {
    case "$(uname -s)" in
        Linux) OS=linux ;;
        Darwin) OS=darwin ;;
        *) die "unsupported operating system: $(uname -s)" ;;
    esac
    case "$(uname -m)" in
        x86_64|amd64) ARCH=amd64 ;;
        arm64|aarch64) ARCH=arm64 ;;
        armv7l) ARCH=arm ;;
        *) die "unsupported architecture: $(uname -m)" ;;
    esac
}

sha256_of() {
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "$1" | awk '{print $1}'
    elif command -v shasum >/dev/null 2>&1; then
        shasum -a 256 "$1" | awk '{print $1}'
    else
        die "sha256sum or shasum is required to verify the download"
    fi
}

# get_binary puts the new binary at $WORK/anubis.
get_binary() {
    if [ -n "${ANUBIS_BINARY:-}" ]; then
        cp -- "$ANUBIS_BINARY" "$WORK/anubis"
    else
        if [ "$VERSION" = latest ]; then
            fetch "https://api.github.com/repos/${REPO}/releases/latest" "$WORK/release.json" \
                || die "could not look up the latest release"
            VERSION="$(sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' "$WORK/release.json" | head -n 1)"
            [ -n "$VERSION" ] || die "could not look up the latest release"
        fi
        local name="anubis-${OS}-${ARCH}"
        local base="https://github.com/${REPO}/releases/download/${VERSION}"
        info "Downloading ${VERSION} for ${OS}/${ARCH}"
        fetch "${base}/${name}.tar.gz" "$WORK/${name}.tar.gz" || die "download failed: ${base}/${name}.tar.gz"
        if [ "${ANUBIS_SKIP_CHECKSUM:-0}" = 1 ]; then
            info "Checksum verification skipped"
        else
            fetch "${base}/checksums.txt" "$WORK/checksums.txt" || die "could not download checksums.txt for ${VERSION}"
            local expected
            expected="$(awk -v f="${name}.tar.gz" '$2 == f || $2 == "*"f {print $1}' "$WORK/checksums.txt")"
            [ -n "$expected" ] || die "no checksum listed for ${name}.tar.gz"
            [ "$expected" = "$(sha256_of "$WORK/${name}.tar.gz")" ] || die "checksum mismatch for ${name}.tar.gz"
            ok "Checksum verified"
        fi
        tar -xzf "$WORK/${name}.tar.gz" -C "$WORK" "$name"
        mv -- "$WORK/${name}" "$WORK/anubis"
    fi
    chmod 0755 "$WORK/anubis"
    "$WORK/anubis" version --json >/dev/null || die "the binary does not run on this machine"
}

need_root() {
    if [ "$(id -u)" -ne 0 ]; then
        command -v sudo >/dev/null 2>&1 || die "run this as root (sudo is not available)"
        SUDO=sudo
    fi
}

install_binary() {
    $SUDO mkdir -p "$(dirname "$BIN")"
    $SUDO install -m 0755 "$WORK/anubis" "${BIN}.new"
    $SUDO mv -f -- "${BIN}.new" "$BIN"
    ok "Installed ${BIN}"
}

has_systemd() { [ "$OS" = linux ] && [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; }

write_unit() {
    cat > "$WORK/anubis.service" <<'UNIT'
# Installed by install.sh as /etc/systemd/system/anubis.service.
# Change settings with "systemctl edit anubis" or in /etc/anubis/anubis.env;
# this file is replaced by the installer.
[Unit]
Description=AnubisWatch uptime monitoring
Documentation=https://github.com/AnubisWatch/anubiswatch
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=anubis
Group=anubis
Environment=ANUBIS_CONFIG=/etc/anubis/anubis.json
Environment=ANUBIS_ARGS=
# Optional: ANUBIS_CLUSTER_SECRET, ANUBIS_ENCRYPTION_KEY, ANUBIS_ARGS ...
EnvironmentFile=-/etc/anubis/anubis.env
# Runs as root: commands such as "sudo anubis restore" leave root's files.
ExecStartPre=+/bin/chown -Rh anubis:anubis /var/lib/anubis
ExecStart=/usr/local/bin/anubis serve $ANUBIS_ARGS
WorkingDirectory=/var/lib/anubis
Restart=always
RestartSec=5
TimeoutStopSec=60

# ICMP checks and ports below 1024.
AmbientCapabilities=CAP_NET_RAW CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_RAW CAP_NET_BIND_SERVICE
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
ReadWritePaths=/var/lib/anubis
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
UNIT
    $SUDO install -m 0644 "$WORK/anubis.service" "$UNIT"
}

install_service() {
    if ! id anubis >/dev/null 2>&1; then
        $SUDO useradd --system --home-dir "$DATA_DIR" --no-create-home --shell /usr/sbin/nologin --user-group anubis
        ok "Created the anubis user"
    fi
    $SUDO install -d -m 0750 -o root -g anubis "$CONFIG_DIR"
    $SUDO install -d -m 0700 -o anubis -g anubis "$DATA_DIR"
    if $SUDO test -e "$CONFIG"; then
        info "Keeping the existing ${CONFIG}"
    else
        # init prints the login with the generated password.
        INIT_OUTPUT="$($SUDO env ANUBIS_ADMIN_PASSWORD="${ANUBIS_ADMIN_PASSWORD:-}" ANUBIS_DATA_DIR= "$BIN" init --output "$CONFIG")"
        LOGIN="$(printf '%s\n' "$INIT_OUTPUT" | sed -n 's/^Login: //p')"
        ok "Created ${CONFIG}"
    fi
    $SUDO chown root:anubis "$CONFIG"
    $SUDO chmod 0640 "$CONFIG"
    write_unit
    $SUDO systemctl daemon-reload
    $SUDO systemctl enable --quiet anubis
    $SUDO systemctl start anubis

    local tries=0
    until $SUDO env ANUBIS_CONFIG="$CONFIG" "$BIN" health >/dev/null 2>&1; do
        tries=$((tries + 1))
        [ "$tries" -lt 30 ] || die "the service did not come up; see: journalctl -u anubis"
        sleep 1
    done
    ok "The anubis service is running and starts at boot"
}

upgrade_service() {
    info "An installation exists: upgrading it"
    $SUDO "$WORK/anubis" upgrade --binary "$WORK/anubis" --target "$BIN"
}

main() {
    printf '⚖️  AnubisWatch installer\n\n'
    LOGIN=""
    detect_platform
    WORK="$(mktemp -d)"
    get_binary
    need_root

    if ! has_systemd || [ "${ANUBIS_NO_SERVICE:-0}" = 1 ]; then
        [ -z "${ANUBIS_JOIN:-}" ] || die "ANUBIS_JOIN needs the systemd service"
        install_binary
        printf '\nNext:\n  anubis init     # creates ./anubis.json and prints the login\n  anubis serve\n'
        return
    fi
    if [ -e "$UNIT" ] && [ -x "$BIN" ]; then
        [ -z "${ANUBIS_JOIN:-}" ] || die "already installed; use: sudo anubis cluster join <token>"
        upgrade_service
        return
    fi

    install_binary
    install_service
    if [ -n "${ANUBIS_JOIN:-}" ]; then
        # Not an argument: other users could read it in the process list.
        printf '%s\n' "$ANUBIS_JOIN" | $SUDO env ANUBIS_CONFIG="$CONFIG" "$BIN" cluster join -
        LOGIN=""
    fi
    local port host
    port="$($SUDO sed -n 's/^ *"port": *\([0-9]*\).*/\1/p' "$CONFIG" | head -n 1)"
    host="$(hostname -I 2>/dev/null | awk '{print $1}')"
    printf '\nDashboard:  http://%s:%s\n' "${host:-localhost}" "${port:-8080}"
    if [ -n "$LOGIN" ]; then
        printf 'Login:      %s\n' "$LOGIN"
        printf '\nSave this password: it is not shown again.\n'
    fi
    printf '\nThe dashboard is served over plain HTTP on every interface. Put it behind a\n'
    printf 'TLS proxy or a firewall before using it across an untrusted network.\n'
    printf '\n  Status:   sudo anubis status\n  Logs:     sudo journalctl -u anubis -f\n  Upgrade:  sudo anubis upgrade\n  Config:   %s\n' "$CONFIG"
}

main "$@"
