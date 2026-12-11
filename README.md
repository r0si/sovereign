# 👑 Sovereign

**Self-hosted, open-source command and control (C2) that ships as one binary.** <!--fact:tasks-->234<!--/fact--> implant tasks, 9 transports, a server-side payload factory and an AI copilot — with signed releases and hot updates that roll back on failure.

[![CI](https://github.com/r0si/sovereign/actions/workflows/ci.yml/badge.svg)](https://github.com/r0si/sovereign/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**English** · [中文](README.zh.md) · [Quick start](#quick-start)

> ⚠️ **Authorized security testing only.** Hold explicit written permission from the system owner before using Sovereign against anything. See [LICENSE](LICENSE).

![Sovereign operations dashboard](docs/assets/screens/dashboard.png)

## Quick start

Docker is the supported deployment: the GHCR image is a multi-arch manifest (`linux/amd64`, `linux/arm64`) and the Compose stack brings PostgreSQL with it, so no local toolchain is needed.

```bash
cp .env.example .env   # set DB_PASSWORD
docker compose up -d --build
```

Pin a digest (`ghcr.io/r0si/sovereign@sha256:…`) or a release tag (`2.7.1`) for reproducible deployments; `edge` is a rolling build. The console listens on port 8000; TLS terminates in front of it (reverse proxy or `server.tls_enabled`). All state — database, payloads, plugins, logs — lives in the Compose volumes, so an upgrade is `docker compose pull && docker compose up -d`.

## What's inside

| | |
|---|---|
| 🚀 **One binary, one port** | React console, REST/WS API and beacon endpoints in a single process; PostgreSQL is the only production database. |
| 🧬 **Payload factory** | EXE / DLL / PowerShell / ELF, XOR stagers, shellcode, Donut and one-liners, cross-compiled server-side. |
| 📡 **Transports** | HTTP(S), WSS, gRPC, mTLS, H2C, TCP, DNS, ICMP, SSH, plus SMB/TCP P2P and external C2. |
| 🤖 **AI copilot** | DeepSeek, OpenAI, Claude, Command Code or any OpenAI-compatible gateway, with tool calling. |
| 🛡️ **OPSEC** | Pre-flight rule engine, malleable traffic profiles, AMSI/ETW evasion and sleep masks. |
| 🧩 **Extensible** | <!--fact:plugins-->0<!--/fact--> drop-in plugins, a scripting engine, workflow automation and a full OpenAPI surface. |

<!--fact:tasks-->234<!--/fact--> task specs live in one shared registry consumed by both teamserver and agent: access (shell, BOF, execute-assembly, token/credential operations), lateral movement (WMI, WinRM, PsExec, PTH, SOCKS5), persistence, evasion, surveillance and recon.

## Configuration

One YAML file: [config.example.yaml](config.example.yaml) is the reference. `server.port`/`tls_enabled`, `implant.default_interval`/`default_jitter`, `ai.provider`/`api_key`/`model`, `rate_limit.login.*`. Secrets are generated on first boot and stored `0600` in the same file.

The default login is `admin`/`admin`; `docker compose` mounts `config.yaml` from the repository root, and `auth.default_password` in it is the only place that credential is set.

## Legal

Sovereign is for **authorized security testing only**. You must hold explicit written permission from the owner before using it against any system. See [LICENSE](LICENSE).
