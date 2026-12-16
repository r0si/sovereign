# 👑 Sovereign

**Self-hosted, single-exe C2 framework.** The teamserver, embedded pure-Go SQLite, payload factory and Windows Wails v2 console all ship inside one Windows executable: no separate server process, no account and no password. Open the app and the console is ready to operate: <!--fact:tasks-->234<!--/fact--> implant task specs, 9 transports, a server-side payload factory and an AI copilot.

[![CI](https://github.com/r0si/sovereign/actions/workflows/ci.yml/badge.svg)](https://github.com/r0si/sovereign/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**English** · [中文](README.zh.md)

> ⚠️ **Authorized security testing only.** Hold explicit written permission from the system owner before using Sovereign against anything. See [LICENSE](LICENSE).

![Sovereign operations dashboard](docs/assets/screens/dashboard.png)

## Quick start

Build the single Windows executable — the teamserver, console and embedded SQLite are inside it:

```powershell
powershell -ExecutionPolicy Bypass -File scripts/build-desktop.ps1
```

- **Run:** launch `dist/sovereign-desktop.exe`. There is no login: the in-process teamserver binds the operator console to loopback, so opening the app goes straight to the dashboard.
- **Remote access (optional):** a headless server is still available for VPS deployments with a desktop-style login (`go build -o sovereign-server ./cmd/server`), and beacon listeners still accept implants from any network the listener exposes.
- **State:** SQLite database, payloads, plugins and logs live under `%APPDATA%\Sovereign\data`.
- **TLS:** the loopback console uses a self-signed certificate; beacon listeners honor `server.tls_enabled` and the desktop supports SHA-256 certificate pinning (TOFU) for remote teamservers.

## What's inside

| | |
|---|---|
| 🚀 **Single-exe architecture, zero external DB** | Teamserver, Wails v2 desktop console and pure-Go SQLite in one Windows executable; loopback-only operator plane with no account or password (TLS TOFU pinning, native save dialogs & tray). |
| 🧬 **Payload factory** | EXE / DLL / PowerShell / ELF, XOR stagers, shellcode, Donut and one-liners, cross-compiled server-side. |
| 📡 **Transports** | HTTP(S), WSS, gRPC, mTLS, H2C, TCP, DNS, ICMP, SSH, plus SMB/TCP P2P and external C2. |
| 🤖 **AI copilot** | DeepSeek, OpenAI, Claude, Command Code or any OpenAI-compatible gateway, with tool calling. |
| 🛡️ **OPSEC** | Pre-flight rule engine, malleable traffic profiles, AMSI/ETW evasion and sleep masks. |
| 🧩 **Extensible** | <!--fact:plugins-->0<!--/fact--> drop-in plugins, a scripting engine, workflow automation and a full OpenAPI surface. |

<!--fact:tasks-->234<!--/fact--> task specs live in one registry consumed by both server and agent: access (shell, BOF, execute-assembly, token and credential operations), lateral movement (WMI, WinRM, PsExec, PTH, SOCKS5), persistence, evasion, collection and recon. The registry is exposed at `GET /api/tasks/specs`.

## Configuration

One YAML file: [config.example.yaml](config.example.yaml) is the reference; copy it to `config.yaml` (or let the Teamserver initialize it on first start) — the server fills in missing secrets and preserves the file across restarts. You can edit `config.yaml` directly or override values via `FORGEC2_*` environment variables (`FORGEC2_HOST`, `FORGEC2_PORT`, `FORGEC2_AI_API_KEY`, `FORGEC2_BEACON_KEY`, …). The knobs that matter on day one are `server.port` / `server.tls_enabled`, `implant.default_interval` / `default_jitter`, `ai.provider` / `api_key` / `model`, and `rate_limit.beacon.*`.

## Requirements

Go <!--fact:go-->1.26<!--/fact--> to build the executable (pure Go, no CGO), Node <!--fact:node-->24.15.0<!--/fact--> to build the frontend bundle, and Windows 10/11 (Edge WebView2) to run the desktop client. `scripts/build-desktop.ps1` builds `dist/sovereign-desktop.exe`, and the test suites, gates and formatting rules are listed in the repository's agent instructions.

## Legal

Sovereign is for **authorized security testing only**. You must hold explicit written permission from the owner before using it against any system. See [LICENSE](LICENSE).
