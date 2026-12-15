# 👑 Sovereign

**Self-hosted single-operator command-and-control (C2) framework.** A headless Go Teamserver (Linux/Windows) carries the REST/WebSocket API, beacon endpoints and embedded pure-Go SQLite (zero external database) under a single `admin` account, operated from a native Windows Wails desktop client: <!--fact:tasks-->234<!--/fact--> implant task specs, 9 transports, a server-side payload factory and an AI copilot.

[![CI](https://github.com/r0si/sovereign/actions/workflows/ci.yml/badge.svg)](https://github.com/r0si/sovereign/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**English** · [中文](README.zh.md)

> ⚠️ **Authorized security testing only.** Hold explicit written permission from the system owner before using Sovereign against anything. See [LICENSE](LICENSE).

![Sovereign operations dashboard](docs/assets/screens/dashboard.png)

## Quick start

Docker Compose brings everything up in one container with embedded SQLite — no external database to install:

```bash
docker compose up -d --build
```

- **Windows Desktop Client:** build with `powershell -ExecutionPolicy Bypass -File scripts/build-desktop.ps1` (`dist/sovereign-desktop.exe`), then connect to `http://localhost:8000` or your remote Linux VPS Teamserver using the single-operator `admin` account (default password `admin`, seeded from `auth.default_password`). The legacy browser Web UI has been removed.
- **TLS:** terminate in front of the Teamserver (reverse proxy) or enable `server.tls_enabled` in that config file; the desktop client supports self-signed SHA-256 certificate pinning (TOFU).
- **State:** database, payloads, plugins and logs live in the Compose volumes, so an upgrade is `docker compose pull && docker compose up -d`.
- **Artifacts:** pin a digest (`ghcr.io/r0si/sovereign@sha256:…`) for a reproducible deployment; `edge` is the rolling build. `docker compose up --build` builds the image from this tree, which is the only "release" this repository produces.

## What's inside

| | |
|---|---|
| 🚀 **C/S separated, zero external DB** | Headless Go Teamserver (Linux/Windows + pure-Go SQLite) paired with a lightweight Windows Wails v2 desktop client (TLS TOFU pinning, DPAPI profile store, native save dialogs & tray). |
| 🧬 **Payload factory** | EXE / DLL / PowerShell / ELF, XOR stagers, shellcode, Donut and one-liners, cross-compiled server-side. |
| 📡 **Transports** | HTTP(S), WSS, gRPC, mTLS, H2C, TCP, DNS, ICMP, SSH, plus SMB/TCP P2P and external C2. |
| 🤖 **AI copilot** | DeepSeek, OpenAI, Claude, Command Code or any OpenAI-compatible gateway, with tool calling. |
| 🛡️ **OPSEC** | Pre-flight rule engine, malleable traffic profiles, AMSI/ETW evasion and sleep masks. |
| 🧩 **Extensible** | <!--fact:plugins-->0<!--/fact--> drop-in plugins, a scripting engine, workflow automation and a full OpenAPI surface. |

<!--fact:tasks-->234<!--/fact--> task specs live in one registry consumed by both server and agent: access (shell, BOF, execute-assembly, token and credential operations), lateral movement (WMI, WinRM, PsExec, PTH, SOCKS5), persistence, evasion, collection and recon. The registry is exposed at `GET /api/tasks/specs`.

## Configuration

One YAML file: [config.example.yaml](config.example.yaml) is the reference, and the image copies it to `/data/config.yaml` inside the volume on first start — the server fills in the missing secrets there and keeps the file across restarts. Two ways to change a setting: edit that file in the volume, or pass the `FORGEC2_*` environment variables in `docker-compose.yml` (`FORGEC2_HOST`, `FORGEC2_PORT`, `FORGEC2_AI_API_KEY`, `FORGEC2_BEACON_KEY`, …), which win over the file. The knobs that matter on day one are `server.port` / `server.tls_enabled`, `implant.default_interval` / `default_jitter`, `ai.provider` / `api_key` / `model`, and `rate_limit.login.*`.

## Requirements

Docker with the Compose plugin for the headless Teamserver, and Windows 10/11 (Edge WebView2) for the desktop client. Working on the code itself additionally needs Go <!--fact:go-->1.26<!--/fact--> and Node <!--fact:node-->24.15.0<!--/fact-->; `make build` emits the host server binary, `scripts/build-desktop.ps1` builds `dist/sovereign-desktop.exe`, and the test suites, gates and formatting rules that run locally are listed in the repository's agent instructions.

## Legal

Sovereign is for **authorized security testing only**. You must hold explicit written permission from the owner before using it against any system. See [LICENSE](LICENSE).
