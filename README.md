# 👑 Sovereign

**Self-hosted, open-source command and control (C2) that ships as a single binary.** <!--fact:tasks-->230<!--/fact--> implant tasks, 9 transports, an in-browser payload factory and an AI copilot — with signed releases and hot updates that roll back on failure. Built for authorized red team operations and adversary simulation.

Website: [https://r0si.github.io/sovereign/](https://r0si.github.io/sovereign/) · Source & releases: <https://github.com/r0si/sovereign/releases>

[![CI](https://github.com/r0si/sovereign/actions/workflows/ci.yml/badge.svg)](https://github.com/r0si/sovereign/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/r0si/sovereign)](https://github.com/r0si/sovereign/releases)
[![Downloads](https://img.shields.io/github/downloads/r0si/sovereign/total)](https://github.com/r0si/sovereign/releases)
[![Stars](https://img.shields.io/github/stars/r0si/sovereign)](https://github.com/r0si/sovereign/stargazers)
[![Contributors](https://img.shields.io/github/contributors/r0si/sovereign)](https://github.com/r0si/sovereign/graphs/contributors)
[![Last commit](https://img.shields.io/github/last-commit/r0si/sovereign)](https://github.com/r0si/sovereign/commits/main)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![Go 1.26](https://img.shields.io/badge/go-1.26-00ADD8?logo=go&logoColor=white)](go.mod)

**English** · [中文](README.zh.md) · [Quick start](#quick-start) · [Screenshots](#screenshots) · [Documentation](#documentation)

> ⚠️ **Authorized security testing only.** You must hold explicit written permission from the system owner before using Sovereign against anything. See [Legal](#legal).

![Sovereign operations dashboard](docs/assets/screens/dashboard.png)

## Live demo

[Open the read-only Sovereign demo](http://43.143.162.139:8000/) using username `demo` and password `SovereignDemo2026!`.

The public account has an isolated observer role with read-only Agent, listener, and task access. The gateway rejects business-data writes, Beacon endpoints, and WebSocket upgrades. The instance contains no production data. Because this temporary demo uses plain HTTP, do not enter any other credentials or sensitive information.

---

## Quick start

### Pull the container image

Use the published GHCR image; no local Go/Node toolchain or source build is required.
The image is a **multi-arch manifest**: `linux/amd64` (Intel/AMD) and `linux/arm64`
(Graviton, Ampere, Raspberry Pi), so `docker pull` picks the right leg on its own.

```bash
# a release (recommended): v2.7.2 and 2.7.2 both exist, plus :latest
docker pull ghcr.io/r0si/sovereign:2.7.2

# the rolling development build
docker pull ghcr.io/r0si/sovereign:edge
```

`edge` is a rolling development tag, not a stable release. Historical **release tags**
published the same image three ways: `vX.Y.Z`, `X.Y.Z` and `:latest`, each a
multi-arch manifest. For reproducible deployments, pin the image **digest**
(`docker pull ghcr.io/r0si/sovereign@sha256:…`) or a `sha-<commit>` tag.
If the package is private, authenticate with `docker login ghcr.io` using an account
with package access; never put a token directly in a command or configuration file.
Check what a tag actually resolves to with `docker buildx imagetools inspect
ghcr.io/r0si/sovereign:<tag>`.

### Build from source

The Go toolchain is pinned to **Go 1.26.11** in `go.mod` (`go 1.26.0` is the language
floor; the toolchain carries the standard-library security patches). The frontend needs
**Node 24.15+**. `make build` now emits the right binary name for the host OS, and
`make build-linux`, `make build-linux-arm64`, `make build-windows` and
`make build-darwin` cross-compile explicitly. Full details are in
[docs/DEPLOY.md](docs/DEPLOY.md).

The default container stack includes PostgreSQL 18 and seeds a writable
`/data/config.yaml` on first volume creation. Copy `.env.example` to `.env`, set
`DB_PASSWORD`, then run `docker compose up -d --build`. Generated secrets persist
in the `sovereign_data` volume. Bare binaries require an external PostgreSQL DSN.
See [docs/DEPLOY.md](docs/DEPLOY.md) for configuration and TLS details.

---

## What's inside

| | |
|---|---|
| 🚀 **One binary, everything inside** | React console, REST API and beacon endpoints served from one process on one port. PostgreSQL is the only supported production database; the default Compose stack includes it. |
| 🧬 **Payload factory** | EXE / DLL / PowerShell / ELF / macOS implants, XOR stagers, shellcode, Donut and one-liners, cross-compiled server-side. Custom icons and JPG double-extension disguise built in. |
| 📡 **Nine transports + P2P / external C2** | HTTP(S), WSS, gRPC, mTLS, H2C, TCP, DNS, ICMP and SSH — plus SMB/TCP P2P chaining, Discord/Slack external C2, and experimental QUIC/UDP. |
| 🤖 **AI copilot** | DeepSeek, OpenAI, Claude or any OpenAI-compatible model. Drive the engagement from chat with tool calling and a budget-aware context. |
| 🛡️ **OPSEC as a feature** | Pre-flight rule engine, malleable traffic profiles, AMSI/ETW evasion and sleep masks, with guard rails wired through the payload pipeline. |
| 🧩 **Extensible** | <!--fact:plugins-->0<!--/fact--> drop-in plugins, a JavaScript scripting engine, workflow automation and a complete OpenAPI surface. |

## Implant capabilities

<!--fact:tasks-->230<!--/fact--> task specs, defined once in a shared registry and consumed by both the teamserver and the agent:

- **Access** — shell, PowerShell, execute-assembly, BOF, PowerPick, PE/CLR loading, token steal/make/revert, credentials, mimikatz, kerberoast, DCSync
- **Lateral** — WMI, WinRM, PsExec, pass-the-hash, pass-the-ticket, SMB/TCP relay, SOCKS5, port forwarding, NTLM relay
- **Persistence** — registry, scheduled tasks, startup, WMI, services, COM hijack, IFEO
- **Evasion** — AMSI/ETW bypass, VEH unhooking, hardware breakpoints, sleep masks, sandbox detection
- **Surveillance** — screenshots, live screen, window-titled keylogging, recording, clipboard, remote input
- **Recon** — cookie export, VPN/WiFi credentials, port scanning, process tree, OS/domain discovery

Full per-task, per-OS matrix (including C-implant deltas): [docs/CAPABILITY_MATRIX.md](docs/CAPABILITY_MATRIX.md)

## Screenshots

![Sovereign sign-in](docs/assets/screens/login.png)

The console ships <!--fact:routes-->14<!--/fact--> routed pages: a live operations
The console ships <!--fact:routes-->13<!--/fact--> routed pages: a live operations
dashboard, the payload generator, agent detail (files, terminal, persistence,
screen, tokens), a token lab, malleable profiles, campaigns, phishing, BloodHound
ingestion and fifteen settings sections — in dark and light themes.

## Transports

| Transport | Status | Notes |
|---|---|---|
| HTTP(S) | Core | The default path for every platform |
| TCP | Core | Raw socket listener |
| DNS | Hardened | DoH/DoT fields, fragmented queries |
| WSS | Hardened | Persistent WebSocket, binary frames, ping |
| gRPC | Hardened | `grpcs://` TLS + keepalive; mTLS with a client CA |
| SSH | Experimental | Credentials and host-key pinning |
| ICMP | Hardened | Envelopes split across Echo payloads |
| UDP | Experimental | One datagram per beacon |
| QUIC | Experimental | TLS 1.3, ALPN `h3`/`fc2`, stream-framed |
| mTLS / H2C | Experimental | Selector only on the generate form |
| SMB P2P | Hardened | Windows named pipe / Unix socket |

Status values match [docs/CAPABILITY_MATRIX.md](docs/CAPABILITY_MATRIX.md), which
is the source of truth and is regenerated from the task registry.

## Supply chain & updates

GitHub Release publication has been retired. Historical releases remain available,
but pushing a version tag no longer publishes a new Release or triggers its former
container publishing chain. The verification notes below describe historical assets.

C2 infrastructure is a high-value target, so the release path is built to be checked rather than trusted:

- **Signed releases.** Every binary and archive ships with a `.sha256` and a detached Ed25519 `.sig`. Tag builds **fail closed** when the signing key is missing.
- **SBOM** attached to the release, next to the per-artifact checksums.
- **Verifiable hot updates.** The server downloads the matching asset, verifies checksum and signature, snapshots the database, restarts through a generated restarter, and records the outcome in `.update/last`. A boot that fails to come back healthy rolls back to the previous binary. Concurrent updates are refused with `409` and a lock file.
- **13 CI jobs** cover formatting and vet, golangci-lint (with gosec), govulncheck, gitleaks, the race detector, Windows agent-logic tests, fuzzing, the C-implant build, Docker, API smoke, agent E2E, the frontend gates and live E2E.
- **410 Go test files and 182 frontend test files**, plus OpenAPI contract checks, i18n key coverage and a byte-identical embedded-bundle check.

## How it compares

| | **Sovereign** | Sliver | Mythic | Havoc | Cobalt Strike |
|---|---|---|---|---|---|
| **Packaging** | One binary, embedded web UI | Server + CLI client | Docker Compose stack | Teamserver + Qt client | Java teamserver + desktop client |
| **Web console** | ✅ built in | ❌ | ✅ | ❌ (Qt desktop) | ❌ (desktop) |
| **Transports** | 9 built in + QUIC/UDP/SMB P2P | mTLS, WireGuard, HTTP(S), DNS | via installable C2 profiles | HTTP(S), SMB, External C2 | HTTP(S), DNS, SMB, TCP |
| **Payload builds** | Server-side cross-compile | Server-side Go compile | Per-agent containers | Teamserver | Artifact Kit add-on |
| **AI copilot** | ✅ | ❌ | ❌ | ❌ | ❌ |
| **Update path** | Signed, in-app, rolls back | Manual replace | `mythic-cli` check only | Manual | Vendor updater |
| **License** | MIT | GPL-3.0 | BSD-3-Clause | GPL-3.0 | Commercial |

*Structural comparison as of October 2026, taken from each project's public
documentation. It compares packaging and delivery, not tradecraft or detection
rates.*

## Architecture

```
                    ┌───────────────────────────────────────────────────────────────┐
   Operators ──────▶│ Sovereign — one binary, one port :8000                          │
                    │                                                               │
                    │    ┌──────────────┐  ┌──────────────┐  ┌───────────────────┐  │
                    │    │    Web UI    │  │   REST API   │  │      Beacon       │  │
                    │    │  React+Vite  │  │   Gin + WS   │  │     endpoints     │  │
                    │    │  (embedded)  │  │     + AI     │  │                   │  │
                    │    └──────────────┘  └──────────────┘  └───────────────────┘  │
                    │                                                               │
                    │ PostgreSQL · plugins · scripting · OPSEC rules             │
                    │ build queue ──▶ cross-compiled implants                       │
                    └───────────────────────────────┬───────────────────────────────┘
                                                    │
             HTTP(S) · WSS · gRPC · mTLS · H2C · TCP · DNS · ICMP · SSH
                                                    │
                    ┌───────────────────────────────▼───────────────────────────────┐
                    │ Windows / Linux / macOS implants (+ P2P)                      │
                    └───────────────────────────────────────────────────────────────┘
```

Deep dive: [ARCHITECTURE.md](ARCHITECTURE.md)

## Configuration

Everything lives in one YAML file — [config.example.yaml](config.example.yaml) is the reference:

| Key | Purpose |
|---|---|
| `server.port` / `server.tls_enabled` | Listen address and TLS termination (on by default, self-signed cert generated on first boot) |
| `server.allowed_origins` / `cookie_domain` | Cross-host and cross-domain deployment |
| `implant.default_interval` / `default_jitter` | Beacon cadence defaults |
| `ai.provider` / `api_key` / `model` | AI assistant backend |
| `rate_limit.login.*` | Auth brute-force protection |

Secrets (JWT, beacon key, loot/ext-c2/backup/credential/CSRF keys) are generated on
first boot and stored in the same file with `0600` permissions.

## Documentation

- [docs/DEPLOY.md](docs/DEPLOY.md) — deployment, TLS, reverse proxies, upgrades
- [docs/CAPABILITY_MATRIX.md](docs/CAPABILITY_MATRIX.md) — per-task, per-OS capability matrix
- [docs/COMMAND_REFERENCE.md](docs/COMMAND_REFERENCE.md) — task and command reference
- [ARCHITECTURE.md](ARCHITECTURE.md) — request paths, storage, build pipeline
- [docs/PLUGIN_AUTHORING.md](docs/PLUGIN_AUTHORING.md) — plugin manifest, tiers and signing
- [CONTRIBUTING.md](CONTRIBUTING.md) — build, test and release conventions
- [SECURITY.md](SECURITY.md) — vulnerability disclosure
- [docs/AUDIT_INTEGRITY.md](docs/AUDIT_INTEGRITY.md) — the audit hash chain: what it proves, and the verify/export/anchor workflow
- [CHANGELOG.md](CHANGELOG.md) — release history

## Legal

Sovereign is for **authorized security testing only**. You must have explicit
written permission from the owner before using it against any system. See
[LICENSE](LICENSE).

---

*Own your access. Control your narrative.*
