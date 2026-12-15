# 👑 Sovereign

**自托管 C/S 架构命令与控制（C2）框架。** 采用类似 Cobalt Strike 的经典 C/S 分离架构：无头 Go Teamserver（支持 Linux/Windows，内嵌纯 Go SQLite，零外部数据库），搭配原生 Windows Wails 桌面客户端进行作战操作：<!--fact:tasks-->234<!--/fact--> 个植入体任务规格、9 种传输、服务端载荷工厂与 AI 副驾。

[![CI](https://github.com/r0si/sovereign/actions/workflows/ci.yml/badge.svg)](https://github.com/r0si/sovereign/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

[English](README.md) · **中文**

> ⚠️ **仅限授权安全测试。** 对任何系统使用前，必须持有目标所有者的明确书面许可。见 [LICENSE](LICENSE)。

![Sovereign 作战仪表盘](docs/assets/screens/dashboard.png)

## 快速开始

在 Linux VPS 或 Windows 主机上直接编译并启动无头 Teamserver，内嵌 SQLite，无需安装任何外部数据库：

```bash
go build -o sovereign-server ./cmd/server
./sovereign-server
```

- **Windows 桌面客户端：** 运行 `powershell -ExecutionPolicy Bypass -File scripts/build-desktop.ps1` 构建 `dist/sovereign-desktop.exe`，启动后在连接管理器中填写本机 `http://localhost:8000` 或远程 Linux VPS 的 Teamserver 地址与连接密码（配置项 `auth.default_password`，默认 `admin`）。
- **TLS：** 在 Teamserver 前面终止（反向代理），或在 `config.yaml` 中开启 `server.tls_enabled`；桌面客户端支持自签名证书 SHA-256 指纹钉扎（TOFU）。
- **状态：** SQLite 数据库、载荷、插件与日志均保存在 Teamserver 同级目录的 `data/` 与 `logs/` 下。
- **在 Windows 上交叉编译 Linux Teamserver：** 设置 `GOOS=linux`、`GOARCH=amd64`、`CGO_ENABLED=0` 后执行 `go build -o dist/sovereign-server ./cmd/server`。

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

单个 YAML 文件：[config.example.yaml](config.example.yaml) 即参考，复制为 `config.yaml`（或由 Teamserver 首次启动自动初始化）——服务端会自动补齐缺失密钥并在重启之间保留该文件。可直接编辑 `config.yaml`，或通过 `FORGEC2_*` 环境变量覆盖（`FORGEC2_HOST`、`FORGEC2_PORT`、`FORGEC2_AI_API_KEY`、`FORGEC2_BEACON_KEY` 等）。第一天最常用的配置项是 `server.port` / `server.tls_enabled`、`auth.default_password`、`implant.default_interval` / `default_jitter`、`ai.provider` / `api_key` / `model`，以及 `rate_limit.login.*`。

## 环境要求

无头 Teamserver 仅需 Go <!--fact:go-->1.26<!--/fact-->（支持 Linux/Windows，纯 Go 无 CGO）；前端资源构建需要 Node <!--fact:node-->24.15.0<!--/fact-->；桌面客户端需要 Windows 10/11（内置 Edge WebView2）。`make build` 生成当前系统服务端二进制，`scripts/build-desktop.ps1` 生成 `dist/sovereign-desktop.exe`，本地测试、门禁与格式化规则见仓库的 agent 说明。

## 法律声明

Sovereign 仅用于**授权的安全测试**。对任何系统使用前，必须取得所有者的明确书面许可。见 [LICENSE](LICENSE)。
