# Sovereign Windows Wails 桌面客户端与无头 Teamserver 实施计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 将 Sovereign 重构为 C/S 分离架构：彻底无头化 Teamserver（保留 Linux/Windows + 纯 Go SQLite，移除 Web UI 与 `deploy/demo/`），并新增仅支持 Windows 的独立 Wails v2 桌面客户端（`desktop/`）复用现有 React 前端。

**Architecture:** 在仓库根下新增独立 Go 模块 `desktop/`（`desktop/go.mod`）封装 Wails v2 + Edge WebView2，通过本地 Go 透明反向代理转发 `/api/*`（含 SSE）与 `/ws` 到动态选中的远程/本机 Teamserver，同时通过 Wails Bindings 提供 TLS TOFU 证书校验、Windows DPAPI 加密连接配置、原生文件保存对话框及系统托盘/桌面通知。根模块删除 `internal/webdist/`、`SetStaticFS` 与 `Dockerfile` 前端阶段，保持 Linux Teamserver 与植入体零桌面依赖。

**Tech Stack:** Go 1.26 (`toolchain go1.26.12`), Wails v2, Edge WebView2, `golang.org/x/sys/windows` (DPAPI), `gorilla/websocket`, React 19 + Vite + TypeScript, Vitest, Windows PowerShell 5.1.

**Spec:** [2026-12-15-windows-wails-desktop-design.md](file:///c:/Users/18354/Downloads/C2/forgec2/docs/superpowers/specs/2026-12-15-windows-wails-desktop-design.md)

## Global Constraints

- Shell 为 Windows PowerShell 5.1（禁止 `&&`/`||`/`rm -rf`/`head`/`grep`），源文件保持 UTF-8 LF，修改 Go 后必须运行 `gofmt -l`。
- Windows 开发机**严禁运行本地 `go test` 或 `*.test.exe`**（触发安全弹窗）；后端/Go 单测由 CI 执行，本地只跑 `gofmt`、`go vet`、`go build`、`npm run check`、`npm run test`、`npm run lint`、`npx tsc --noEmit` 与 Wails 构建。
- 根 `go.mod` 严禁引入任何 Wails 或 Windows GUI 依赖；`desktop/` 必须使用独立 `desktop/go.mod`，Go 源码加 `//go:build windows`（纯逻辑文件如 `proxy.go`/`tls.go` 可跨平台便于 Linux CI 跑 `go test`）。
- 不得把前端构建产物提交进 Git（`desktop/frontend_dist` 加入 `.gitignore`）。
- 保留 Teamserver 单 `admin` 权限、纯 Go SQLite、`consoleEnabled()` / `console_listen` 开关以及所有非 `webdist` 静态门禁与覆盖率棘轮（Go ≥ 58%，Frontend ≥ 44.5%）。

## Review Focus

1. **自签名证书指纹变更（TOFU 防 MITM）**：`tlsMode: "pin"` 下远端证书 SHA-256 指纹与已钉扎值不匹配时，握手必须失败并返回包含期望/实际指纹的错误，绝不静默放行（Task 3 测试覆盖）。
2. **Cookie `Domain`/`Secure` 改写**：远程 HTTPS Teamserver 返回 `Set-Cookie: sovereign_session=...; Secure; Domain=vps.example.com` 时，本地代理必须剥离 `Domain` 与 `Secure`（保留 `HttpOnly` 与 `SameSite=Lax`），否则 WebView2 丢弃 Cookie 导致登录后立即 401（Task 3 测试覆盖）。
3. **未连接状态请求兜底**：未选中任何 Teamserver 时收到 `/api/*` 或 `/ws` 请求，代理必须返回 `503 {"error":"no teamserver connected"}` 且不 panic、不阻塞（Task 3 测试覆盖）。
4. **DPAPI 解密失败 / 禁用记住密码**：`rememberPassword: false` 时落盘 JSON 必须不含密文；当密文损坏或跨用户解密失败时，读取 Profile 列表不得崩溃，应清空对应密码并标记 `passwordDecryptError: true`（Task 3 测试覆盖）。
5. **非桌面环境安全降级**：Vitest 或浏览器开发环境下 `window.go` 不存在时，`desktopBridge.isDesktop()` 返回 `false`，`downloadBlob` 走原有浏览器 Blob 下载，路由器走原有 `/login`，零 `ReferenceError`（Task 5 测试覆盖）。

---

### Task 1: Teamserver 无头化 — 移除 `internal/webdist` 与 SPA 静态托管

**Files:**
- Delete: `internal/webdist/`（含 `webdist.go` 与 `dist/`）
- Delete: `internal/server/static_assets.go`
- Delete: `internal/server/server_http_static_test.go`
- Modify: `cmd/server/main.go`
- Modify: `internal/server/server.go`
- Modify: `internal/server/server_http.go`
- Modify: `internal/server/export_capabilities.go`
- Modify: `internal/server/documented_paths_guard_test.go`
- Modify: `internal/server/server_lifecycle_test.go`
- Modify: `internal/server/console_plane_test.go`

**Interfaces:**
- Consumes: 现有 `Server.consoleEnabled()`、`Server.consoleListenAddr()`、`Server.SetupRoutes()`。
- Produces: 无头 `Server`（不再暴露 `SetStaticFS`，移除 `staticFS`/`staticMeta` 字段；Operator API `/api/*`、`/ws`、`/health`、`/ready` 保持不变；根路径 `/` 在无 malleable 匹配时返回 404）。

- [ ] **Step 1: 移除 `internal/webdist/`、`static_assets.go` 与 `server_http_static_test.go`**

使用 PowerShell `Remove-Item -Recurse -Force` 删除 `internal/webdist`、`internal/server/static_assets.go`、`internal/server/server_http_static_test.go`。

- [ ] **Step 2: 清理 `cmd/server/main.go` 中的 `webdist` 与 `SetStaticFS` 调用**

在 `cmd/server/main.go` 中：
- 移除 `"io/fs"` 和 `"github.com/r0si/sovereign/internal/webdist"` 导入；
- 删除 `fs.Sub(webdist.FrontendFS, "dist")` 与 `srv.SetStaticFS(sub)`；
- 将启动日志 `"web_ui"` 字段改为 `"api_addr"`。

- [ ] **Step 3: 清理 `internal/server/server.go` 与 `internal/server/server_http.go`**

- 从 `Server` 结构体移除 `staticFS` 与 `staticMeta` 字段及 `SetStaticFS` 相关注释；
- 从 `internal/server/server_http.go` 移除 `spaFS`、`SetStaticFS`、`spaAssetExists` 以及整个 SPA 静态中间件，保留 `consoleEnabled()`、`consoleListenAddr()`、HTTP Server 启停与 TLS 逻辑。

- [ ] **Step 4: 更新受影响的服务端测试与能力导出**

- 检查并更新 `internal/server/export_capabilities.go`、`documented_paths_guard_test.go`、`server_lifecycle_test.go`、`console_plane_test.go`：移除 `SetStaticFS(...)` 调用与对 `/` 返回 HTML 的旧断言，改为断言无头模式下 `/`（非 malleable）返回 `404` 而 `/api/login`、`/health`、`/ready` 按 `consoleEnabled` 正常响应。

- [ ] **Step 5: 本地静态验证（不跑 `go test`）**

Run: `gofmt -l cmd/ internal/server/; go vet ./cmd/... ./internal/server/...; go build ./cmd/server`
Expected: `gofmt -l` 无输出，`go vet` 和 `go build ./cmd/server` 退出码均为 0。

- [ ] **Step 6: Commit**

```powershell
git add -A cmd/server internal/server internal/webdist
git commit -m "refactor(server): remove embedded webdist and make teamserver headless"
```

---

### Task 2: 仓库清理与 Docker / 门禁 / CI 无头化

**Files:**
- Delete: `deploy/demo/`
- Delete: `scripts/build-embedded.ps1`
- Delete: `scripts/normalize-webdist.mjs`
- Delete: `scripts/check-webdist.mjs`
- Delete: `.github/workflows/webdist-export.yml`
- Modify: `Dockerfile`
- Modify: `frontend/package.json`
- Modify: `.github/workflows/ci.yml`
- Modify: `scripts/deploy.ps1`
- Modify: `scripts/deploy.sh`
- Modify: `.gitignore`

**Interfaces:**
- Consumes: Task 1 移除 `internal/webdist/` 后的无头服务端。
- Produces: 无 Node 阶段的精简 `Dockerfile`、无 `check:webdist` 的绿色 `npm run check` / `npm run check:pre`、`.gitignore` 忽略 `desktop/frontend_dist/`。

- [ ] **Step 1: 删除 `deploy/demo/` 与废弃的 `webdist` 脚本/工作流**

删除 `deploy/demo/`、`scripts/build-embedded.ps1`、`scripts/normalize-webdist.mjs`、`scripts/check-webdist.mjs`、`.github/workflows/webdist-export.yml`。

- [ ] **Step 2: 精简 `Dockerfile`**

移除 `Dockerfile` 中的 Stage 1（`node:26.13-alpine AS frontend-builder`）以及 `COPY --from=frontend-builder /build/frontend/out /build/internal/webdist/dist`，保留 Go 1.26.12 `backend-builder`（重命名为 Stage 1）与 distroless runtime（Stage 2）。

- [ ] **Step 3: 更新 `frontend/package.json`、`.gitignore`、`scripts/deploy.ps1` 与 `scripts/deploy.sh`**

- `frontend/package.json`：删除 `check:webdist` 脚本并从 `check` 中移除（同步检查 `check:gate-parity` 保持对称）；
- `.gitignore`：添加 `desktop/frontend_dist/`、`desktop/build/bin/`；
- `scripts/deploy.ps1` & `scripts/deploy.sh`：移除构建/同步 `webdist` 的步骤，仅构建并部署无头 `sovereign-server`。

- [ ] **Step 4: 更新 `.github/workflows/ci.yml`**

- 从 `frontend` job 移除 `Webdist freshness (check-webdist.mjs)` 步骤；
- 调整 `live-e2e` job：因 Teamserver 不再托管 SPA，改用 Vite preview + API/WS 代理指向 headless Teamserver（或在 `playwright.live.config.ts` 中配置 `webServer` 代理到 headless server）。

- [ ] **Step 5: 验证前端静态门禁与 Docker 校验**

Run (from `frontend/`): `npm run check`
Expected: 退出码 0（含 `check:docker-context`、`check:docker-go-version`、`check:gate-parity`、`check:ci-diagnostics` 全部 PASS）。

- [ ] **Step 6: Commit**

```powershell
git add -A
git commit -m "chore: drop webdist gates, deploy/demo, and frontend stage from Dockerfile"
```

---

### Task 3: 新建独立 `desktop/` Go 模块 — TLS TOFU、DPAPI Profile 存储与本地透明反向代理

**Files:**
- Create: `desktop/go.mod`
- Create: `desktop/tls.go`
- Create: `desktop/tls_test.go`
- Create: `desktop/profiles.go`
- Create: `desktop/dpapi_windows.go`
- Create: `desktop/dpapi_stub.go`
- Create: `desktop/profiles_test.go`
- Create: `desktop/proxy.go`
- Create: `desktop/proxy_test.go`

**Interfaces:**
- Consumes: 无（独立模块 `github.com/r0si/sovereign/desktop`）。
- Produces:
  - `type TLSMode string` (`TLSModeSystem = "system"`, `TLSModePin = "pin"`, `TLSModeInsecure = "insecure"`)
  - `type CertInfo struct { Fingerprint string; Subject string; Issuer string; NotBefore string; NotAfter string }`
  - `func ProbeServerCert(ctx context.Context, rawURL string) (*CertInfo, error)`
  - `func BuildTLSConfig(mode TLSMode, pinnedSHA256 string) (*tls.Config, error)`
  - `type ServerProfile struct { ID, Name, URL string; TLSMode TLSMode; CertFingerprint string; RememberPassword bool; EncryptedPassword string; LastConnectedAt string }`
  - `type ProfileStore struct { ... }` with `List()`, `Upsert(p ServerProfile, plainPassword string) (ServerProfile, error)`, `Delete(id string) error`, `ResolvePassword(id string) (password string, decryptErr bool, err error)`
  - `type Proxy struct { ... }` with `NewProxy() *Proxy`, `SetTarget(rawURL string, tlsCfg *tls.Config) error`, `ClearTarget()`, `ActiveURL() string`, `ServeHTTP(w http.ResponseWriter, r *http.Request)`（自动路由 `/api/*` HTTP/SSE 与 `/ws` WebSocket）。

- [ ] **Step 1: 初始化 `desktop/go.mod`**

创建 `desktop/go.mod`（`module github.com/r0si/sovereign/desktop`，`go 1.26.0`），引入 `github.com/gorilla/websocket`、`golang.org/x/sys`（Wails v2 依赖在 Task 4 引入或此处一并锁定）。

- [ ] **Step 2: 编写 `desktop/tls.go` 与 `desktop/tls_test.go`**

- 实现 `ProbeServerCert`（TLS 握手取叶子证书 SHA-256 冒号分隔大写十六进制指纹及元数据）与 `BuildTLSConfig`：
  - `system`：标准 `tls.Config{MinVersion: tls.VersionTLS12}`；
  - `pin`：`InsecureSkipVerify: true` + `VerifyPeerCertificate` 严格比对叶子证书 SHA-256，不匹配返回带期望/实际指纹的错误；
  - `insecure`：`InsecureSkipVerify: true`。
- 在 `desktop/tls_test.go` 中用 `httptest.NewTLSServer` 编写测试：
  - `TestBuildTLSConfig_PinMatch`：匹配指纹放行；
  - `TestBuildTLSConfig_PinMismatch`（Review Focus #1）：不匹配指纹必须拒绝且错误信息包含 mismatch；
  - `TestProbeServerCert`：正确返回非空 SHA-256 指纹与 Subject。

- [ ] **Step 3: 编写 `desktop/profiles.go`、`desktop/dpapi_windows.go`、`desktop/dpapi_stub.go` 与 `desktop/profiles_test.go`**

- 定义 `SecretProtector` 接口（`Protect([]byte) ([]byte, error)`、`Unprotect([]byte) ([]byte, error)`）；
- `dpapi_windows.go`（`//go:build windows`）：用 `golang.org/x/sys/windows.CryptProtectData` / `CryptUnprotectData` 实现当前用户作用域加密；
- `dpapi_stub.go`（`//go:build !windows`）：仅用于非 Windows CI 单测的可注入测试实现；
- `profiles.go`：原子写入 `%AppData%\Sovereign\profiles.json`（测试可注入路径）；当 `RememberPassword == false` 时强制清空 `EncryptedPassword`；解密失败时返回 `decryptErr = true` 而不崩溃。
- 在 `desktop/profiles_test.go` 中编写测试：
  - `TestProfileStore_RememberPasswordFalseDropsCiphertext`（Review Focus #4）；
  - `TestProfileStore_CorruptCiphertextDegradesGracefully`（Review Focus #4）；
  - `TestProfileStore_CRUD`。

- [ ] **Step 4: 编写 `desktop/proxy.go` 与 `desktop/proxy_test.go`**

- `Proxy.ServeHTTP`：
  - 若 `activeTarget == nil`，返回 `503` JSON `{"error":"no teamserver connected"}`（Review Focus #3）；
  - `/ws` 请求：用 `gorilla/websocket` Upgrader 升级本地连接，用目标 `tls.Config` Dial 远端 `ws://`/`wss://`（透传 Cookie、Origin 重写为目标 Origin），启动双向转发协程并在 `ClearTarget()` 时主动关闭活跃 WS 连接；
  - 其余 `/api/*`、`/health`、`/ready` 请求：走 `httputil.ReverseProxy`（`FlushInterval: -1` 保证 SSE 实时输出），`ModifyResponse` 改写 `Set-Cookie`：剥离 `Domain=`、去除 `Secure`、保留 `HttpOnly` 与 `SameSite=Lax`（Review Focus #2）。
- 在 `desktop/proxy_test.go` 中编写测试：
  - `TestProxy_NoTargetReturns503`（Review Focus #3）；
  - `TestProxy_RewritesSetCookieForLoopback`（Review Focus #2）；
  - `TestProxy_StreamsSSEAndProxiesWebSocket`。

- [ ] **Step 5: 本地静态验证（不跑 `go test`）**

Run: `gofmt -l desktop/; Push-Location desktop; go mod tidy; go vet ./...; go build ./...; Pop-Location`
Expected: `gofmt -l` 无输出，`go vet` 与 `go build` 退出码 0（单测将在 CI 中执行）。

- [ ] **Step 6: Commit**

```powershell
git add desktop/
git commit -m "feat(desktop): add TLS TOFU, DPAPI profile store, and loopback reverse proxy"
```

---

### Task 4: Wails v2 应用壳、Go Bindings 与 Windows 系统托盘 / 原生通知

**Files:**
- Create: `desktop/wails.json`
- Create: `desktop/main.go`（`//go:build windows`）
- Create: `desktop/app.go`（`//go:build windows`）
- Create: `desktop/tray_windows.go`（`//go:build windows`）
- Create: `desktop/assets_windows.go`（`//go:build windows`，`//go:embed all:frontend_dist`）
- Create: `desktop/frontend_dist/.gitkeep`（或构建脚本前确保目录存在）
- Modify: `desktop/go.mod`

**Interfaces:**
- Consumes: Task 3 的 `Proxy`、`ProfileStore`、`ProbeServerCert`、`BuildTLSConfig`。
- Produces: 暴露给前端 `window.go.main.App` 的 Wails Bindings：
  - `ListProfiles() ([]ProfileView, error)`
  - `SaveProfile(input ProfileInput) (ProfileView, error)`
  - `DeleteProfile(id string) error`
  - `ProbeServer(rawURL string) (*ProbeResult, error)`（返回连通性、`/health` 状态、TLS 证书指纹）
  - `ConnectProfile(id string, passwordOverride string) (ConnectStatus, error)`
  - `Disconnect() error`
  - `GetConnectionState() ConnectionState`
  - `SaveFile(defaultName string, dataBase64 string) (string, error)`
  - `Notify(title string, body string) error`
  - `GetDesktopPrefs() DesktopPrefs` / `SetDesktopPrefs(p DesktopPrefs) error`（含 `minimizeToTray`、`notifyOnNewBeacon`）。

- [ ] **Step 1: 引入 Wails v2 依赖并配置 `desktop/wails.json`**

- 在 `desktop/go.mod` 中引入 `github.com/wailsapp/wails/v2`；
- 编写 `desktop/wails.json`，配置 `name: "Sovereign"`、`outputfilename: "sovereign-desktop"`、`frontend:dir: "../frontend"`。

- [ ] **Step 2: 实现 `desktop/app.go`（Wails Bindings）**

- 封装 `App` 结构体持有 `ctx`、`proxy *Proxy`、`profiles *ProfileStore`、`prefs DesktopPrefs`（持久化在 `%AppData%\Sovereign\prefs.json`）；
- 实现上述全部 Bindings：
  - `ConnectProfile`：解析存储密码（或 `passwordOverride`），按 `TLSMode` 构造 `tls.Config`，探测 `/health`，调用 `proxy.SetTarget(...)`，更新 `LastConnectedAt`；
  - `SaveFile`：调用 `runtime.SaveFileDialog` 获取目标路径（用户取消返回空字符串且 `err == nil`），解码 Base64 后原子写盘；
  - `Notify`：受 `prefs.NotifyOnNewBeacon` 控制，且仅在窗口未聚焦或最小化到托盘时触发 Windows 原生通知。

- [ ] **Step 3: 实现 `desktop/tray_windows.go` 与 `desktop/main.go`**

- `tray_windows.go`：实现 Windows 系统托盘图标与右键菜单（显示/隐藏窗口、退出）以及气泡/Toast 通知（纯 Go Win32 API 或零 CGO 轻量库）；
- `main.go`：初始化 `App` 与 `Proxy`，配置 `wails.Run(&options.App{ ... })`：
  - `AssetServer.Assets` 挂载嵌入的前端静态资源；
  - `AssetServer.Handler` 将 `/api/*`、`/ws`、`/health`、`/ready` 路由到 `proxy.ServeHTTP`（如 Wails v2 实测 WebSocket Upgrade 受限，则同步启动 `127.0.0.1:0` loopback listener 并通过 `GetConnectionState().ProxyBaseURL` 暴露给前端）；
  - `OnBeforeClose` 根据 `prefs.MinimizeToTray` 决定隐藏窗口到托盘还是真正退出。

- [ ] **Step 4: 安装 Wails CLI（如本机缺失）并验证 Windows 编译**

Run: `Push-Location desktop; go mod tidy; go vet ./...; go build -o build/bin/sovereign-desktop-check.exe .; Pop-Location`
Expected: 编译通过，退出码 0（清理临时 check exe）。

- [ ] **Step 5: Commit**

```powershell
git add desktop/
git commit -m "feat(desktop): add Wails v2 app shell, bindings, and Windows tray integration"
```

---

### Task 5: 前端桌面端适配 — `desktopBridge.ts`、`download.ts` 与 `ConnectPage.tsx`

**Files:**
- Create: `frontend/src/lib/desktopBridge.ts`
- Create: `frontend/src/lib/desktopBridge.test.ts`
- Create: `frontend/src/pages/connect/ConnectPage.tsx`
- Create: `frontend/src/pages/connect/ConnectPage.test.tsx`
- Modify: `frontend/src/lib/download.ts`
- Modify: `frontend/src/lib/download.test.ts`
- Modify: `frontend/src/router.tsx`
- Modify: `frontend/src/lib/wsContext.tsx`
- Modify: `frontend/src/components/AppLayout.tsx`（或侧边栏底部增加当前 Teamserver 状态与「切换/断开」按钮）
- Modify: `frontend/src/lib/i18n/`（补充连接管理器与桌面设置的中英文文案）

**Interfaces:**
- Consumes: Task 4 的 `window.go.main.App` Bindings。
- Produces:
  - `desktopBridge.ts`：类型安全的桌面桥接模块（非桌面环境安全降级）。
  - `/connect` 路由与 `ConnectPage.tsx`：桌面启动默认入口，支持多 Profile 管理、TLS 指纹 TOFU 确认弹窗、连接后自动登录并跳转 `/dashboard`。

- [ ] **Step 1: 编写 `desktopBridge.ts` 的失败测试（Review Focus #5）**

在 `frontend/src/lib/desktopBridge.test.ts` 编写：
- `isDesktop()` 在无 `window.go` 时返回 `false`，有 mock `window.go.main.App` 时返回 `true`；
- `saveFile()` 在桌面模式下调用 `window.go.main.App.SaveFile` 并返回路径，在非桌面模式下返回 `null`。

- [ ] **Step 2: 运行测试确认失败**

Run (from `frontend/`): `npx vitest run src/lib/desktopBridge.test.ts`
Expected: FAIL（模块不存在）。

- [ ] **Step 3: 实现 `frontend/src/lib/desktopBridge.ts` 并改造 `frontend/src/lib/download.ts`**

- 实现 `desktopBridge.ts` 封装所有 Wails Binding 调用；
- 改造 `downloadBlob`：当 `isDesktop()` 为 `true` 时将 Blob 转 Base64 调用 `desktopBridge.saveFile(filename, b64)`（用户保存成功时弹 Toast 显示路径），否则保留原有 `URL.createObjectURL` 下载；
- 在 `frontend/src/lib/download.test.ts` 新增桌面模式与浏览器降级模式的断言。

- [ ] **Step 4: 实现 `ConnectPage.tsx` 并接入路由、顶栏切换与 Beacon 上线通知**

- `ConnectPage.tsx`：遵循 `docs/FRONTEND_CONVENTIONS.md` 设计 Token，包含已保存服务器列表、新增/编辑表单、「测试连接 / 获取证书指纹」与 TOFU 指纹确认弹窗、密码输入与「记住密码（DPAPI 加密）」复选框；
- `router.tsx`：新增 `/connect` 路由；在桌面模式下若未连接 Teamserver，未鉴权/401 时导向 `/connect` 而非 `/login`；
- `wsContext.tsx`：收到新 Beacon 上线事件且 `isDesktop()` 时调用 `desktopBridge.notify(...)`；
- 侧边栏/顶栏：桌面模式下显示当前连接的 Teamserver 名称与「断开 / 切换服务器」操作。
- 编写 `ConnectPage.test.tsx` 覆盖 Profile 列表渲染、TOFU 指纹确认流程与连接跳转。

- [ ] **Step 5: 运行全部前端测试与静态门禁**

Run (from `frontend/`): `npm run typecheck; npm run lint; npm run test; npm run check; npm run build`
Expected: 全部退出码 0，覆盖率 ≥ 44.5%，bundle 预算全部在阈值内。

- [ ] **Step 6: Commit**

```powershell
git add frontend/
git commit -m "feat(frontend): add Windows desktop bridge, ConnectPage, and native file save"
```

---

### Task 6: 构建脚本、CI `windows-desktop` 任务、文档更新与完整验证

**Files:**
- Create: `scripts/build-desktop.ps1`
- Modify: `.github/workflows/ci.yml`
- Modify: `README.md`
- Modify: `README.zh.md`
- Modify: `AGENTS.md`

**Interfaces:**
- Consumes: Task 1-5 的无头 Teamserver、独立 `desktop/` 与适配后的 `frontend/`。
- Produces: 一键构建脚本 `scripts/build-desktop.ps1`（构建 `frontend/out` → 同步至 `desktop/frontend_dist` → 构建 `dist/sovereign-desktop.exe`）、CI `windows-desktop` 检查任务、更新后的双语 README 与 `AGENTS.md`。

- [ ] **Step 1: 编写 `scripts/build-desktop.ps1`**

实现 Windows 一键构建脚本：
1. 在 `frontend/` 执行 `npm run build`；
2. 清空并同步 `frontend/out/*` 到 `desktop/frontend_dist/`；
3. 在 `desktop/` 执行 `wails build`（或回退到 `go build -tags production -ldflags="-H windowsgui -s -w"`）输出 `dist/sovereign-desktop.exe`。

- [ ] **Step 2: 在 `.github/workflows/ci.yml` 新增 `windows-desktop` job**

- 运行在 `windows-latest`，先构建 `frontend` 同步至 `desktop/frontend_dist`，再在 `desktop/` 下执行 `go vet ./...`、`go test ./...` 与 `go build ./...`，并将 `windows-desktop` 加入 `verify.needs`。

- [ ] **Step 3: 更新 `README.md`、`README.zh.md` 与 `AGENTS.md`**

- `README.md` / `README.zh.md`：更新架构说明与快速开始（Linux/Windows 无头 Teamserver 启动 + Windows Wails 桌面端连接），保留所有 `<!--fact:...-->` 标记以通过 `check:readme`；
- `AGENTS.md`：移除 `webdist` 同步说明与 Criterion #6（Demo 容器），补充 `desktop/` 模块构建与校验规范。

- [ ] **Step 4: 全量本地验证**

Run:
1. `gofmt -l cmd/ internal/ pkg/ desktop/`
2. `go vet ./cmd/... ./internal/... ./pkg/...`（排除 `internal/payload/agent`）
3. `go build ./cmd/server`
4. `powershell -ExecutionPolicy Bypass -File scripts/build-desktop.ps1`
5. `Push-Location frontend; npm run verify; Pop-Location`

Expected: 全部命令退出码 0，成功产出无头 `sovereign-server.exe` 与 Windows 桌面端 `dist/sovereign-desktop.exe`。

- [ ] **Step 5: Commit**

```powershell
git add -A
git commit -m "build(desktop): add build-desktop script, CI job, and update docs"
```
