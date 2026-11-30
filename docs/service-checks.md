# Checking services with a TCP send/expect

The `tcp` check can speak a one-line protocol, which is enough to tell "the port
is open" from "the service answers". Set `tcp.send` (written to the socket after
connecting) and `tcp.expect_regex` (matched against the first line the service
sends back). `tcp.banner_match` is a case-insensitive substring match on the
same first line, and needs no `send` for services that greet first.

Only the first line (up to the first newline, at most a few KB) is read, so the
service must answer in one line. PostgreSQL and MySQL have their own handshake
(below). MongoDB and other multi-step protocols can only be watched with a plain
TCP check on the port.

## PostgreSQL and MySQL (`tcp.protocol`)

```json
{ "name": "orders-db", "type": "tcp", "target": "db.internal:5432",
  "tcp": { "protocol": "postgres" } }

{ "name": "app-mysql", "type": "tcp", "target": "db.internal:3306",
  "tcp": { "protocol": "mysql" } }
```

No credentials are stored and no query is run. The check proves the server is
up and speaking its protocol, which is more than an open port (a hung process
or a proxy with a dead backend still accepts connections). It does not prove
that your application's login works. `protocol` cannot be combined with `send`,
`expect_regex` or `banner_match`. The dashboard has a "Handshake" selector on TCP
souls.

- **PostgreSQL** sends an SSLRequest and expects the one-byte answer (`S` or
  `N`). `alive` either way; the judgment says whether TLS is offered.
- **MySQL** reads the server greeting (the judgment shows the server version),
  then logs in as the throwaway user `anubis_probe` with no password and treats
  "access denied" as proof the server ran authentication to the end. Refusals
  such as "too many connections" (1040) or a blocked host (1129) are `dead`.

Verified against real PostgreSQL 19 and MySQL 8.4 containers.

Side effects on the MySQL server, measured on 8.4: every probe adds one to the
`Aborted_connects` status counter, and, depending on `log_error_verbosity`,
leaves an "Access denied for user 'anubis_probe'" line in the error log. Probing
every 30 s or slower keeps both small. MySQL can also block a host after
`max_connect_errors` interrupted connections (the host cache); this was not
reproduced with 150 probes against the stock image, whose host cache is
off, or against one with the host cache enabled, so treat it as a documented
risk rather than a measured one: if probes start to be refused with error 1129,
run `FLUSH HOSTS` and raise `max_connect_errors` on that server.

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
