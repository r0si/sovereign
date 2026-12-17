# Sovereign Qt 6 Widgets 原生桌面客户端重构设计文档

- **日期**：2026-12-17
- **状态**：待评审（Draft for Approval）
- **方案选择**：方案 A — **C++20 + Qt 6 Widgets** 瘦桌面客户端 + 复用现有 Go Teamserver（TLS REST + WebSocket 事件流）
- **目标平台**：Windows 10/11 (x64) 优先，代码保持 Qt 6 跨平台整洁（后续可扩展 Linux/macOS）

---

## 1. 背景与目标（Intent & Why）

Sovereign 当前桌面端基于 Wails v2 + React/WebView2（`desktop/` + `frontend/`），存在 WebView2 内存开销偏高、前端工程静态门禁与打包链沉重、难以发挥原生表格/停靠窗口/多显示器协作优势等问题。

本次重构采用**标准三层 C2 工程架构**（Go Teamserver 负责全部业务逻辑与状态持久化，Qt 6 Widgets 客户端作为纯原生瘦客户端），同时**彻底跳出传统黑底荧光 C2（Havoc / Cobalt Strike / 银狐）的陈旧视觉范式**，打造一套**浅色主题、高精度仪器/现代 IDE 风格**的原生桌面工作台。

### 1.1 目标（Goals）
1. **严格的前后端分离**：Qt 6 客户端不直连 SQLite、不保存业务真相，全部操作通过 Teamserver API 与 WebSocket 实时事件流完成。
2. **现代浅色原生 UI**：清爽、低疲劳、高信息密度的浅色视觉体系（Light-First Precision Workbench），兼顾键盘流与右键上下文效率。
3. **扛住 C2 硬需求**：
   - 万行级虚拟滚动表格（`QTableView` + `QAbstractTableModel` + `QSortFilterProxyModel`）
   - 多标签交互式终端（命令历史、自动补全、ANSI/等宽渲染、可拖出独立窗口）
   - 可停靠/多显示器工作区（`QDockWidget` + `QSplitter` 布局持久化）
   - 节点拓扑图（`QGraphicsView` 矢量场景，支持缩放、拖拽、右键操作）
   - 低延迟远程桌面与文件树/断点续传管理
4. **C/S 双模连接**：启动时通过连接器（Connection Dialog）支持连接**远程 Linux VPS 上的 `sovereign-server`**，也支持**一键拉起本机 `sovereign-server.exe`**（通过 `QProcess` 托管子进程，退出时优雅停止）。
5. **协议层可演进**：网络层隔离在 `client-qt/src/net/`，定义清晰的抽象服务接口；首期复用现有 Go Teamserver 的 TLS REST + WebSocket，未来若切换 gRPC + Protobuf + mTLS，仅替换网络适配层，UI 层零改动。
6. **平稳迁移**：在独立目录 `client-qt/` 并行开发；核心闭环验收通过后，再完整移除 `desktop/`（Wails）与 `frontend/`（React）。

### 1.2 非目标（Non-Goals）
- **不重写 Go Teamserver 核心业务**，也不在首期引入 C++ `grpc++` / `abseil` 重型依赖。
- **不引入 WebRTC / FFmpeg 原生媒体库**（远程桌面采用纯 Qt 6 JPEG 帧流 + 键鼠控制，保持零重型三方依赖）。
- **不照搬旧 Web 端的 25 个碎片化页面结构**，而是精简聚焦为 6 大核心工作域（明确保留 AI 控制台，刻意舍弃 Notifications、Integrations、Circuit Breaker、Domain Fronting 等低频外围页）。
- **不在首期支持暗色主题切换**（仅交互式终端提供浅色纸面/暗色石板可选切换，整体应用专注打磨一套极致的浅色主题）。
- **不在首期做多操作员 RBAC 界面与运行时多语言切换**（遵循当前单操作员模式；界面默认中文，代码层规范使用 `QObject::tr()` 预留后续国际化能力）。

### 1.3 反目标（Anti-Goals — 即使功能能跑也算失败）
- 出现任何阻塞 UI 主线程的网络请求、大文件读写或大日志拼接（界面掉帧/无响应）。
- 视觉退化为“原生 Qt 默认灰色丑界面”或“满屏黑底荧光字 + 混乱嵌套弹窗”。
- 出现客户端本地缓存与服务端状态长期不一致、断线重连后假死或状态错乱。

---

## 2. 技术方案对比与决策（Approaches）

| 方案 | 技术栈 | 核心取舍 | 结论 |
|---|---|---|---|
| **方案 A（已选）** | **C++20 + Qt 6 Widgets + 复用现有 TLS REST/WS** | 构建链干净（CMake + Ninja + Qt 6 SDK），零 gRPC C++ 编译痛点；直接复用现有全部 Go 后端与 `/ws` 事件推送；网络层抽离，后续可平滑升级 gRPC。 | **采用** |
| 方案 B | C++20 + Qt 6 Widgets + 新增 Go gRPC/Protobuf/mTLS | 协议强类型、最贴近 Sliver 终态，但需后端双维护一套 gRPC Service 且 Windows 下 QtGrpc/Protobuf 工具链与交付周期成倍增加。 | 延后至二期可选演进 |
| 方案 C | Python (PySide6) + REST/WS 或 gRPC | 原型最快，但非纯原生二进制、打包体积大、启动慢。 | 不采用 |

---

## 3. 视觉与交互设计（Light-First Precision Workbench）

### 3.1 浅色主题设计系统（QSS + `QPalette` + 自定义 `QStyledItemDelegate`）
- **核心设计原则**：克制的低饱和浅灰底 + 纯白卡片面 + 1px 清晰边框分层 + 精准留白，不靠厚重阴影和花哨渐变。
- **色板规范**（所有正文对比度 ≥ 4.5:1）：
  - 画布背景 `bg-canvas`：`#F7F8FA`
  - 表面/卡片/表格 `bg-surface`：`#FFFFFF`
  - 侧边栏/工具栏 `bg-chrome`：`#F1F3F6`
  - 边框 `border-subtle`：`#E5E7EB`，强调边框 `border-strong`：`#D1D5DB`
  - 文字：`text-primary` `#111827`、`text-secondary` `#4B5563`、`text-muted` `#6B7280`
  - 强调色（深钴蓝）：`accent` `#2563EB`，悬停 `#1D4ED8`，选中浅底 `#EFF6FF`
  - 语义胶囊（浅底 + 深字，圆角 4px）：
    - 在线/成功：`#ECFDF5` / `#047857`
    - 休眠/警告：`#FFFBEB` / `#B45309`
    - 离线/错误：`#FEF2F2` / `#B91C1C`
    - 高权限（SYSTEM/root）：`#EEF2FF` / `#4338CA`
- **字体**：
  - UI 正文：`Segoe UI Variable` / `Microsoft YaHei UI`（9.5pt / 10pt，支持 Windows 高 DPI 100%~200% 清晰缩放）
  - 等宽数据（IP、PID、Hash、终端、日志）：`Cascadia Mono` / `Consolas`（9.5pt）
- **图标**：统一内置 SVG 线性图标资源（Qt Resource `.qrc` + `Qt6::Svg`），按 DPI 动态着色渲染，拒绝模糊位图。

### 3.2 主窗口布局与信息架构
```text
┌────┬───────────────────────────────────────────────┬─────────────────┐
│    │ [顶部精简工具栏：当前视图标题 / 搜索过滤 / 主操作按钮]              │
│ 导 ├───────────────────────────────────────────────┼─────────────────┤
│ 航 │                                               │                 │
│ 轨 │   主内容区（例如：Sessions 虚拟滚动表格 /        │  右侧检查器抽屉  │
│ 56 │   QGraphicsView 拓扑图 / Listeners / Ops）    │  (320px,可收起)  │
│ px │                                               │  快速属性/快捷  │
│    ├───────────────────────────────────────────────┤  指令/Sleep调节   │
│ 6  │   底部可停靠多标签工作区 (QDockWidget)          │                 │
│ 域 │   [Shell: WIN-DC01] [Files: WIN-DC01] [Log]   │                 │
│    │   (支持拖拽停靠 / 拖出成独立多显示器窗口)         │                 │
├────┴───────────────────────────────────────────────┴─────────────────┤
│ 状态栏: ● 已连接 https://10.0.0.5:8000 (TLS) | WS 18ms | 12 在线 | 3 监听 │
└──────────────────────────────────────────────────────────────────────┘
```

### 3.3 六大一级工作域（精简聚焦基线，含 AI 控制台）
以下 6 大工作域即为 **Phase 5 下线旧 `frontend/` + `desktop/` 的完整功能验收基线**：

1. **总览（Overview）**：顶部 4 枚状态卡片（在线 Beacon、活跃 Listener、待执行任务、今日事件）+ 最近活跃会话速览 + 实时事件流。
2. **会话（Sessions — 核心主场）**：
   - 顶部一键切换 **列表视图（`QTableView`）** 与 **拓扑视图（`QGraphicsView`）**。
   - 表格支持多选批量操作、实时过滤（主机名/IP/用户/标签/状态）、自定义列显隐、右键完整操作菜单。
   - 单击行更新右侧检查器抽屉；双击行在底部工作区打开对应 Beacon 的 **交互式终端**（可再开文件浏览、进程树、纯 Qt 6 JPEG 帧流远程桌面/屏幕监控、持久化、Token、配置、流量标签页）。
3. **监听与载荷（Infra & Payloads）**：Tab 组织 Listeners 管理、Payload 生成器（含一键下载/复制下载 Cradle）、Malleable Profiles 配置。
4. **后渗透与战果（Ops & Loot）**：Tab 组织 Credentials、Loot/截屏库、BOF 执行管理、Pivoting（SOCKS/端口转发/代理链）、OPSEC 策略检查。
5. **事件与审计（Events & Audit）**：全局任务队列与回显搜索、实时系统事件流、防篡改审计链校验视图。
6. **AI 控制台与设置（AI & Settings）**：
   - **AI 控制台（必留核心）**：独立工作区布局（左侧会话列表 + 中央 SSE 流式 Markdown 对话视图 + 工具调用审批确认卡片/弹窗 + 底部快捷输入与关联 Beacon 上下文选择）；知识库管理与对话分支留作后续增强。
   - **设置**：Teamserver 全局设置、连接配置管理与本地 Server 托管设置。

> **明确舍弃的旧前端低频外围页**（不阻塞 Phase 5 下线）：Notifications 独立页、Integrations（Webhook/Slack 配置页）、Circuit Breaker 监控页、Domain Fronting / DNS 独立配置页。

### 3.4 高频交互细节与系统托盘
- **全局命令面板（`Ctrl+K`）**：无边框居中浮窗，支持模糊匹配 Beacon、跳转工作域、触发常用操作。
- **Beacon 交互终端**：默认采用与主界面一致的**浅色纸面终端**（`#FAFAFA` 底 + `#111827` 等宽字 + 蓝/绿/红语义高亮），工具栏提供一键切换暗色终端（`#1E2430`）；支持上下键历史、Tab 命令补全、输出搜索（`Ctrl+F`）、导出日志。
- **系统托盘与原生上线通知**（默认决策）：集成 `QSystemTrayIcon`，新 Beacon 上线时发送系统原生通知气泡；窗口关闭按钮默认最小化到托盘（保持与托管 `sovereign-server.exe` 在线），通过托盘菜单“退出”才执行完整退出并优雅停止子进程。
- **布局记忆**：退出时通过 `QSettings` 自动保存窗口几何、停靠面板位置、表格列宽与排序偏好。

---

## 4. 客户端软件架构（`client-qt/`）

### 4.1 目录结构
```text
client-qt/
├── CMakeLists.txt
├── CMakePresets.json          # MinGW-UCRT / MSVC / Release 预设
├── resources/
│   ├── resources.qrc
│   ├── styles/light.qss       # 浅色主题样式表
│   └── icons/                 # 统一 SVG 线性图标
├── src/
│   ├── main.cpp               # 高 DPI 初始化、主题加载、连接器启动、主窗体循环
│   ├── core/                  # 领域模型（纯数据结构，无 UI 依赖）
│   │   ├── models.h/.cpp      # Beacon, Task, Listener, Event, FileEntry, Credential...
│   │   └── app_state.h/.cpp   # 客户端内存状态仓库（由 WS 事件 + REST 同步驱动，发 Qt signals）
│   ├── net/                   # 网络与协议隔离层（未来切 gRPC 仅替换此目录）
│   │   ├── api_client.h/.cpp  # QNetworkAccessManager 封装：Login, CSRF 自动轮换, TLS/mTLS, 重试
│   │   ├── ws_client.h/.cpp   # QWebSocket 事件流：心跳保活、指数退避重连、出站缓冲
│   │   ├── server_launcher.h/.cpp # 可选托管本机 sovereign-server.exe 子进程（QProcess）
│   │   └── transport_iface.h  # 面向 UI/Store 的纯抽象服务接口
│   ├── models/                # Qt Model/View 数据模型
│   │   ├── beacon_table_model.h/.cpp  # 虚拟滚动高性能 QAbstractTableModel + FilterProxy
│   │   ├── task_table_model.h/.cpp
│   │   ├── file_tree_model.h/.cpp
│   │   └── event_list_model.h/.cpp
│   ├── ui/
│   │   ├── theme/             # ThemeTokens, LightPalette, PillDelegate, SvgIconProvider
│   │   ├── dialogs/           # ConnectDialog, CommandPalette, CreateListenerDialog, PayloadDialog...
│   │   ├── main_window.h/.cpp # QMainWindow + 导航轨 + 中心栈 + 底部 Dock + 右侧抽屉 + 状态栏
│   │   ├── views/             # 6 大工作域视图（Overview, Sessions, Topology, Infra, Ops, Events, Settings）
│   │   └── workspaces/        # Beacon 工作区标签页（Terminal, FileBrowser, ProcessTree, RemoteDesktop, Screen, Config）
│   └── tests/                 # Qt Test 单元测试（模型、过滤、协议解析、状态同步）
```

### 4.2 通信与认证契约（对接现有 Go Teamserver）
- **认证流程（远程模式）**：
  1. `POST /api/login`（携带用户名/密码）→ `QNetworkCookieJar` 保存会话 Cookie 与 `sovereign_csrf`。
  2. 立即 `GET /api/me` 验证会话并获取最新 CSRF Cookie。
  3. 所有 `POST/PUT/PATCH/DELETE` 请求自动从 CookieJar 提取 `sovereign_csrf` 写入 `X-CSRF-Token` 请求头。
  4. 支持自签 TLS 证书：首次连接展示 SHA-256 指纹供操作员确认并按主机持久化信任（TOFU）；支持配置客户端证书（`.p12` / PEM）用于 mTLS。
- **本机一键启动模式（Local Managed Mode，默认决策）**：
  - 连接器中点击“启动本机 Teamserver”：在 `%AppData%\Sovereign\`（无缝兼容现有配置与 SQLite 数据库）拉起 `sovereign-server.exe -local-loopback-noauth -config <cfg>`。
  - 服务端绑定 `127.0.0.1:0` 动态回环端口并通过 stdout/状态文件告知客户端实际端口；客户端探测 `/api/me` 就绪后免密直连；客户端完整退出时向子进程发送优雅终止信号并等待清理。
- **实时事件流（`/ws`）**：
  - 建立 `QWebSocket` 长连接，携带会话 Cookie；实现 60s 心跳、120s 超时检测、指数退避自动重连（上限 30s）。
  - 收到服务端推送帧后统一派发到 `AppState`，增量更新 `BeaconTableModel` / `TaskTableModel` / 终端输出流 / 拓扑节点状态，避免全量轮询。
- **远程桌面与大文件**：
  - **远程桌面/屏幕监控（已定：纯 Qt 6 JPEG 帧流）**：消费现有屏幕截图帧流接口（`/agents/:id/screen/start|stop` + 帧获取/WS 推送），在工作线程将 JPEG 解码为 `QImage` 后通过 queued signal 交给自定义 `ScreenCanvasWidget::paintEvent` 绘制，支持自适应缩放与键鼠坐标映射回传 `/api/agents/:id/input`；不引入 WebRTC/FFmpeg。
  - **文件上传/下载**：使用现有分片传输接口（`/agents/:id/transfers/*`），流式读写本地文件，不将大文件一次性加载到内存。

### 4.3 Go Teamserver 最小必要配合
现有 `cmd/server` 与 `internal/server/` 已覆盖 95%+ 能力；Phase 1 仅做一处最小增量补充：
- 给 `cmd/server/main.go` 增加 `-local-loopback-noauth` 与 `-console-listen` 标志：**严格校验**仅当 `console_listen` 为 `127.0.0.1` 回环地址时才允许调用 `srv.EnableNoAccountAuth()`（否则直接拒绝启动），同时在启动就绪时输出一行可解析的 `CONSOLE_LISTEN=http(s)://127.0.0.1:<port>` 供 `ServerLauncher` 读取。远程连接模式仍保持强制账号密码 + CSRF + TLS 认证。

---

## 5. 工具链、构建与 CI 策略

- **Qt 6 版本**：Qt **6.8 LTS**（MinGW 64-bit 或 MSVC 2022 64-bit，需包含模块：`Core`、`Gui`、`Widgets`、`Network`、`WebSockets`、`Svg`、`Test`）。
- **构建系统**：CMake ≥ 3.24 + Ninja + `CMakePresets.json`。
- **Windows 分发打包**：`scripts/build-qt-client.ps1` 一键编译 `sovereign-qt.exe`，调用 `windeployqt --release --no-translations --no-opengl-sw` 收集精简 Qt 运行时 DLL，并与 `sovereign-server.exe` 打包至 `dist/sovereign-qt/`（预计总体积 ~40–60 MB，无 WebView2 依赖）。
- **CI 集成**：在 `.github/workflows/ci.yml` 增加 `windows-qt-client` job（使用 `jurplel/install-qt-action` 安装 Qt 6.8 LTS），自动执行 CMake 编译 + `ctest`（Qt Test 单元测试）验证。
- **旧代码下线与 Go 静态门禁迁移策略（默认决策）**：
  - 阶段 1~4 期间保持 `desktop/`（Wails）与 `frontend/`（React）原封不动且 CI 全绿。
  - **Go 后端静态门禁保留**：当前寄居在 `frontend/scripts/` 和 `frontend/package.json` 的 ~20 项 Go 后端静态检查（`check:route-auth`、`check:tx-queries`、`check:error-sanitization`、`check:discarded-results`、`check:http-status`、`check:guarded-clients`、`check:goroutine-recovery`、`check:etag-impl` 等）在 Phase 5 必须先迁移至仓库根目录 `scripts/` 独立 Node runner（如 `node scripts/check-backend-gates.mjs`）并接入 CI；仅前端专属检查（bundle/contrast/tokens/nav-perms/envelope-reads）随 `frontend/` 一并退役。
  - 阶段 5 验收通过后，单独提交移除 `desktop/`、`frontend/`，同步更新 `README.md`、`AGENTS.md` 与 CI 工作流。

---

## 6. 里程碑规划概览（待设计批准后细化为实施计划）

- **Phase 0：工具链与骨架**：安装/配置 Qt 6.8 SDK，搭建 `client-qt/` CMake 工程、浅色主题 QSS/Palette、SVG 图标系统与主窗口壳层，跑通 `ctest`。
- **Phase 1：连接器与协议底座**：实现 `ApiClient`（Login/CSRF/TLS TOFU）、`WsClient`（重连/心跳）、`ServerLauncher`（一键本机启动）、`ConnectDialog` 与 `AppState`。
- **Phase 2：核心主场（Sessions + 交互终端 + 检查器）**：万行级虚拟滚动 `BeaconTableModel`、右侧检查器抽屉、底部可停靠多标签交互终端、右键菜单与 `Ctrl+K` 命令面板。
- **Phase 3：深度 Beacon 工作区与拓扑图**：文件浏览器（分片传输）、进程树、远程桌面与屏幕监控、节点拓扑图（`QGraphicsView`）、Beacon 配置/持久化/Token。
- **Phase 4：外围工作域补全**：Overview 总览、Listeners + Payload 生成器、Credentials/Loot/BOF/Pivoting、Events/Audit、AI 助手与 Settings。
- **Phase 5：打包验收与下线旧栈**：`build-qt-client.ps1`、`windows-qt-client` CI、端到端实测验收，随后移除 Wails + React 旧桌面端。

---

## 7. 留给实施阶段决定的细节（Left to the Builder）
- 具体 C++ 编译器选择（优先使用与 Qt 6.8 官方预编译包匹配的 **MinGW 13.1 64-bit** 或 **MSVC 2022 64-bit**，按本机安装结果定在 `CMakePresets.json` 中）。
- 各子表单（Listener 创建、Payload 生成参数、BOF 参数）的控件排布细节，遵循本文第 3 节浅色设计系统与表单对齐规范。
- 单元测试覆盖的具体 mock JSON 样例与断言细节。
