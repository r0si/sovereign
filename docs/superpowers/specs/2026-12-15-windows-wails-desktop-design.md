# Sovereign Windows Wails 桌面客户端与无头 Teamserver 重构设计

- **日期**：2026-12-15
- **状态**：待审阅（Draft）
- **范围**：Project 级架构重构

---

## 1. 意图与背景（Intent & Why）

Sovereign 当前是单兵（单 `admin` 权限、纯 Go SQLite）C2 框架，采用“Go 服务端内嵌 React/Vite SPA”的 Web 控制台形态。该形态存在三个痛点：

1. **服务端暴露面与维护负担**：Teamserver 部署在公网 Linux VPS 上时，内嵌 SPA 增加了服务端体积、静态资源暴露面，以及跨平台 `internal/webdist/dist` 字节一致校验（Windows vs Linux）的维护成本。
2. **浏览器作为操作员控制台的局限**：浏览器受限于 CORS、Cookie SameSite、自签名 HTTPS 证书拦截、无法使用系统原生文件对话框/托盘/原生通知，也不便集中管理多个远程 Teamserver 连接与本地凭据。
3. **实战 C/S 分离需求**：单兵操作员工作站通常是 **Windows**，而 Teamserver 与植入体仍需部署和运行在 **Linux**（及跨平台）环境中。

本次重构将 Sovereign 正式转为 **C/S 分离架构**：
- **客户端**：仅支持 **Windows** 的 **Wails v2（Go + Edge WebView2）** 桌面应用，复用现有 `frontend/`（React + Vite）。
- **服务端（Teamserver）**：彻底移除 Web UI（无头化），保留 Linux/Windows 跨平台编译与纯 Go SQLite，专注提供 Operator API/WebSocket 平面与 C2 监听/植入体管理。
- **植入体（Implant）**：保留原有跨平台（含 Linux/Windows）支持，不受本次重构影响。

---

## 2. 目标、非目标与反目标

### Goals（首期必须达成）
1. **独立 Windows Wails v2 客户端（`desktop/`）**：编译为轻量 Windows `.exe`（使用系统内置 Edge WebView2），不污染根 `go.mod` 和 Linux 服务端构建。
2. **启动连接管理器**：支持新增、编辑、删除、切换多个 Teamserver 配置（名称、URL、可选备注、TLS 验证策略：系统 CA / 信任指定 SHA-256 指纹 TOFU / 跳过验证），敏感数据通过 Windows DPAPI 加密持久化。
3. **透明本地代理层**：在 Wails Go 进程内提供仅监听 `127.0.0.1` 随机端口的反向代理，完整支持 `/api/*`（含文件上传/下载、SSE 流）与 `/ws` 双向 WebSocket，保持现有前端 `api.ts`、`wsContext.tsx`、Cookie/CSRF 与单测几乎零侵入。
4. **首期 Windows 原生体验**：
   - 将浏览器导出/下载（`frontend/src/lib/download.ts`）接入 Wails 原生 `SaveFileDialog` 落盘；
   - 系统托盘常驻（最小化到托盘、显示/隐藏主窗口、退出）与 Beacon 上线 Windows 原生桌面通知（可在设置页开关）。
5. **Teamserver 彻底无头化与 Web Demo 下线**：
   - 删除 `internal/webdist/`、服务端 `SetStaticFS` / SPA 静态资源托管、`scripts/build-embedded.ps1`、`scripts/check-webdist.mjs`、`.github/workflows/webdist-export.yml`；
   - 一并下线并移除 `deploy/demo/`（公网只读 Web Demo）及相关验收项；
   - 精简 `Dockerfile`（移除前端 Node 构建阶段）；
   - 更新 `frontend/package.json` 门禁、`ci.yml` 及相关文档。

### Non-Goals（首期不做）
- 不支持 macOS / Linux 桌面客户端。
- 不做多窗口弹出独立 Beacon 终端、不做单实例多标签同时连接多个 Teamserver。
- 不做自定义无边框标题栏重绘（使用 Windows 原生窗口框架 + 现有应用内侧边栏/顶栏）。
- 不重写现有 React 前端业务逻辑或将其改为纯 Go Bindings 替代 HTTP/WS。
- 不改变 Teamserver 现有的认证协议（Session Cookie + CSRF 双提交）或数据库 Schema。

### Anti-Goals（避免出现的失败形态）
- **污染 Linux 构建**：根 `go.mod` 引入 Wails 或 Windows GUI 依赖，导致 Linux CI / Docker 构建变慢或失败。
- **弱化静态门禁**：为了过 CI 随意删减非 `webdist` 相关的安全门禁（如 `check:route-auth`、`check:gate-parity`）或降低测试覆盖率底线。
- **破坏前端单测**：让前端强依赖 `window.go` 全局对象导致 Vitest / Playwright 无法在无 Wails 环境下运行。
- **明文落盘密码或凭证**：把远程 Teamserver 密码明文写进 JSON 配置文件。

---

## 3. 约束条件（Constraints）

- **工具链**：Go `1.26`（`toolchain go1.26.12`）、Node `>= 24.15`、Windows 10/11 Edge WebView2 Runtime、Wails v2 CLI。
- **数据库**：Teamserver 仅使用纯 Go SQLite（`github.com/glebarez/sqlite`），无 CGO。
- **安全与权限**：单 `admin` 权限模型；Teamserver 的 `server.console_enabled` 与 `server.console_listen` 继续保留，用于控制 Operator API / WebSocket 平面是否启用及是否独立监听（只是不再托管 SPA 静态文件）。
- **本地验证约束**：Windows 开发机不执行本地 `go test` / `*.test.exe`（由 CI 执行），本地验证使用 `gofmt`、`go vet`、`go build`、`npm run check`、`npm run test`、`npm run lint`、`npx tsc --noEmit` 和 Wails 桌面构建。

---

## 4. 方案对比与选型（Approaches）

| 方案 | 核心做法 | 权衡 | 结论 |
|---|---|---|---|
| **方案一：独立模块 `desktop/`（Wails v2）+ 本地 Go 透明代理** | 在 `desktop/` 建独立 Go 模块承载 Wails v2；Go 层在 `127.0.0.1:<随机端口>` 提供 HTTP/SSE/WS 透明代理；原生能力走 Wails Bindings；根模块彻底删除 `webdist` | 现有前端 `api.ts`/`wsContext.tsx`/SSE/单测几乎零改动；天然解决远程自签名 TLS 指纹校验与 CORS/Cookie；零污染 Linux Teamserver 构建。代价是多维护一个轻量 `desktop/go.mod` | **已选定** |
| 方案二：同根 `go.mod` + `cmd/desktop` + 前端直连远程 Teamserver | 不拆 `go.mod`，前端改造为跨域直连 `https://<vps>:8000` | WebView2 拦截自签名 HTTPS 证书无法优雅做 TOFU；需大改服务端鉴权为 Bearer Token + CORS；根 `go.mod` 混入 Wails 依赖影响 Linux 构建 | 放弃 |
| 方案三：独立模块 `desktop/` + 全量 Wails Go Bindings 替代 HTTP/WS | 前端弃用 `fetch`/`WebSocket`，全改为调用 Go Binding 方法和事件 | 需重写 `api.ts`、`typed-api.ts`、`wsContext.tsx`、SSE 流及大量单测，成本高 5 倍以上且收益低 | 放弃 |

---

## 5. 架构与详细设计

### 5.1 仓库与模块布局

```text
forgec2/
├── cmd/server/                 # 纯无头 Teamserver（移除 webdist 与 SetStaticFS）
├── internal/
│   ├── server/                 # 保留 API/WS/Listeners/consoleEnabled；移除 static_assets.go 与 SPA 托管
│   └── ...                     # 删除 internal/webdist/
├── frontend/                   # 现有 React + Vite 前端（唯一前端源码，构建产物 frontend/out）
│   └── src/
│       ├── lib/desktopBridge.ts   # 新增：Wails 运行时检测与安全降级封装
│       ├── lib/download.ts        # 改造：桌面端走原生 SaveFileDialog，非桌面端保留 Blob 下载
│       └── pages/ConnectPage.tsx  # 新增：桌面端连接管理器页面
└── desktop/                    # 新增：独立 Windows-only Wails v2 模块
    ├── go.mod                  # 独立模块 github.com/r0si/sovereign/desktop
    ├── wails.json              # 指向 ../frontend 构建命令与输出
    ├── main.go                 # //go:build windows — Wails 应用入口、托盘与窗口生命周期
    ├── app.go                  # 暴露给前端的 Wails Bindings（连接管理、文件保存、通知、托盘设置）
    ├── proxy.go                # 127.0.0.1 随机端口反向代理（HTTP + SSE + WebSocket + TLS TOFU）
    ├── profiles.go             # Teamserver 连接配置模型与 Windows DPAPI 加密存储
    ├── tls.go                  # 远端证书探测、SHA-256 指纹计算与自定义 VerifyPeerCertificate
    ├── tray_windows.go         # Windows 系统托盘与原生通知封装
    └── build/                  # Windows 应用图标、manifest、打包资源
```

> **前端产物嵌入方式（Builder 决策点已收敛）**：`desktop/` 通过 `//go:embed all:frontend_dist`（由构建脚本同步 `frontend/out` 到 `desktop/frontend_dist`，并加入 `.gitignore` 不提交构建产物到 Git）嵌入静态资源，彻底告别之前把 `internal/webdist/dist` 提交进 Git 仓库的痛点。

### 5.2 本地透明代理与连接切换机制（`desktop/proxy.go`）

1. **启动与监听**：
   - Wails 启动时，`proxy.go` 监听 `127.0.0.1:0`（OS 分配空闲端口）并记录实际端口 `proxyURL = http://127.0.0.1:<port>`。
   - **架构调用流**：
     - Wails 静态资源由 Wails 内置 `AssetServer` 提供；但为了确保 WebView2 中 `fetch("/api/...")` 和 `new WebSocket("ws://...")` 均为同源且支持 WebSocket Upgrade，推荐由 Wails `AssetServer.Handler` 或自定义 middleware 将 `/api/*` 与 `/ws` 直接转发到 `proxy.go` 内部处理函数（HTTP/SSE 走 `httputil.ReverseProxy` 且设置 `FlushInterval: -1` 支持 SSE 实时刷出；`/ws` 走 `gorilla/websocket` 双向透明桥接，透传 Cookie/Origin/Subprotocol）。
     - **说明（Our call）**：通过 `AssetServer.Middleware` / `Handler` 直接拦截 `/api/*` 与 `/ws`，前端**完全不需要修改 `API_BASE` 或 WebSocket URL**（依然是相对路径 `/api/...` 和当前 host `/ws`）；若 Wails v2 的 `AssetServer` 在 WebView2 下对 WebSocket Upgrade 存在限制，则退回到 `127.0.0.1:<port>` 独立 loopback listener + 启动时注入 `window.__SOVEREIGN_PROXY_BASE__`（`api.ts` 和 `wsContext.tsx` 优先读取该值）。实施阶段优先验证 Wails v2 `AssetServer.Handler` 对 `/ws` Upgrade 的兼容性并择优选用。
2. **动态切换目标 Teamserver**：
   - 代理内部持有一个受 `sync.RWMutex` 保护的 `activeTarget`（目标 `url.URL` + 专属 `http.Transport` + `websocket.Dialer`）。
   - 未选择目标时，`/api/*` 返回 `503 {"error":"no teamserver connected"}`。
   - 调用 Binding `ConnectProfile(profileID, password)` 时：
     1. 按该 Profile 的 TLS 策略构造 `tls.Config`（见 5.3）；
     2. 先探测目标 `/health`（或 `/ready`）验证连通性与证书；
     3. 切换 `activeTarget` 并清理旧目标连接池；
     4. 由前端（或代理）发起 `POST /api/login` 完成正常登录与 Cookie/CSRF 建立。
   - 调用 `Disconnect()` 时：先向当前目标发送 `POST /api/logout`（尽力而为），清空 `activeTarget`、关闭活跃 WebSocket 连接，通知前端返回连接管理器页面。
3. **Cookie 与 CSRF 透传**：
   - 反向代理重写上游响应的 `Set-Cookie`（剥离不匹配的 `Domain`，并在本地非 HTTPS loopback 上去除 `Secure` 属性，保留 `HttpOnly` 与 `SameSite=Lax`），使 WebView2 正常保存 Session Cookie 与 `sovereign_csrf` Cookie，前端 `readCsrfCookie()` 与 `X-CSRF-Token` 逻辑原样工作。

### 5.3 自签名 TLS 证书指纹校验（TOFU，`desktop/tls.go`）

每个 Teamserver Profile 支持三种 TLS 模式：
- `system`：使用系统 CA 校验（适用于配置了正规域名证书的 VPS）。
- `pin`（推荐默认，TOFU）：首次连接自签名 HTTPS 时，Go 层执行 TLS 握手抓取叶子证书 SHA-256 指纹返回给前端弹窗展示（指纹、Subject、有效期）；操作员点击“信任并保存”后，将指纹写入 Profile，后续每次连接在 `VerifyPeerCertificate` 中严格比对 SHA-256 指纹（不匹配立即阻断并告警，防 MITM）。
- `insecure`：显式跳过证书校验（仅限内网实验环境，UI 显示警告徽章）。

### 5.4 连接配置与 Windows DPAPI 加密存储（`desktop/profiles.go`）

- 配置文件路径：`%AppData%\Sovereign\profiles.json`（不落盘到仓库目录）。
- 字段结构：
  - `id`、`name`、`url`、`tlsMode`（`system` | `pin` | `insecure`）、`certFingerprint`、`rememberPassword`、`encryptedPassword`（Base64）、`lastConnectedAt`。
- 加密方式：使用 Windows 原生 `CryptProtectData` / `CryptUnprotectData`（`golang.org/x/sys/windows` 的 `windows.CryptProtectData`，作用域为当前 Windows 登录用户），仅加密 `password` 字段（且默认 `rememberPassword: false`，由用户勾选开启）。

### 5.5 Windows 原生能力（`desktop/app.go` & `desktop/tray_windows.go`）

1. **原生文件保存对话框**：
   - 暴露 Go Binding `SaveFile(defaultName string, dataBase64 string) (savedPath string, err error)`，内部调用 Wails `runtime.SaveFileDialog` + 原子写文件。
   - 前端 [download.ts](file:///c:/Users/18354/Downloads/C2/forgec2/frontend/src/lib/download.ts) 在检测到桌面环境时，通过 `desktopBridge.saveFile(...)` 走原生保存对话框，并用 Toast 反馈保存路径；在非桌面环境（Vitest 单元测试 / Vite dev 调试）下保持原有 Blob 下载逻辑。
2. **系统托盘与 Beacon 上线通知**：
   - 托盘菜单：显示/隐藏窗口、当前连接状态、断开连接、退出程序。
   - 窗口关闭按钮行为可在桌面设置中切换（默认直接退出，可选“最小化到托盘”）。
   - 当 WebSocket 收到新 Beacon 上线事件（或由前端 `wsContext` 监听到新 agent 注册事件时调用 `desktopBridge.notify(...)`），若用户开启了桌面通知且窗口未聚焦，触发 Windows 原生通知（包含主机名、用户名、IP）。

### 5.6 前端改造范围（`frontend/`）

1. **`frontend/src/lib/desktopBridge.ts`**：
   - 统一封装对 `window.go?.main?.App` 的检测与调用，导出类型安全接口：`isDesktop()`、`listProfiles()`、`saveProfile()`、`deleteProfile()`、`probeServer()`、`connectProfile()`、`disconnect()`、`saveFile()`、`notify()`、`getDesktopPrefs()`、`setDesktopPrefs()`。
   - 非 Wails 环境（如 Vitest）返回安全默认值，保证所有现有前端测试零回归。
2. **连接管理器页面（`frontend/src/pages/ConnectPage.tsx`）**：
   - 在桌面模式下，未连接 Teamserver 时自动展示连接管理器（替代直接进入 `/login`）；
   - 左侧/上方为已保存 Teamserver 列表（名称、URL、TLS 徽章、上次连接时间），右侧为连接/新建表单（含「测试连接 / 获取证书指纹」、密码输入、记住密码开关）；
   - 已连接的控制台顶栏/侧边栏底部增加当前 Teamserver 标识与「切换 / 断开服务器」入口。
3. **构建与测试兼容**：
   - 保留 `frontend/` 的 `npm run test`、`npm run lint`、`npx tsc --noEmit`、`npm run build` 和全部 UI/设计系统静态检查。

### 5.7 Teamserver 无头化与仓库清理

1. **后端代码删除与调整**：
   - 删除整个 `internal/webdist/` 目录（含 282 个提交进 Git 的构建文件）。
   - [cmd/server/main.go](file:///c:/Users/18354/Downloads/C2/forgec2/cmd/server/main.go)：移除 `webdist` 导入、`fs.Sub` 和 `srv.SetStaticFS(sub)`，启动日志改为输出 API 监听地址而非 `web_ui`。
   - `internal/server/server_http.go`、`internal/server/server.go`、`internal/server/static_assets.go`、`internal/server/server_http_static_test.go`：移除 `staticFS`、`staticMeta`、`SetStaticFS`、`spaFS`、`spaAssetExists` 及静态文件托管中间件；保留 `consoleEnabled()`、`console_listen` 和所有 Operator `/api/*`、`/ws`、`/health`、`/ready` 路由。
   - 检查 `internal/server/documented_paths_guard_test.go`、`export_capabilities.go`、`server_lifecycle_test.go`、`console_plane_test.go`：移除对 `SetStaticFS` / SPA 根路径 `/` 返回 HTML 的断言，改为无头模式断言（如 `/` 在无 malleable 匹配时返回 404）。
2. **Dockerfile、脚本与 CI 清理**：
   - [Dockerfile](file:///c:/Users/18354/Downloads/C2/forgec2/Dockerfile)：删除 Stage 1（Node 前端构建阶段）以及 `COPY --from=frontend-builder ... internal/webdist/dist`，只保留 Go 服务端编译阶段 + 运行时镜像。
   - 删除 `scripts/build-embedded.ps1`、`scripts/normalize-webdist.mjs`、`scripts/check-webdist.mjs`、`.github/workflows/webdist-export.yml`。
   - [frontend/package.json](file:///c:/Users/18354/Downloads/C2/forgec2/frontend/package.json)：从 `check` 和 `check:pre` 中移除 `check:webdist`（同步保持 `check:gate-parity` 通过）。
   - `.github/workflows/ci.yml`：
     - 移除 `Webdist freshness` 步骤；
     - 调整 `live-e2e`（如果其依赖服务端托管 SPA，改为启动前端 preview/dev proxy 指向 headless server，或迁移到 frontend job 内）；
     - 新增 `windows-desktop` 构建检查 job（在 `windows-latest` 上验证 `desktop/` 的 `go vet` 与 `go build` / Wails 编译，确保桌面端不回归）。
   - 删除 `deploy/demo/`（下线公网只读 Web Demo），并从 `AGENTS.md` 完成契约中移除 Demo 容器验收项（Criterion #6）。
   - 更新 `scripts/deploy.ps1`、`scripts/deploy.sh`、`README.md`、`README.zh.md`、`AGENTS.md`：反映“无头 Teamserver（Linux/Windows）+ Windows Wails 桌面客户端”的新架构。

---

## 6. 交给实施者的细节（Left to the Builder）

以下实现细节可在实施计划与编码阶段由开发者直接决定，无需再回访确认：
- Wails v2 具体版本锁定与系统托盘/通知使用的轻量 Windows Go 库选择（优先零 CGO、纯 Go + `golang.org/x/sys/windows` 或成熟的 Wails v2 兼容库）。
- `AssetServer.Handler` 直接拦截 `/ws` 与独立 `127.0.0.1:<port>` loopback 代理之间的具体选型（按 Wails v2 实测 WebSocket Upgrade 稳定性择一）。
- `ConnectPage` 的具体视觉布局与组件拆分（遵循 `docs/FRONTEND_CONVENTIONS.md` 既有设计 Token 规范）。
- `desktop/scripts/build-desktop.ps1` 的打包参数与产物输出路径（如 `dist/sovereign-desktop.exe`）。
