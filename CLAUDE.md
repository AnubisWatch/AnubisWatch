# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Overview

AnubisWatch is a single-binary uptime and synthetic monitoring platform written in Go that needs no external runtime services (database, broker, cache). It uses Egyptian mythology theming throughout the codebase.

## Common Commands

### Prerequisites

- Go 1.26+
- Node.js 22+ (for dashboard)
- Make (optional)

### Build
```bash
# Build the binary (requires dashboard built first due to Go embed)
make build
# Or directly: CGO_ENABLED=0 go build -ldflags "-s -w" -o bin/anubis ./cmd/anubis

# Build dashboard (React 19 + Tailwind 4, embedded in binary)
make dashboard
# Or directly: cd web && pnpm install --frozen-lockfile && pnpm run build:embed

# Dashboard dev server (hot reload)
make dashboard-dev
# Or directly: cd web && pnpm run dev

# Build everything (dashboard + binary)
make all

# Cross-compile for all platforms
make build-all

# Build Docker image
make docker
```

### Test
```bash
# Run all tests with race detection and coverage (takes ~2-3 minutes)
make test
# Or directly: go test -race -coverprofile=coverage.out ./...

# Run short tests only (skips long-running tests)
make test-short

# Run a single test by exact name
go test -race -run TestName ./path/to/package

# Run benchmarks (e.g., in internal/probe or internal/storage)
go test -bench=. -benchmem ./internal/probe

# Run integration tests (requires running server)
go test -v -tags=integration ./...
```

### Development
```bash
# Run in development mode (single node, uses ./configs/anubis.yaml)
make dev
# Or directly: go run ./cmd/anubis serve --single --config ./configs/anubis.yaml

# Run after building (uses bin/anubis)
make run

# Initialize default config
./bin/anubis init

# Quick-add a monitor (requires TARGET env var)
make watch TARGET=https://example.com

# Show current judgments
make judge

# Run with custom config
anubis serve --config ./configs/anubis.yaml

# Format code
make fmt

# Run linter
make lint

# Run go vet
make vet

# Download dependencies
make deps

# Update dependencies
make deps-update

# Tidy go modules
make tidy
```

### CLI Commands
```bash
# Show version
anubis version
anubis version --json    # JSON output

# Initialize configuration
anubis init

# Quick-add a monitor
anubis watch https://example.com --name "Example"

# Show current judgments
anubis judge

# Client commands read the server address and data dir from the same config
# file the server uses; ANUBIS_HOST/ANUBIS_PORT/ANUBIS_DATA_DIR override it.
anubis login [--email E] [--password-stdin]   # Save a session token for client commands
anubis logout
anubis admin reset-password [--email E]       # Recover the local admin (server stopped)

# Server management
anubis serve --single                    # Single node mode
anubis serve --config ./configs/anubis.yaml      # Custom config
anubis status                            # Show server status
anubis health                            # Server liveness (used as the compose healthcheck)
anubis agent --print|--once|...          # Host agent (Linux): push CPU/RAM/disk samples (internal/agent, ADR-010)
anubis logs -n 100 --follow              # Tail the log file (needs logging.output: file|both)
anubis config validate                   # Validate config
anubis config show [--reveal]            # Show current config (secrets masked by default)
anubis export souls|config               # Export to JSON on stdout
anubis souls export|import|add|remove    # Soul file management

# Backup & Restore
anubis backup create [--output ./backup.json.gz] [--include-history]
anubis backup list | info <file> | delete <file>
anubis restore <file>

# Cluster management
anubis necropolis              # Show cluster status
anubis summon 10.0.0.2:7946    # Add node to cluster
anubis banish jackal-02        # Remove node from cluster
```

## Architecture

### Egyptian Mythology Theming

| Term | Meaning | File Location |
|------|---------|---------------|
| **Soul** | A monitored target (HTTP endpoint, TCP port, etc.) | `internal/core/soul.go` |
| **Judgment** | A single check execution result | `internal/core/judgment.go` |
| **Verdict** | An alert decision based on judgment patterns | `internal/core/verdict.go` |
| **Jackal** | A probe node that performs health checks | `internal/probe/` |
| **Pharaoh** | The Raft leader in a cluster | `internal/raft/` |
| **Necropolis** | The distributed cluster | `internal/cluster/` |
| **Feather** | The embedded B+Tree storage engine (CobaltDB) | `internal/storage/engine.go` |
| **Ma'at** | The alert engine (goddess of truth) | `internal/alert/` |
| **Duat** | The WebSocket real-time layer | `internal/api/websocket.go` |
| **Journey** | Multi-step synthetic monitoring | `internal/journey/` |

### Dependency Injection

`cmd/anubis/server.go` → `BuildServerDependencies()` is the central DI function that wires everything:
Config → CobaltDB → Authenticator → AlertManager → ProbeEngine → JourneyExecutor → ClusterManager → Dashboard → StatusPage → MCPServer → RESTServer → WebSocket callback → gRPCServer

Adapter pattern bridges between packages: `probeStorageAdapter`, `restStorageAdapter`, `grpcStorageAdapter`, `grpcProbeAdapter`, `clusterAdapter`, `alertStorageAdapter`.

### Probe Engine

All checkers implement the `Checker` interface (`internal/probe/checker.go`):
```go
Type() core.CheckType
Judge(ctx context.Context, soul *core.Soul) (*core.Judgment, error)
Validate(soul *core.Soul) error
```
10 protocols registered via `CheckerRegistry`: HTTP, TCP, UDP, DNS, SMTP, IMAP, ICMP, gRPC, WebSocket, TLS — plus the `heartbeat` push monitor (`internal/probe/heartbeat.go`), whose checker never dials: it judges the replicated ping state (`{ws}/heartbeats/{soul}`) written by the public `/api/v1/heartbeat/:token[/start|/fail]` endpoints (`internal/api/heartbeat.go`) and returns `probe.ErrNoJudgment` while the deadline holds. Only the soul's owner judges; any node accepts pings.

Security: probes and alert channels share one SSRF policy (`internal/probe/ssrf.go`). Every checker and every alert dispatcher (HTTP and SMTP) dials through `probe.SafeDialContext`, which resolves once, checks every address and dials only a checked IP (DNS-rebinding safe). Blocked unless `security.allow_private_targets` / `allowed_networks` allow them: RFC 1918, loopback, link-local, CGNAT 100.64.0.0/10, 0.0.0.0/8, 192.0.0.0/24, documentation (192.0.2.0/24, 198.51.100.0/24, 203.0.113.0/24, 2001:db8::/32), benchmarking 198.18.0.0/15, 240.0.0.0/4, fc00::/7, fe80::/10, ::1. NAT64 (64:ff9b::/96), 6to4 (2002::/16) and IPv4-compatible addresses are judged by their embedded IPv4. Never allowed: cloud metadata (169.254.169.254, fd00:ec2::254), local-use NAT64 64:ff9b:1::/48, Teredo 2001::/32. Hex/octal/decimal IP spellings are parsed. Alert HTTP channels ignore HTTP(S)_PROXY; an explicit `alerting.proxy` URL is the opt-in for proxy-only egress.

### Storage Engine (Feather/CobaltDB)

In-memory B+Tree with configurable order (default 32, range 4–256), WAL for crash recovery, optional AES-256-GCM encryption. Keys are workspace-scoped (`{workspaceID}/souls/{soulID}`). Supports `Get`, `Put`, `Delete`, `List`, `PrefixScan`, `RangeScan`. Leaf node chaining enables efficient range scans. Storage is at `internal/storage/engine.go`.

### API Layer

Custom router (no third-party library) with parameterized routes (`:param` syntax). Middleware chain: logging → security headers → CORS → recovery → JSON validation → path param validation → rate limiting. Auth via `requireAuth()` (token) and `requireRole()` (RBAC); per-user rate limits are charged inside `requireAuth`. Client IP comes from `internal/api/client_ip.go` (X-Forwarded-For read right-to-left, only through `trusted_proxies`, which accepts CIDRs). The SPA and status-page fallbacks also get the security-header middleware (CSP `script-src 'self'`). Live WS/SSE streams close on logout/password change and re-check their token every 30s. 137 `router.Handle` registrations in `rest.go` (12 are deprecated aliases that answer with `Deprecation` + `Link`), most under `/api/v1/`. SSE fallback at `/api/v1/events`.

The OpenAPI spec is **`internal/api/openapi.yaml`** — a single document, embedded with `go:embed`, served as JSON at `/api/openapi.json`, as YAML at `/api/openapi.yaml`, and rendered by `/api/docs`. It covers every registered route; `TestOpenAPISpecCoversEveryRoute` and `TestOpenAPISpecHasNoPhantomOperations` fail the build if the spec and the router disagree in either direction. Add the operation in the same change that adds the route.

The dashboard's API types are generated from the spec into `web/src/api/schema.generated.ts` (`cd web && pnpm run gen:api`; never edit it by hand). CI runs `pnpm run check:api` and fails when the file is stale. When a generated type is wrong, fix the spec: `TestOpenAPIResponseSchemasMatchGoTypes` checks response schemas' properties, `required` and `nullable` against the Go structs.

### Authentication (`internal/auth/`)

Three authenticator implementations selected by `auth.type` in config. Local auth is multi-user: `internal/auth/users.go` holds the directory (accounts, per-workspace roles, invitations) in the same persisted/HA-shared state as sessions, and OIDC/LDAP provision their users into it; the members API is `internal/api/members.go`:
- **Local** (`local.go`) — bcrypt (cost 12), session persistence, brute-force protection (5 failures lock one account+client-IP pair for 15 min; 50 account-wide failures in 30 min start an exponential backoff capped at 15 min, skipping IPs that logged in successfully in the last 30 days, so a remote attacker cannot lock the admin out), password policy (12+ chars, 3 of 4 classes), timing-attack resistant enumeration prevention, password reset tokens (24h expiry)
- **OIDC** (`oidc.go`) — OpenID Connect with `.well-known` discovery, JWK caching (24h TTL), RSA/EC key support, full JWT validation (exp, nbf, iss, aud, azp), HMAC state for clusters, local auth fallback
- **LDAP** (`ldap.go`) — LDAP/Active Directory with StartTLS, service account search, DN/filter escaping (injection prevention), local auth fallback

All implementations use constant-time comparison for secrets and secure random token generation.

### Soul Status Values
- `alive` — Service healthy
- `dead` — Service failing
- `degraded` — Performance issues
- `unknown` — Not yet checked
- `embalmed` — Maintenance mode

### Check Types
`http`, `tcp`, `udp`, `dns`, `smtp`, `imap`, `icmp`, `grpc`, `websocket`, `tls`, `heartbeat` (push; no target)

## Configuration

Config files support JSON or YAML format. Default locations checked in order:
1. `./anubis.json`
2. `./configs/anubis.yaml`
3. `~/.config/anubis/anubis.json`
4. `/etc/anubis/anubis.json`

Environment variable expansion in config values: `${VAR}` and `${VAR:-default}` syntax.

Key environment variable overrides:
- `ANUBIS_CONFIG` — Config file path
- `ANUBIS_DATA_DIR` — Data directory (default: `storage.path`, else `/var/lib/anubis`)
- `ANUBIS_LOG_LEVEL` — Log level (debug, info, warn, error); overrides `logging.level`
- `ANUBIS_PORT` — Server port (default: 8443; `anubis init` writes 8080 or the next free port)
- `ANUBIS_SSRF_ALLOW_PRIVATE` — Same as `security.allow_private_targets: true`
- `ANUBIS_API_TOKEN` / `ANUBIS_TOKEN_FILE` — Token for client commands (default: the file `anubis login` writes)
- `ANUBIS_ENCRYPTION_KEY` — Storage encryption key, used verbatim (not hex-decoded); at least 16 bytes, 64 hex chars (`openssl rand -hex 32`) recommended. `<data>/encryption.keycheck` makes a wrong key refuse to start
- `ANUBIS_CLUSTER_SECRET` — Cluster shared secret (for HMAC validation)
- `ANUBIS_ADMIN_PASSWORD` — Initial admin password (only on first startup)

Default ports: server 8443, gRPC disabled (`server.grpc_port: 0`), cluster bind 0.0.0.0:7946.

Example config generation: `anubis init` creates `anubis.json` with sensible defaults, including
`logging.output: both` (stdout + `<storage.path>/logs/anubis.log`) and
`security.allow_private_targets: false`.

Probes and alert channels refuse private/loopback targets unless `security.allow_private_targets`
or `security.allowed_networks` allows them; a blocked soul records a `dead` judgment that names
the setting. Soul `weight`/`timeout` must be duration strings ("30s"); bare JSON numbers are
nanoseconds and are rejected below 1s / 1ms.

## Testing Guidelines

- All packages should maintain >80% test coverage
- Standard `testing` package only (no testify or assertion libraries)
- Table-driven tests for multiple scenarios
- `httptest.NewServer` for HTTP checker tests, `t.TempDir()` for storage tests
- Run with `-race` flag to detect race conditions
- Integration tests use `//go:build integration` tag
- Chaos tests (`internal/raft/chaos_test.go`) and load tests (`internal/probe/load_test.go`) run on main branch only in CI
- Benchmark tests available in probe, storage, and API packages
- Security tests (e.g., SSRF protection in `internal/probe/ssrf_test.go`) validate security controls

## Security Considerations

- SSRF protection: every probe and alert channel dials through the shared, rebinding-safe SSRF dialer
- Authentication: bcrypt cost 12, constant-time comparison, brute-force protection
- Storage: Optional AES-256-GCM encryption for data at rest
- Cluster: HMAC-signed messages, shared secret validation
- API: Rate limiting, input validation, CORS, security headers

## CI Pipeline

14 jobs in `.github/workflows/ci.yml` (all actions pinned by commit SHA):

| Job | What it gates |
|---|---|
| `test-backend` | `scripts/check-go-coverage.sh` — 80% statement minimum (measured ~86%) |
| `test-sqlite` | the application tests with `ANUBIS_STORAGE_ENGINE=sqlite` |
| `test-frontend` | eslint + Vitest; `web/vitest.config.ts` enforces 80% (measured ~98%) |
| `e2e-dashboard` | Playwright against a real `anubis` binary |
| `static-analysis` | golangci-lint, gosec, CodeQL SARIF upload |
| `script-validation` | `bash -n` on scripts/, script `--help` output, deployment-evidence dry run |
| `build` | Binary build verification, artifact upload |
| `chaos-tests` | Raft fault injection, gated on `ANUBIS_RUN_CHAOS_TESTS=1` (main only) |
| `load-tests` | Performance benchmarks (main only) |
| `benchmarks` | `go test -bench`, artifact upload |
| `integration-tests` | Full stack against the built binary |
| `helm-tests` | `helm lint` / template validation |
| `k8s-drill` | kind-based Kubernetes acceptance drill (main only) |
| `docker-security` | Trivy container scanning |

There is no separate `lint` or `security` job — both are folded into `static-analysis`.

Additional workflows: `docker-build.yml` (multi-arch images), `release.yml` (on `v*` tags: cross-platform binaries, checksums.txt, signed build provenance via `actions/attest-build-provenance`, GitHub release gated on the Trivy-scanned GHCR image). Workflows default to `contents: read`; jobs request write scopes individually.

## Dependencies

Direct Go dependencies (keep in sync with `go.mod` — these drift fast):
- `github.com/cenkalti/backoff/v5` — retry/backoff
- `github.com/coder/websocket` — WebSocket support
- `github.com/go-ldap/ldap/v3` — LDAP authentication
- `go.opentelemetry.io/otel` (+ `sdk`, `trace`, OTLP gRPC exporter, otelgrpc contrib) — tracing
- `golang.org/x/crypto` — bcrypt password hashing
- `golang.org/x/net` — extended networking
- `google.golang.org/grpc` — gRPC server
- `google.golang.org/protobuf` — protocol buffers
- `gopkg.in/yaml.v3` — YAML config parsing

Run `go list -m -f '{{.Path}} {{.Version}}' all` for current versions rather than
trusting a pinned list here.

Dashboard (web/):
- React 19, React Router DOM 7, Tailwind 4, Vite 8
- Recharts, Zustand 5, Lucide React icons
- Vitest 4 + React Testing Library for unit tests, Playwright for e2e
- Uses pnpm for package management

Module: `github.com/AnubisWatch/anubiswatch`
Go version: `go 1.26.0`, toolchain `go1.27.5` (see `go.mod`)


## Test sırasında RAM / /tmp disiplini

Bu makinede `/tmp` kök disktedir (ext4, tmpfs değil); testler orada büyük dosya bırakırsa paylaşılan disk dolar. Testleri çalıştırırken:

- Büyük çıktı, fixture, build cache, repro/benchmark verisini `/tmp` veya scratchpad'e yazma. Gerekirse proje içinde gitignore'lu bir dizin kullan.
- Geçici dosyaları test bitince sil (`t.TempDir()`, `afterAll` cleanup, `trap ... EXIT` vb.). Elle oluşturduğun `/tmp/...` dizinlerini işin sonunda kaldır.
- Testleri sınırsız paralel koşturma: `go test -p 2 -parallel 4`, `vitest --pool=forks --poolOptions.forks.maxForks=2`, `pytest -n 2`, `cargo test -j 2` gibi sınırla. Tüm paketleri tek seferde koşturmak yerine ilgili paketi/dosyayı seç.
- Bellek yiyebilecek işleri (fuzz, benchmark, yük testi, büyük veri üretimi) `ulimit -v` veya `systemd-run --user --scope -p MemoryMax=4G` ile sınırla ve boyutu küçük tut.
- Başlamadan `free -h; df -h /tmp` ile bak. `/tmp` %50'nin üzerindeyse veya boş RAM 4 GB'ın altındaysa önce temizle.
- Arka planda başlattığın test/sunucu/watch süreçlerini işin sonunda öldür.
