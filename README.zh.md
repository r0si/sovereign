# 👑 Sovereign

**自托管单兵命令与控制（C2）框架。** 无头 Go Teamserver（支持 Linux/Windows）提供 REST/WebSocket 接口、Beacon 端点与内嵌纯 Go SQLite 单文件数据库（单 `admin` 权限，零外部依赖），搭配原生 Windows Wails 桌面客户端进行作战操作：<!--fact:tasks-->234<!--/fact--> 个植入体任务规格、9 种传输、服务端载荷工厂与 AI 副驾。

[![CI](https://github.com/r0si/sovereign/actions/workflows/ci.yml/badge.svg)](https://github.com/r0si/sovereign/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

[English](README.md) · **中文**

> ⚠️ **仅限授权安全测试。** 对任何系统使用前，必须持有目标所有者的明确书面许可。见 [LICENSE](LICENSE)。

![Sovereign 作战仪表盘](docs/assets/screens/dashboard.png)

## 快速开始

Docker Compose 单容器即可直接启动，内嵌 SQLite，无需安装任何外部数据库：

```bash
docker compose up -d --build
```

- **Windows 桌面客户端：** 运行 `powershell -ExecutionPolicy Bypass -File scripts/build-desktop.ps1` 构建 `dist/sovereign-desktop.exe`，启动后在连接管理器中连接本机 `http://localhost:8000` 或远程 Linux VPS 上的 Teamserver（单兵 `admin` 账号，默认密码 `admin`，来自 `auth.default_password`）。原浏览器 Web 端已彻底移除。
- **TLS：** 在 Teamserver 前面终止（反向代理），或在该配置文件里开启 `server.tls_enabled`；桌面客户端支持自签名证书 SHA-256 指纹钉扎（TOFU）。
- **状态：** 数据库、载荷、插件与日志都在 Compose 卷里，升级就是 `docker compose pull && docker compose up -d`。
- **产物：** 需要可复现部署就固定摘要（`ghcr.io/r0si/sovereign@sha256:…`）；`edge` 是滚动构建。`docker compose up --build` 从本仓库树构建镜像，这也是本仓库唯一产出"发布物"的方式。

## 里面有什么

| | |
|---|---|
| 🚀 **C/S 分离、零外部数据库** | 无头 Go Teamserver（Linux/Windows + 纯 Go SQLite）搭配轻量 Windows Wails v2 桌面客户端（支持自签名 TLS 指纹钉扎、DPAPI 加密配置、原生保存对话框与系统托盘）。 |
| 🧬 **载荷工厂** | EXE / DLL / PowerShell / ELF、XOR Stager、shellcode、Donut 与单行命令，服务端交叉编译。 |
| 📡 **传输** | HTTP(S)、WSS、gRPC、mTLS、H2C、TCP、DNS、ICMP、SSH，另有 SMB/TCP P2P 与外部 C2。 |
| 🤖 **AI 副驾** | DeepSeek、OpenAI、Claude、Command Code 或任意 OpenAI 兼容网关，支持工具调用。 |
| 🛡️ **OPSEC** | 预检规则引擎、Malleable 流量配置、AMSI/ETW 规避与 sleep mask。 |
| 🧩 **可扩展** | <!--fact:plugins-->0<!--/fact--> 个插件、脚本引擎、工作流自动化与完整的 OpenAPI 接口。 |

<!--fact:tasks-->234<!--/fact--> 个任务规格集中在一份注册表，服务端与植入体共用：访问（shell、BOF、execute-assembly、令牌与凭据操作）、横向（WMI、WinRM、PsExec、PTH、SOCKS5）、持久化、规避、采集与侦察。注册表通过 `GET /api/tasks/specs` 对外提供。

## 配置

单个 YAML 文件：[config.example.yaml](config.example.yaml) 即参考，镜像首次启动时会把它复制成卷里的 `/data/config.yaml`——服务端在那里补齐缺失的密钥，并在重启之间保留该文件。改设置有两种方式：直接编辑卷里的这个文件，或在 `docker-compose.yml` 里传 `FORGEC2_*` 环境变量（`FORGEC2_HOST`、`FORGEC2_PORT`、`FORGEC2_AI_API_KEY`、`FORGEC2_BEACON_KEY` 等），环境变量优先于文件。第一天要动的开关是 `server.port` / `server.tls_enabled`、`implant.default_interval` / `default_jitter`、`ai.provider` / `api_key` / `model`，以及 `rate_limit.login.*`。

## 环境要求

无头 Teamserver 仅需 Docker 与 Compose 插件，桌面客户端需要 Windows 10/11（内置 Edge WebView2）。改动代码本身另需 Go <!--fact:go-->1.26<!--/fact--> 与 Node <!--fact:node-->24.15.0<!--/fact-->；`make build` 生成当前系统服务端二进制，`scripts/build-desktop.ps1` 生成 `dist/sovereign-desktop.exe`，本地跑的测试、门禁与格式化规则见仓库的 agent 说明。

## 法律声明

Sovereign 仅用于**授权的安全测试**。对任何系统使用前，必须取得所有者的明确书面许可。见 [LICENSE](LICENSE)。
