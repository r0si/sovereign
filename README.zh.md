# 👑 Sovereign

**一个二进制装下的自托管命令与控制平台。** <!--fact:tasks-->231<!--/fact--> 个植入体任务、9 种传输、服务端载荷工厂与 AI 副驾——发布产物签名可验证，热更新失败自动回滚。

[![CI](https://github.com/r0si/sovereign/actions/workflows/ci.yml/badge.svg)](https://github.com/r0si/sovereign/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

[English](README.md) · **中文** · [快速开始](#快速开始) · [文档](#文档)

> ⚠️ **仅限授权安全测试。** 对任何系统使用前，必须持有目标所有者的明确书面许可。见 [LICENSE](LICENSE)。

![Sovereign 作战仪表盘](docs/assets/screens/dashboard.png)

## 快速开始

### 容器

GHCR 镜像是多架构 manifest（`linux/amd64`、`linux/arm64`），Compose 栈自带 PostgreSQL，无需本地工具链。

```bash
cp .env.example .env   # 设置 DB_PASSWORD
docker compose up -d --build
```

可复现部署请固定摘要（`ghcr.io/r0si/sovereign@sha256:…`）或发行标签（`2.7.1`）；`edge` 是滚动构建。详见 [docs/DEPLOY.md](docs/DEPLOY.md)。

### 从源码

Go **1.26.11**（固定工具链）与 **Node 24.15+**。`make build` 生成当前系统二进制；`make build-linux`、`make build-linux-arm64`、`make build-windows`、`make build-darwin` 进行交叉编译。

```bash
make build && ./sovereign-server -config config.yaml
```

裸二进制需要在 `config.yaml` 中配置外部 PostgreSQL DSN。

## 里面有什么

| | |
|---|---|
| 🚀 **一个二进制、一个端口** | React 控制台、REST/WS API 与 Beacon 端点在同一个进程；生产环境仅支持 PostgreSQL。 |
| 🧬 **载荷工厂** | EXE / DLL / PowerShell / ELF / macOS、XOR Stager、shellcode、Donut 与单行命令，服务端交叉编译。 |
| 📡 **传输** | HTTP(S)、WSS、gRPC、mTLS、H2C、TCP、DNS、ICMP、SSH，另有 SMB/TCP P2P 与外部 C2。 |
| 🤖 **AI 副驾** | DeepSeek、OpenAI、Claude、Command Code 或任意 OpenAI 兼容网关，支持工具调用。 |
| 🛡️ **OPSEC** | 预检规则引擎、Malleable 流量配置、AMSI/ETW 规避与 sleep mask。 |
| 🧩 **可扩展** | <!--fact:plugins-->0<!--/fact--> 个插件、脚本引擎、工作流自动化与完整的 OpenAPI 接口。 |

<!--fact:tasks-->231<!--/fact--> 个任务规格集中在一份注册表，Teamserver 与植入体共用：访问（shell、BOF、execute-assembly、令牌/凭据操作）、横向（WMI、WinRM、PsExec、PTH、SOCKS5）、持久化、规避、监控与侦察。逐系统矩阵：[docs/CAPABILITY_MATRIX.md](docs/CAPABILITY_MATRIX.md) · 逐任务参考：[docs/COMMAND_REFERENCE.md](docs/COMMAND_REFERENCE.md)。

## 配置

单个 YAML 文件：[config.example.yaml](config.example.yaml) 即参考。`server.port`/`tls_enabled`、`implant.default_interval`/`default_jitter`、`ai.provider`/`api_key`/`model`、`rate_limit.login.*`。密钥在首次启动时生成，以 `0600` 权限写回同一文件。

## 文档

- [docs/DEPLOY.md](docs/DEPLOY.md) — 部署、TLS、反向代理、升级
- [ARCHITECTURE.md](ARCHITECTURE.md) — 请求路径、存储、构建流水线
- [docs/CAPABILITY_MATRIX.md](docs/CAPABILITY_MATRIX.md) — 逐任务、逐系统能力矩阵
- [docs/COMMAND_REFERENCE.md](docs/COMMAND_REFERENCE.md) — 任务与命令参考
- [docs/PLUGIN_AUTHORING.md](docs/PLUGIN_AUTHORING.md) — 插件清单、分级与签名
- [CHANGELOG.md](CHANGELOG.md) — 发布历史

## 法律声明

Sovereign 仅用于**授权的安全测试**。对任何系统使用前，必须取得所有者的明确书面许可。见 [LICENSE](LICENSE)。
