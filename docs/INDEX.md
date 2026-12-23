# AnubisWatch — Documentation Index

> **Complete guide to AnubisWatch documentation**
> **Version:** 1.0.0

---

## Quick Links

| Document | Description | Location |
|----------|-------------|----------|
| **README.md** | Getting started, features, quick start | [Root](../README.md) |
| **CHANGELOG.md** | Release notes and version history | [Root](../CHANGELOG.md) |
| **CONTRIBUTING.md** | How to contribute to AnubisWatch | [Root](../CONTRIBUTING.md) |
| **ARCHITECTURE.md** | System architecture and design | [Root](../ARCHITECTURE.md) |
| **ARCHITECTURE_REVIEW.md** | Current boundaries, failure modes, evidence and prioritized roadmap | [docs/](ARCHITECTURE_REVIEW.md) |
| **PRODUCT_RELEASE_PLAN.md** | Standalone product scope, ordered work and release acceptance | [docs/](PRODUCT_RELEASE_PLAN.md) |
| **deployment/binary-and-docker.md** | Supported standalone binary and Docker installation | [docs/deployment/](deployment/binary-and-docker.md) |
| **deployment/host-agent.md** | `anubis agent`: CPU/memory/disk monitoring of a server | [docs/deployment/](deployment/host-agent.md) |
| **service-checks.md** | Redis, Memcached and other one-line services with TCP `send`/`expect_regex` | [docs/](service-checks.md) |
| **deployment/guide.md** | Server install, upgrades and three-node cluster (systemd); Docker and K8s examples | [docs/deployment/](deployment/guide.md) |
| **deployment/production-runbook.md** | Production deploy, smoke, and rollback runbook | [docs/deployment/](deployment/production-runbook.md) |

---

## Core Documentation

### For Users

| Document | Description | Location |
|----------|-------------|----------|
| **CONFIGURATION.md** | Complete `anubis.yaml` reference | [docs/](CONFIGURATION.md) |
| **openapi.yaml** | REST API specification (OpenAPI 3.0.3) | [internal/api/openapi.yaml](../internal/api/openapi.yaml) |
| **deployment/guide.md** | Deployment guide | [docs/deployment/](deployment/guide.md) |
| **deployment/production-runbook.md** | Production deploy, smoke, and rollback runbook | [docs/deployment/](deployment/production-runbook.md) |
| **PRODUCTION_READINESS.md** | Security audit, code quality, and operational readiness report | [docs/](PRODUCTION_READINESS.md) |
| **TROUBLESHOOTING.md** | Common issues and solutions | [docs/](TROUBLESHOOTING.md) |

### For Developers

| Document | Description | Location |
|----------|-------------|----------|
| **CONTRIBUTING.md** | Contribution guidelines | [Root](../CONTRIBUTING.md) |
| **ARCHITECTURE.md** | Architecture overview | [Root](../ARCHITECTURE.md) |
| **openapi.yaml** | API specification for client generation | [internal/api/openapi.yaml](../internal/api/openapi.yaml) |
| **RELEASE_TEMPLATE.md** | GitHub Release template | [.github/](../.github/RELEASE_TEMPLATE.md) |
| **docs/adr/** | Architecture Decision Records | [docs/adr/](adr/) |

### For Design/Branding

| Document | Description | Location |
|----------|-------------|----------|
| **WEBSITE.md** | anubis.watch landing page content | [docs/](WEBSITE.md) |

---

## Documentation by Topic

### Getting Started

1. **README.md** — Quick start and overview
2. **deployment/guide.md** — Installation options
3. **CONFIGURATION.md** — Configuration guide
4. **deploy/README.md** — Deployment assets and examples

### Configuration

1. **CONFIGURATION.md** — Full configuration reference
2. **configs/anubis.yaml** — Example configuration
3. **openapi.yaml** — API schema definitions

### Deployment

1. **deployment/guide.md** — Deployment methods
2. **deployment/production-runbook.md** — Production promotion and rollback
3. **docker-compose.yml** — Docker Compose examples
4. **deploy/helm/anubiswatch/** — Helm chart

### Development

1. **CONTRIBUTING.md** — How to contribute
2. **ARCHITECTURE.md** — Architecture overview
3. **openapi.yaml** — API specification
4. **RELEASE_TEMPLATE.md** — Release process
5. **docs/adr/** — Architecture Decision Records

### Operations

1. **CONFIGURATION.md** — Configuring AnubisWatch
2. **deployment/guide.md** — Production deployments
3. **deployment/production-runbook.md** — Smoke tests and rollback
4. **CHANGELOG.md** — Version history

---

## Documentation Standards

### Format

- **Markdown** for all documentation
- **YAML** for configuration examples
- **OpenAPI 3.0.3** for API specification

### Style Guide

- Use **bold** for emphasis
- Use `code` for inline code, commands, and file paths
- Use code blocks with language specification
- Use tables for structured data
- Use links for cross-references

### Naming Conventions

- **File names:** UPPERCASE.md for root docs, lowercase.md for subdirectories
- **Directories:** lowercase with hyphens (e.g., `alert-channels`)
- **Code files:** snake_case.go for Go, kebab-case.ts for TypeScript

---

## Missing Documentation (TODO)

| Document | Priority | Description |
|----------|----------|-------------|
| CLI Reference | High | Complete CLI command reference |
| Protocol Guides | Medium | Deep-dive into each protocol checker |
| FAQ | Low | Frequently asked questions |
| Tutorial Series | Medium | Step-by-step tutorials |
| Detailed deployment and data-flow diagrams | Medium | Expand the system view in ARCHITECTURE.md where operationally useful |

---

## Documentation Maintenance

### When to Update

- **On every feature addition:** Update README, CONFIGURATION, openapi.yaml
- **On every bug fix:** Update CHANGELOG if user-impacting
- **On every release:** Update CHANGELOG, create GitHub Release
- **On every breaking change:** Update CHANGELOG, add migration guide

### Review Cycle

- **Monthly:** Review all docs for accuracy
- **Per-release:** Full documentation audit
- **As-needed:** Fix typos, clarify confusing sections

---

## Support

- **GitHub Issues:** https://github.com/AnubisWatch/anubiswatch/issues
- **GitHub Discussions:** https://github.com/AnubisWatch/anubiswatch/discussions
- **Discord:** https://discord.gg/anubiswatch
- **X/Twitter:** https://x.com/AnubisWatch

---

**⚖️ The Judgment Never Sleeps**