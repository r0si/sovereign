# 👑 Sovereign

**Self-hosted C/S command-and-control (C2) framework.** Built on a classic Cobalt Strike-style client/server architecture: a headless Go Teamserver (Linux/Windows) with embedded pure-Go SQLite (zero external database), operated from a native Windows Wails desktop client: <!--fact:tasks-->234<!--/fact--> implant task specs, 9 transports, a server-side payload factory and an AI copilot.

[![CI](https://github.com/r0si/sovereign/actions/workflows/ci.yml/badge.svg)](https://github.com/r0si/sovereign/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**English** · [中文](README.zh.md)

> ⚠️ **Authorized security testing only.** Hold explicit written permission from the system owner before using Sovereign against anything. See [LICENSE](LICENSE).

![Sovereign operations dashboard](docs/assets/screens/dashboard.png)

## Quick start

Build and run the headless Teamserver directly on your Linux VPS or Windows host — embedded SQLite requires no external database:

```bash
go build -o sovereign-server ./cmd/server
./sovereign-server
```

- **Windows Desktop Client:** build with `powershell -ExecutionPolicy Bypass -File scripts/build-desktop.ps1` (`dist/sovereign-desktop.exe`), then connect to `http://localhost:8000` or your remote Linux VPS Teamserver with the Teamserver password (`auth.default_password` in `config.yaml`, default `admin`).
- **TLS:** terminate in front of the Teamserver (reverse proxy) or enable `server.tls_enabled` in `config.yaml`; the desktop client supports self-signed SHA-256 certificate pinning (TOFU).
- **State:** SQLite database, payloads, plugins and logs are stored locally under `data/` and `logs/` next to the Teamserver binary.
- **Cross-compile Linux Teamserver on Windows:** set `GOOS=linux`, `GOARCH=amd64`, `CGO_ENABLED=0` and run `go build -o dist/sovereign-server ./cmd/server`.

## What's inside

| | |
|---|---|
| 🚀 **C/S architecture, zero external DB** | Headless Go Teamserver (Linux/Windows + pure-Go SQLite) paired with a lightweight Windows Wails v2 desktop client (TLS TOFU pinning, DPAPI profile store, native save dialogs & tray). |
| 🧬 **Payload factory** | EXE / DLL / PowerShell / ELF, XOR stagers, shellcode, Donut and one-liners, cross-compiled server-side. |
| 📡 **Transports** | HTTP(S), WSS, gRPC, mTLS, H2C, TCP, DNS, ICMP, SSH, plus SMB/TCP P2P and external C2. |
| 🤖 **AI copilot** | DeepSeek, OpenAI, Claude, Command Code or any OpenAI-compatible gateway, with tool calling. |
| 🛡️ **OPSEC** | Pre-flight rule engine, malleable traffic profiles, AMSI/ETW evasion and sleep masks. |
| 🧩 **Extensible** | <!--fact:plugins-->0<!--/fact--> drop-in plugins, a scripting engine, workflow automation and a full OpenAPI surface. |

<!--fact:tasks-->234<!--/fact--> task specs live in one registry consumed by both server and agent: access (shell, BOF, execute-assembly, token and credential operations), lateral movement (WMI, WinRM, PsExec, PTH, SOCKS5), persistence, evasion, collection and recon. The registry is exposed at `GET /api/tasks/specs`.

## Configuration

One YAML file: [config.example.yaml](config.example.yaml) is the reference; copy it to `config.yaml` (or let the Teamserver initialize it on first start) — the server fills in missing secrets and preserves the file across restarts. You can edit `config.yaml` directly or override values via `FORGEC2_*` environment variables (`FORGEC2_HOST`, `FORGEC2_PORT`, `FORGEC2_AI_API_KEY`, `FORGEC2_BEACON_KEY`, …). The knobs that matter on day one are `server.port` / `server.tls_enabled`, `auth.default_password`, `implant.default_interval` / `default_jitter`, `ai.provider` / `api_key` / `model`, and `rate_limit.login.*`.

## Requirements

Go <!--fact:go-->1.26<!--/fact--> for the headless Teamserver (Linux/Windows, pure Go with no CGO), Node <!--fact:node-->24.15.0<!--/fact--> to build the frontend bundle, and Windows 10/11 (Edge WebView2) to run the desktop client. `make build` emits the host server binary, `scripts/build-desktop.ps1` builds `dist/sovereign-desktop.exe`, and the test suites, gates and formatting rules are listed in the repository's agent instructions.

## Legal

Sovereign is for **authorized security testing only**. You must hold explicit written permission from the owner before using it against any system. See [LICENSE](LICENSE).
