# Checking services with a TCP send/expect

The `tcp` check can speak a one-line protocol, which is enough to tell "the port
is open" from "the service answers". Set `tcp.send` (written to the socket after
connecting) and `tcp.expect_regex` (matched against the first line the service
sends back). `tcp.banner_match` is a case-insensitive substring match on the
same first line, and needs no `send` for services that greet first.

Only the first line (up to the first newline, at most a few KB) is read, so the
service must answer in one line. A service that needs a multi-step handshake
(PostgreSQL, MySQL, MongoDB) cannot be checked this way; use a plain TCP check
for those and watch the port.

## Redis (verified)

```json
{
  "name": "redis",
  "type": "tcp",
  "target": "redis.internal:6379",
  "weight": "30s",
  "tcp": { "send": "PING\r\n", "expect_regex": "^\\+PONG" }
}
```

Checked against a real Redis 7.4 container: a healthy server is `alive` with
banner `+PONG`; a wrong expectation reports "response did not match expected
pattern" and a closed port reports "connection refused", both `dead`.

A password-protected Redis answers `-NOAUTH ...` to `PING` until authenticated.
Do not put the password in `send`; use a Redis that allows `PING`
unauthenticated on a private interface, or fall back to a plain TCP check.

## Same shape for other one-line services (not verified here)

These follow the same pattern but were not run against the real service for
this page, so test them before relying on them:

| Service | `send` | `expect_regex` |
|---|---|---|
| Memcached | `version\r\n` | `^VERSION ` |
| SSH | (nothing; the server greets first) | use `banner_match: "SSH-2.0"` |

Private targets need `security.allow_private_targets` or `allowed_networks`;
see the SSRF notes in the configuration guide.
