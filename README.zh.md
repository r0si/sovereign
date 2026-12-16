# 👑 Sovereign

**自托管、单 EXE 架构的 C2 框架。** Teamserver、内嵌纯 Go SQLite、载荷工厂与 Windows Wails v2 控制台全部打包进同一个 Windows 可执行文件：没有独立服务端进程，没有账号也没有密码，打开即作战：<!--fact:tasks-->234<!--/fact--> 个植入体任务规格、9 种传输、服务端载荷工厂与 AI 副驾。

[![CI](https://github.com/r0si/sovereign/actions/workflows/ci.yml/badge.svg)](https://github.com/r0si/sovereign/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

[English](README.md) · **中文**

> ⚠️ **仅限授权安全测试。** 对任何系统使用前，必须持有目标所有者的明确书面许可。见 [LICENSE](LICENSE)。

![Sovereign 作战仪表盘](docs/assets/screens/dashboard.png)

## 快速开始

构建单个 Windows 可执行文件——Teamserver、控制台与内嵌 SQLite 都在其中：

```powershell
powershell -ExecutionPolicy Bypass -File scripts/build-desktop.ps1
```

- **运行：** 启动 `dist/sovereign-desktop.exe`。无需登录：进程内 Teamserver 把操作员控制台只绑定在回环地址上，打开即进入仪表盘。
- **远程访问（可选）：** 仍可用 `go build -o sovereign-server ./cmd/server` 构建无头服务端用于 VPS 部署（带登录流程）；Beacon 监听器仍可从其暴露的网络接收植入体。
- **状态：** SQLite 数据库、载荷、插件与日志保存在 `%APPDATA%\Sovereign\data` 下。
- **TLS：** 回环控制台使用自签名证书；Beacon 监听器遵循 `server.tls_enabled`，桌面端支持远程 Teamserver 的 SHA-256 证书指纹钉扎（TOFU）。

## 里面有什么

| | |
|---|---|
| 🚀 **单 EXE 架构、零外部数据库** | Teamserver、Wails v2 桌面控制台与纯 Go SQLite 打包在同一个 Windows 可执行文件中；操作面仅回环可访问，无账号无密码（支持 TLS TOFU 指纹钉扎、原生保存对话框与系统托盘）。 |
| 🧬 **载荷工厂** | EXE / DLL / PowerShell / ELF、XOR Stager、shellcode、Donut 与单行命令，服务端交叉编译。 |
| 📡 **传输** | HTTP(S)、WSS、gRPC、mTLS、H2C、TCP、DNS、ICMP、SSH，另有 SMB/TCP P2P 与外部 C2。 |
| 🤖 **AI 副驾** | DeepSeek、OpenAI、Claude、Command Code 或任意 OpenAI 兼容网关，支持工具调用。 |
| 🛡️ **OPSEC** | 预检规则引擎、Malleable 流量配置、AMSI/ETW 规避与 sleep mask。 |
| 🧩 **可扩展** | <!--fact:plugins-->0<!--/fact--> 个插件、脚本引擎、工作流自动化与完整的 OpenAPI 接口。 |

<!--fact:tasks-->234<!--/fact--> 个任务规格集中在一份注册表，服务端与植入体共用：访问（shell、BOF、execute-assembly、令牌与凭据操作）、横向（WMI、WinRM、PsExec、PTH、SOCKS5）、持久化、规避、采集与侦察。注册表通过 `GET /api/tasks/specs` 对外提供。

## 配置

单个 YAML 文件：[config.example.yaml](config.example.yaml) 即参考，复制为 `config.yaml`（或由 Teamserver 首次启动自动初始化）——服务端会自动补齐缺失密钥并在重启之间保留该文件。可直接编辑 `config.yaml`，或通过 `FORGEC2_*` 环境变量覆盖（`FORGEC2_HOST`、`FORGEC2_PORT`、`FORGEC2_AI_API_KEY`、`FORGEC2_BEACON_KEY` 等）。第一天最常用的配置项是 `server.port` / `server.tls_enabled`、`implant.default_interval` / `default_jitter`、`ai.provider` / `api_key` / `model`，以及 `rate_limit.beacon.*`。

## 环境要求

构建可执行文件仅需 Go <!--fact:go-->1.26<!--/fact-->（纯 Go 无 CGO）；前端资源构建需要 Node <!--fact:node-->24.15.0<!--/fact-->；桌面客户端需要 Windows 10/11（内置 Edge WebView2）。`scripts/build-desktop.ps1` 生成 `dist/sovereign-desktop.exe`，本地测试、门禁与格式化规则见仓库的 agent 说明。

## 法律声明

Sovereign 仅用于**授权的安全测试**。对任何系统使用前，必须取得所有者的明确书面许可。见 [LICENSE](LICENSE)。
