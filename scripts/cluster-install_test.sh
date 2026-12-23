#!/bin/bash
# Installs three servers with install.sh in systemd containers, makes them a
# cluster the way the deployment guide says, and stops the leader. The monitor
# that existed before the cluster must survive on the other two.
# Needs Docker and Go; everything it creates is named with its own prefix.
set -euo pipefail

cd "$(dirname "$0")/.."
PREFIX="anubis-cluster-test-$$"
IMAGE="anubis-systemd-test"
PASSWORD='Install-Test-2026!'
WORK="$(mktemp -d)"
NODES=()

cleanup() {
    local n
    for n in "${NODES[@]}"; do docker rm -f "$n" >/dev/null 2>&1 || true; done
    docker network rm "$PREFIX" >/dev/null 2>&1 || true
    rm -f -- "$WORK/anubis" "$WORK/Dockerfile" "$WORK/install.sh"
    rmdir -- "$WORK"
}
trap cleanup EXIT
fail() {
    echo "FAIL: $*" >&2
    local n
    for n in "${NODES[@]}"; do echo "== $n"; docker exec "$n" journalctl -u anubis --no-pager -n 25 -o cat || true; done >&2
    exit 1
}
on() { docker exec "${NODES[$1]}" bash -c "$2"; }
login() { on "$1" "echo '$PASSWORD' | anubis login --password-stdin >/dev/null"; }
# Runs a check every second, for at most 30 seconds.
eventually() {
    local _
    for _ in $(seq 30); do if "$@"; then return 0; fi; sleep 1; done
    return 1
}
ready() { [ "$(on "$1" "curl -s -o /dev/null -w '%{http_code}' localhost:8080/ready")" = 200 ]; }
lists() {
    local out
    out="$(on "$1" "anubis judge 2>&1" || true)"
    case "$out" in *"$2"*) return 0 ;; esac
    return 1
}

CGO_ENABLED=0 go build -ldflags "-X main.Version=v90.0.0" -o "$WORK/anubis" ./cmd/anubis
cp install.sh "$WORK/install.sh"
cat > "$WORK/Dockerfile" <<'DOCKERFILE'
FROM ubuntu:24.04
RUN apt-get update && apt-get install -y --no-install-recommends systemd ca-certificates curl iproute2
COPY anubis install.sh /root/
CMD ["/lib/systemd/systemd"]
DOCKERFILE
docker build -q -t "$IMAGE" "$WORK" >/dev/null
docker network create "$PREFIX" >/dev/null
for i in 0 1 2; do
    NODES+=("$PREFIX-$i")
    # The same host name on purpose: cloned servers must still get distinct IDs.
    docker run -d --name "$PREFIX-$i" --hostname server --network "$PREFIX" --privileged \
        --cgroupns=private --tmpfs /run --tmpfs /run/lock "$IMAGE" >/dev/null
done
for i in 0 1 2; do
    eventually on "$i" "systemctl list-units >/dev/null 2>&1" || fail "systemd did not start in container $i"
done

on 0 "cd /root && ANUBIS_ADMIN_PASSWORD='$PASSWORD' ANUBIS_BINARY=/root/anubis bash install.sh"
login 0
on 0 "anubis watch https://example.com --name before-cluster"
on 0 "anubis cluster init"
TOKEN="$(on 0 "anubis cluster token")"
for i in 1 2; do
    on "$i" "cd /root && ANUBIS_JOIN='$TOKEN' ANUBIS_BINARY=/root/anubis bash install.sh" || fail "node $i did not join"
done
# Before anything else touches the accounts: they are the first node's, even if
# a node that joined with accounts of its own gets the first login.
eventually login 2 || fail "the first node's account does not work on a node that joined"
login 0 || fail "the first node's own account stopped working"
on 0 "anubis watch https://example.org --name after-cluster"

on 0 "systemctl stop anubis"
for i in 1 2; do
    eventually ready "$i" || fail "node $i is not ready without the first node"
    eventually login "$i" || fail "the first node's account does not work on node $i"
    for monitor in before-cluster after-cluster; do
        eventually lists "$i" "$monitor" || fail "node $i has no monitor $monitor"
    done
done
on 0 "systemctl start anubis"
eventually ready 0 || fail "the first node did not come back"

echo "cluster install and leader loss: ok"
