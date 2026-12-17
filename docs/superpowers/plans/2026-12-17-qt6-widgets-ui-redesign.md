# Sovereign Qt 6 Widgets Native Desktop Client Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build a native C++20 / Qt 6 Widgets thin desktop client (`client-qt/`) with a custom Light-First Precision Workbench UI, talking to the existing Go Teamserver over TLS REST + WebSocket, and cleanly decommission the legacy Wails + React desktop stack once core workflows pass acceptance.

**Architecture:** Strict three-tier C2 separation — the Go Teamserver (`cmd/server`, `internal/server`) remains the sole business logic and SQLite state authority; `client-qt/` is a thin native UI divided into `core/` (domain structs + `AppState`), `net/` (isolated `TransportIface`, `ApiClient`, `WsClient`, `ServerLauncher` so a future gRPC swap touches zero UI code), `models/` (`QAbstractTableModel`/`QSortFilterProxyModel`), and `ui/` (`MainWindow` + 6 work domains + dockable Beacon workspaces + AI console).

**Tech Stack:** C++20, Qt 6.8 LTS (`Core`, `Gui`, `Widgets`, `Network`, `WebSockets`, `Svg`, `Test`), CMake ≥ 3.24, Ninja, Go 1.26 (`cmd/server` minimal CLI flag), PowerShell 5.1 (`scripts/build-qt-client.ps1`), Node 24.15+ (migrated Go backend static gates).

**Spec:** [docs/superpowers/specs/2026-12-17-qt6-widgets-ui-redesign-design.md](file:///c:/Users/18354/Downloads/C2/forgec2/docs/superpowers/specs/2026-12-17-qt6-widgets-ui-redesign-design.md)

## Global Constraints

- **Qt & C++ Floor:** Qt **6.8 LTS** (`Core`, `Gui`, `Widgets`, `Network`, `WebSockets`, `Svg`, `Test`), C++20, CMake ≥ 3.24, Ninja. Zero heavy third-party C++ deps (`grpc++`, `abseil`, `libdatachannel`, `FFmpeg` are forbidden).
- **Light-First Color Palette (contrast ≥ 4.5:1):** `bg-canvas` `#F7F8FA`, `bg-surface` `#FFFFFF`, `bg-chrome` `#F1F3F6`, `border-subtle` `#E5E7EB`, `border-strong` `#D1D5DB`, `text-primary` `#111827`, `text-secondary` `#4B5563`, `text-muted` `#6B7280`, `accent` `#2563EB` (hover `#1D4ED8`, selected `#EFF6FF`); pills: online `#ECFDF5`/`#047857`, sleep `#FFFBEB`/`#B45309`, offline `#FEF2F2`/`#B91C1C`, elevated `#EEF2FF`/`#4338CA`; terminal paper `#FAFAFA`/`#111827` (optional dark `#1E2430`).
- **Typography & Icons:** UI `Segoe UI Variable` / `Microsoft YaHei UI` (9.5–10pt), mono `Cascadia Mono` / `Consolas` (9.5pt), vector SVG icons via `.qrc` + `Qt6::Svg` (no blurry bitmaps), HiDPI 100%–200% clean.
- **Language & i18n Hook:** Chinese primary UI labels; wrap all user-facing strings in `QObject::tr()` from Task 1 (no runtime language switcher in v1).
- **Non-blocking UI Thread:** Never block the Qt GUI thread on HTTP, file I/O, JPEG decoding, or large log parsing.
- **Windows Environment & Go Rules:** Shell is Windows PowerShell 5.1 (no `&&`/`||`, use `;` and `$LASTEXITCODE`). Never run `go test` or `*.test.exe` locally on Windows (CI runs Go tests; locally run `gofmt -l`, `go vet`, `go build`). Always keep LF line endings.
- **Remote Desktop & Decommission Bar:** Pure Qt 6 JPEG frame streaming + `/api/agents/:id/input` only. Keep `desktop/` and `frontend/` intact and CI green until Task 14 acceptance passes; migrate all ~20 Go backend static gates out of `frontend/` before deleting `frontend/`.

## Review Focus

1. **CSRF token rotation race on concurrent mutations:** `GET` responses rotate the `sovereign_csrf` cookie; if two `POST/DELETE` calls fire concurrently or after a session expiry (`401`/`403`), `ApiClient` must always read the freshest `sovereign_csrf` from `QNetworkCookieJar` per request and emit `sessionExpired()` cleanly without infinite retry loops. *(Pinned in Task 4)*
2. **Self-signed TLS TOFU mismatch / MITM warning:** Connecting to a remote VPS with a changed self-signed certificate fingerprint must reject the connection by default and prompt explicit operator re-trust rather than silently accepting `ignoreSslErrors()`. *(Pinned in Task 4)*
3. **Orphaned local `sovereign-server.exe` on crash or tray exit:** When running in Local Managed Mode, closing the window must hide to tray (keeping the server alive), whereas clicking tray "退出" must gracefully stop `sovereign-server.exe` within timeout and force-kill on hang so no zombie server holds `%AppData%\Sovereign\data\db\sovereign.db`. *(Pinned in Task 5 & Task 6)*
4. **High-frequency Beacon/Log updates freezing `QTableView` or `TerminalWorkspace`:** Receiving 10,000 beacons or bursts of 500 WS log frames/sec must batch/coalesce UI updates without dropping frames or blowing memory (ring buffer cap on terminal lines). *(Pinned in Task 7 & Task 8)*
5. **JPEG frame decode backpressure & coordinate mapping on HiDPI displays:** If JPEG frames arrive faster than decoding or the canvas is letterboxed/scaled at 150% DPI, `ScreenCanvasWidget` must drop stale queued frames (latest-frame-wins) and map mouse clicks accurately onto target screen coordinates (`0..remoteW`, `0..remoteH`). *(Pinned in Task 10)*

---

## File Structure Overview

- `cmd/server/main.go` — add loopback-only `-local-loopback-noauth` and `-console-listen` flags + `CONSOLE_LISTEN=` readiness line.
- `client-qt/CMakeLists.txt`, `client-qt/CMakePresets.json` — Qt 6.8 C++20 build + `ctest` targets.
- `client-qt/resources/` — `resources.qrc`, `styles/light.qss`, `icons/*.svg`.
- `client-qt/src/core/` — `models.h/.cpp`, `app_state.h/.cpp`.
- `client-qt/src/net/` — `transport_iface.h`, `api_client.h/.cpp`, `ws_client.h/.cpp`, `server_launcher.h/.cpp`.
- `client-qt/src/models/` — `beacon_table_model.h/.cpp`, `task_table_model.h/.cpp`, `file_tree_model.h/.cpp`, `event_list_model.h/.cpp`.
- `client-qt/src/ui/theme/` — `theme_tokens.h`, `light_palette.h/.cpp`, `svg_icon_provider.h/.cpp`, `pill_delegate.h/.cpp`.
- `client-qt/src/ui/dialogs/` — `connect_dialog.h/.cpp`, `command_palette.h/.cpp`, `listener_dialog.h/.cpp`, `payload_dialog.h/.cpp`.
- `client-qt/src/ui/` — `main_window.h/.cpp`, `views/*.h/.cpp` (6 work domains + `topology_view`), `workspaces/*.h/.cpp` (Terminal, FileBrowser, ProcessTree, RemoteDesktop, BeaconConfig).
- `client-qt/src/tests/` — Qt Test binaries registered with `add_test()` for every non-trivial module.
- `scripts/install-qt6.ps1`, `scripts/build-qt-client.ps1`, `scripts/check-backend-gates.mjs`, `.github/workflows/ci.yml`.

---

## Phase 0: Toolchain, Skeleton & Light Theme System

### Task 1: Qt 6.8 Toolchain Setup & `client-qt/` CMake Skeleton

**Files:**
- Create: `scripts/install-qt6.ps1`
- Create: `client-qt/CMakeLists.txt`
- Create: `client-qt/CMakePresets.json`
- Create: `client-qt/src/main.cpp`
- Test: `client-qt/src/tests/test_smoke.cpp`

**Interfaces:**
- Consumes: Qt 6.8 LTS installation (`CMAKE_PREFIX_PATH` pointing to Qt6 CMake dir).
- Produces: CMake target `sovereign-qt` (Win32 GUI executable), static library `sovereign_qt_core` (shared by app and Qt Test binaries), and `ctest --preset windows-mingw-release` (or `windows-msvc-release`) test runner.

- [ ] **Step 1: Create `scripts/install-qt6.ps1` to install or locate Qt 6.8 LTS**
  Use `aqtinstall` (`python -m pip install aqtinstall; python -m aqt install-qt windows desktop 6.8.3 win64_mingw --modules qtwebsockets -O C:\Qt` or detect existing `C:\Qt\6.8.*`) and verify `Qt6Config.cmake` and `windeployqt.exe` exist.

- [ ] **Step 2: Write smoke test `client-qt/src/tests/test_smoke.cpp`**

```cpp
#include <QtTest/QtTest>
#include <QCoreApplication>

class SmokeTest : public QObject {
    Q_OBJECT
private slots:
    void qtVersionIsAtLeast68() {
        QVERIFY(QT_VERSION >= QT_VERSION_CHECK(6, 8, 0));
    }
};

QTEST_MAIN(SmokeTest)
#include "test_smoke.moc"
```

- [ ] **Step 3: Create `client-qt/CMakeLists.txt`, `client-qt/CMakePresets.json`, and minimal `client-qt/src/main.cpp`**
  Configure `CMAKE_CXX_STANDARD 20`, `CMAKE_AUTOMOC/AUTORCC/AUTOUIC ON`, `find_package(Qt6 6.8 REQUIRED COMPONENTS Core Gui Widgets Network WebSockets Svg Test)`, `sovereign_qt_core` static lib, `sovereign-qt` `WIN32` app, and `enable_testing()` with `test_smoke`.

- [ ] **Step 4: Build and run `ctest` to verify PASS**
  Run: `cmake --preset windows-mingw-release; if ($LASTEXITCODE -eq 0) { cmake --build --preset windows-mingw-release }; if ($LASTEXITCODE -eq 0) { ctest --preset windows-mingw-release --output-on-failure }`
  Expected: `100% tests passed, 0 tests failed out of 1`.

- [ ] **Step 5: Commit**
  Run: `git add scripts/install-qt6.ps1 client-qt/; git commit -m "chore(client-qt): scaffold Qt 6.8 CMake project and smoke test"`

---

### Task 2: Light-First Design System (`ThemeTokens`, `light.qss`, `SvgIconProvider`, `PillDelegate`)

**Files:**
- Create: `client-qt/resources/resources.qrc`
- Create: `client-qt/resources/styles/light.qss`
- Create: `client-qt/resources/icons/` (vector SVGs: `overview.svg`, `sessions.svg`, `infra.svg`, `ops.svg`, `events.svg`, `ai.svg`, `settings.svg`, `terminal.svg`, `folder.svg`, `screen.svg`, `topology.svg`, `search.svg`, `lock.svg`)
- Create: `client-qt/src/ui/theme/theme_tokens.h`
- Create: `client-qt/src/ui/theme/light_palette.h` & `.cpp`
- Create: `client-qt/src/ui/theme/svg_icon_provider.h` & `.cpp`
- Create: `client-qt/src/ui/theme/pill_delegate.h` & `.cpp`
- Modify: `client-qt/CMakeLists.txt`
- Test: `client-qt/src/tests/test_theme.cpp`

**Interfaces:**
- Consumes: Qt6 `Gui`, `Widgets`, `Svg`, `.qrc` resource system.
- Produces:
  - `namespace sovereign::theme { struct Tokens; void applyLightTheme(QApplication& app); }`
  - `QIcon sovereign::theme::svgIcon(const QString& name, const QColor& color, int sizePx = 18);`
  - `enum class PillKind { Online, Sleep, Offline, Elevated, Neutral };`
  - `class PillDelegate : public QStyledItemDelegate` (reads `Qt::DisplayRole` text and `Qt::UserRole + 1` `PillKind` to paint 4px rounded capsules using spec colors).

- [ ] **Step 1: Write failing test `client-qt/src/tests/test_theme.cpp`**

```cpp
#include <QtTest/QtTest>
#include "ui/theme/theme_tokens.h"
#include "ui/theme/light_palette.h"
#include "ui/theme/svg_icon_provider.h"
#include "ui/theme/pill_delegate.h"

class ThemeTest : public QObject {
    Q_OBJECT
private slots:
    void paletteUsesExactSpecColors() {
        auto pal = sovereign::theme::buildLightPalette();
        QCOMPARE(pal.color(QPalette::Window), QColor("#F7F8FA"));
        QCOMPARE(pal.color(QPalette::Base), QColor("#FFFFFF"));
        QCOMPARE(pal.color(QPalette::WindowText), QColor("#111827"));
        QCOMPARE(pal.color(QPalette::Highlight), QColor("#2563EB"));
    }
    void svgIconsRenderNonNullAtHidpi() {
        QIcon ico = sovereign::theme::svgIcon("sessions", QColor("#111827"), 20);
        QVERIFY(!ico.isNull());
        QVERIFY(!ico.pixmap(20, 20).isNull());
    }
    void pillStyleMatchesSpecSemanticColors() {
        auto online = sovereign::theme::pillStyle(sovereign::theme::PillKind::Online);
        QCOMPARE(online.bg, QColor("#ECFDF5"));
        QCOMPARE(online.fg, QColor("#047857"));
        auto offline = sovereign::theme::pillStyle(sovereign::theme::PillKind::Offline);
        QCOMPARE(offline.bg, QColor("#FEF2F2"));
        QCOMPARE(offline.fg, QColor("#B91C1C"));
    }
};
```

- [ ] **Step 2: Run test to verify FAIL**
  Run: `cmake --build --preset windows-mingw-release --target test_theme`
  Expected: FAIL (missing headers/sources).

- [ ] **Step 3: Implement `theme_tokens.h`, `light_palette`, `svg_icon_provider`, `pill_delegate`, `light.qss`, and SVG icons**
  Style `QMainWindow`, `QToolBar`, `QTableView` (34px row height, `#E5E7EB` hairlines, `#EFF6FF` selection), `QTabWidget`, `QDockWidget`, `QPushButton` (primary `#2563EB`, secondary `#FFFFFF` + `#D1D5DB` border), `QLineEdit`, `QScrollBar` (slim 8px light rail), and `QMenu` in `light.qss`. Set `QApplication::setStyle("Fusion")` before applying palette and stylesheet so Windows native dark/grey quirks never bleed through.

- [ ] **Step 4: Build and run `test_theme` to verify PASS**
  Run: `cmake --build --preset windows-mingw-release; if ($LASTEXITCODE -eq 0) { ctest --preset windows-mingw-release -R test_theme --output-on-failure }`
  Expected: PASS.

- [ ] **Step 5: Commit**
  Run: `git add client-qt/; git commit -m "feat(client-qt): implement Light-First design tokens, QSS, SVG icons, and PillDelegate"`

---

## Phase 1: Connector & Protocol Foundation

### Task 3: Go Teamserver Loopback-Only No-Auth Flag for Local Managed Mode

**Files:**
- Modify: `cmd/server/main.go`
- Create: `cmd/server/local_mode.go`
- Test: `cmd/server/local_mode_test.go` (verified in CI; locally verified via `gofmt`, `go vet`, `go build`)

**Interfaces:**
- Consumes: `server.Server.EnableNoAccountAuth()`, `config.Config.Server.ConsoleListen`, `config.Config.Server.ConsoleEnabled`.
- Produces:
  - CLI flags `-local-loopback-noauth` (bool) and `-console-listen` (string, e.g. `127.0.0.1:0`).
  - Function `validateLoopbackConsoleListen(addr string) error` — rejects any host other than `127.0.0.1` or `::1` or `localhost` when `-local-loopback-noauth` is set.
  - Stdout readiness line `CONSOLE_LISTEN=http(s)://127.0.0.1:<port>` printed once the console listener is bound.

- [ ] **Step 1: Write `cmd/server/local_mode_test.go`**
  Cover: `validateLoopbackConsoleListen("127.0.0.1:0")` returns nil; `validateLoopbackConsoleListen("0.0.0.0:8000")` and `validateLoopbackConsoleListen("10.0.0.5:8000")` return error; `resolveConsoleListen("127.0.0.1:0")` allocates an ephemeral port and formats `127.0.0.1:<port>`.

- [ ] **Step 2: Implement `cmd/server/local_mode.go` and wire flags in `cmd/server/main.go`**
  If `-console-listen` is non-empty, override `cfg.Server.ConsoleEnabled = true` and `cfg.Server.ConsoleListen`. If `-local-loopback-noauth` is true, call `validateLoopbackConsoleListen` first (fatal on error), resolve `:0` to a concrete port, call `srv.EnableNoAccountAuth()`, and print `CONSOLE_LISTEN=<url>` on stdout immediately before serving.

- [ ] **Step 3: Run local Go static checks (never `go test` on Windows)**
  Run: `gofmt -l cmd/server/; go vet ./cmd/server/...; go build ./cmd/server`
  Expected: empty `gofmt` output, `go vet` exit 0, `go build` exit 0.

- [ ] **Step 4: Commit**
  Run: `git add cmd/server/; git commit -m "feat(server): add loopback-restricted -local-loopback-noauth and -console-listen flags"`

---

### Task 4: Domain Models, `TransportIface`, `ApiClient` (CSRF + TLS TOFU) & `WsClient`

**Files:**
- Create: `client-qt/src/core/models.h` & `.cpp`
- Create: `client-qt/src/net/transport_iface.h`
- Create: `client-qt/src/net/api_client.h` & `.cpp`
- Create: `client-qt/src/net/ws_client.h` & `.cpp`
- Modify: `client-qt/CMakeLists.txt`
- Test: `client-qt/src/tests/test_net_protocol.cpp`

**Interfaces:**
- Consumes: Qt6 `Network`, `WebSockets`, JSON.
- Produces:
  - Domain structs in `namespace sovereign::core`: `Beacon`, `Task`, `Listener`, `EventItem`, `FileEntry`, `ProcessNode`, `CredentialItem`, `LootItem`, `BofItem`, `PivotItem`, `AuditRow`, `AiSession`, `AiMessage`, `AiToolApproval`, `ConnectionProfile`.
  - `class TransportIface : public QObject` (pure virtual async API methods + signals so UI/Store never depend on HTTP/WS directly).
  - `class ApiClient : public TransportIface` — manages `QNetworkAccessManager`, `QNetworkCookieJar`, per-request `X-CSRF-Token` extraction from `sovereign_csrf` cookie, TLS TOFU SHA-256 fingerprint verification (`tlsCertificateMismatch(host, expectedFp, actualFp)` signal), optional client `.p12`/PEM mTLS cert, and `sessionExpired()` signal on 401.
  - `class WsClient : public QObject` — `QWebSocket` to `/ws`, 60s heartbeat ping, 120s timeout, exponential backoff reconnect (cap 30s), outbox ring buffer (max 50 frames), emits `frameReceived(QString type, QJsonObject payload)`.

- [ ] **Step 1: Write failing test `client-qt/src/tests/test_net_protocol.cpp`**
  Test using a local `QTcpServer` mock HTTP server:
  1. `csrfHeaderAttachedFromLatestCookie` — verifies `POST` carries `X-CSRF-Token` matching the latest `sovereign_csrf` cookie even after a `GET` rotates the cookie (Review Focus #1).
  2. `sessionExpiredEmittedOn401WithoutLoop` — verifies a `401` emits `sessionExpired()` exactly once and does not loop (Review Focus #1).
  3. `tofuRejectsChangedCertFingerprint` — verifies `verifyTlsFingerprint(host, actualFp, trustedStore)` accepts matching fingerprint, requests confirmation on unknown host, and rejects mismatched fingerprint (Review Focus #2).
  4. `wsBackoffAndOutboxCap` — verifies reconnect delay doubles up to 30,000 ms and outbox sheds oldest frames past 50.
  5. `beaconJsonRoundTrip` — verifies parsing real `/api/agents` JSON payload into `QList<Beacon>`.

- [ ] **Step 2: Run test to verify FAIL**
  Run: `cmake --build --preset windows-mingw-release --target test_net_protocol`
  Expected: FAIL.

- [ ] **Step 3: Implement `models.h/.cpp`, `transport_iface.h`, `api_client.h/.cpp`, and `ws_client.h/.cpp`**
  All API endpoints must match `frontend/src/lib/api-paths.ts` verbatim (`/api/login`, `/api/me`, `/api/agents`, `/agents/:id/*`, `/api/listeners`, `/ws`, etc.).

- [ ] **Step 4: Build and run `test_net_protocol` to verify PASS**
  Run: `cmake --build --preset windows-mingw-release; if ($LASTEXITCODE -eq 0) { ctest --preset windows-mingw-release -R test_net_protocol --output-on-failure }`
  Expected: PASS.

- [ ] **Step 5: Commit**
  Run: `git add client-qt/; git commit -m "feat(client-qt): add core domain models, ApiClient (CSRF/TLS TOFU), and WsClient"`

---

### Task 5: `ServerLauncher` (Local Managed Mode), `AppState` Store & `ConnectDialog`

**Files:**
- Create: `client-qt/src/net/server_launcher.h` & `.cpp`
- Create: `client-qt/src/core/app_state.h` & `.cpp`
- Create: `client-qt/src/ui/dialogs/connect_dialog.h` & `.cpp`
- Modify: `client-qt/CMakeLists.txt`
- Test: `client-qt/src/tests/test_app_state.cpp`

**Interfaces:**
- Consumes: `TransportIface`, `ApiClient`, `WsClient`, `core::models`.
- Produces:
  - `class ServerLauncher : public QObject`: `startLocalServer(const QString& serverExePath, const QString& dataDir)`, `stopGracefully(int timeoutMs = 4000)`, signals `ready(QUrl consoleUrl)`, `failed(QString reason)`. Default `dataDir` resolves to `%AppData%\Sovereign\` (`QStandardPaths::AppDataLocation` normalized to `Sovereign`).
  - `class AppState : public QObject`: single client-side reactive store owning `beacons()`, `listeners()`, `events()`, `connectionStatus()`; subscribes to `WsClient::frameReceived` for incremental updates and exposes typed Qt signals (`beaconUpserted`, `beaconRemoved`, `taskUpdated`, `newBeaconArrived`, `eventAppended`).
  - `class ConnectDialog : public QDialog`: light-styled startup connector with two tabs — "本机一键启动" (launches `ServerLauncher`) and "连接远程 Teamserver" (saved profiles, host/port, credentials, optional mTLS cert, TOFU fingerprint confirmation modal).

- [ ] **Step 1: Write failing test `client-qt/src/tests/test_app_state.cpp`**
  Test:
  1. `wsBeaconCheckinUpsertsAndNotifiesNewBeacon` — verifies first-time beacon triggers `newBeaconArrived`, subsequent check-in only triggers `beaconUpserted`.
  2. `serverLauncherStopsChildWithoutOrphan` — starts a dummy sleep/ping subprocess via `ServerLauncher`, calls `stopGracefully(1000)`, asserts `state() == QProcess::NotRunning` (Review Focus #3).
  3. `defaultDataDirTargetsAppDataSovereign` — verifies default local data dir ends with `Sovereign`.

- [ ] **Step 2: Run test to verify FAIL**
  Run: `cmake --build --preset windows-mingw-release --target test_app_state`
  Expected: FAIL.

- [ ] **Step 3: Implement `server_launcher`, `app_state`, and `connect_dialog`**
  In `ServerLauncher`, parse `CONSOLE_LISTEN=` from child stdout, then probe `/api/me` before emitting `ready()`; on `stopGracefully()`, call `terminate()` then `waitForFinished(timeoutMs)` and fallback to `kill()` so SQLite is never left locked.

- [ ] **Step 4: Build and run `test_app_state` to verify PASS**
  Run: `cmake --build --preset windows-mingw-release; if ($LASTEXITCODE -eq 0) { ctest --preset windows-mingw-release -R test_app_state --output-on-failure }`
  Expected: PASS.

- [ ] **Step 5: Commit**
  Run: `git add client-qt/; git commit -m "feat(client-qt): add ServerLauncher, reactive AppState store, and ConnectDialog"`

---

## Phase 2: Main Workbench, Sessions Table, Inspector & Interactive Terminal

### Task 6: `MainWindow` Shell, System Tray & `Ctrl+K` Command Palette

**Files:**
- Create: `client-qt/src/ui/main_window.h` & `.cpp`
- Create: `client-qt/src/ui/dialogs/command_palette.h` & `.cpp`
- Modify: `client-qt/src/main.cpp`
- Modify: `client-qt/CMakeLists.txt`
- Test: `client-qt/src/tests/test_main_window.cpp`

**Interfaces:**
- Consumes: `AppState`, `TransportIface`, `ServerLauncher`, `ConnectDialog`, `theme::applyLightTheme`, `theme::svgIcon`.
- Produces:
  - `enum class WorkDomain { Overview, Sessions, InfraPayloads, OpsLoot, EventsAudit, AiSettings };`
  - `class MainWindow : public QMainWindow`:
    - 56px left icon rail (expandable to 184px) switching `QStackedWidget` across the 6 `WorkDomain`s.
    - Bottom `QDockWidget` (`workspaceDock`) hosting a closable/movable `QTabWidget` (supports detaching tabs or the dock to a second monitor).
    - Right 320px collapsible `QDockWidget`/drawer (`inspectorDrawer`).
    - 28px status bar (TLS lock, target URL, WS latency, online beacon count, active listener count, switch-server button).
    - `QSystemTrayIcon` (window `closeEvent` minimizes to tray; tray "退出" sets `m_forceQuit = true`, stops `ServerLauncher`, persists geometry/state via `QSettings`, and quits).
    - `openWorkspaceTab(const QString& key, const QString& title, QWidget* widget)` & `setInspectorWidget(QWidget* widget)`.
  - `class CommandPalette : public QDialog`: frameless centered modal triggered by `Ctrl+K`, fuzzy-matching beacons, domains, and actions.

- [ ] **Step 1: Write failing test `client-qt/src/tests/test_main_window.cpp`**
  Test:
  1. `closeEventHidesToTrayUntilForceQuit` — verifies `close()` ignores and hides window when tray is active; `quitApplication()` invokes shutdown callback and accepts close (Review Focus #3).
  2. `commandPaletteFiltersBeaconsAndDomains` — verifies typing `"dc01"` matches beacon `WIN-DC01` and typing `"ai"` matches AI Console domain.
  3. `openWorkspaceTabDeduplicatesByKey` — verifies opening `"terminal:beacon-1"` twice focuses the existing tab rather than duplicating it.

- [ ] **Step 2: Run test to verify FAIL**
  Run: `cmake --build --preset windows-mingw-release --target test_main_window`
  Expected: FAIL.

- [ ] **Step 3: Implement `main_window`, `command_palette`, and wire startup flow in `main.cpp`**
  `main.cpp` applies light theme → shows `ConnectDialog` → on accept, connects `ApiClient` + `WsClient` → launches `MainWindow` → binds `AppState::newBeaconArrived` to `QSystemTrayIcon::showMessage`.

- [ ] **Step 4: Build and run `test_main_window` to verify PASS**
  Run: `cmake --build --preset windows-mingw-release; if ($LASTEXITCODE -eq 0) { ctest --preset windows-mingw-release -R test_main_window --output-on-failure }`
  Expected: PASS.

- [ ] **Step 5: Commit**
  Run: `git add client-qt/; git commit -m "feat(client-qt): implement MainWindow shell, tray lifecycle, and Ctrl+K CommandPalette"`

---

### Task 7: Sessions Main View — Virtual-Scrolling `BeaconTableModel`, Context Menu & Inspector Drawer

**Files:**
- Create: `client-qt/src/models/beacon_table_model.h` & `.cpp`
- Create: `client-qt/src/ui/views/sessions_view.h` & `.cpp`
- Create: `client-qt/src/ui/views/beacon_inspector_drawer.h` & `.cpp`
- Modify: `client-qt/src/ui/main_window.cpp`
- Modify: `client-qt/CMakeLists.txt`
- Test: `client-qt/src/tests/test_beacon_table.cpp`

**Interfaces:**
- Consumes: `AppState`, `TransportIface`, `PillDelegate`, `MainWindow::openWorkspaceTab`.
- Produces:
  - `class BeaconTableModel : public QAbstractTableModel` (columns: Status pill, Hostname, Internal/External IP, User/Integrity pill, OS/Arch, PID/Process, Sleep/Jitter, Last Seen, Note/Tags; batch-coalesced updates via 100ms dirty timer for high-frequency check-ins).
  - `class BeaconFilterProxyModel : public QSortFilterProxyModel` (search query + status filter + tag filter).
  - `class SessionsView : public QWidget` (top toolbar with `[列表 | 拓扑]` segmented toggle, search input, status chips, bulk actions; `QTableView` with right-click context menu: 交互终端、文件浏览、进程树、远程桌面、屏幕监控、修改 Sleep、持久化、Token、配置、备注、卸载/终止).
  - `class BeaconInspectorDrawer : public QWidget` (320px right drawer showing selected beacon metadata, inline Sleep/Jitter editor, Note editor, and quick command buttons).

- [ ] **Step 1: Write failing test `client-qt/src/tests/test_beacon_table.cpp`**
  Test:
  1. `virtualModelHandles10000BeaconsFast` — inserts 10,000 `Beacon` records into `BeaconTableModel`, verifies `rowCount() == 10000`, filtering by hostname/IP completes in `< 50 ms`, and status column returns `PillKind::Online`/`Sleep`/`Offline` in `Qt::UserRole + 1` (Review Focus #4).
  2. `filterProxyMatchesStatusAndSearchText` — verifies combined status + text filtering.

- [ ] **Step 2: Run test to verify FAIL**
  Run: `cmake --build --preset windows-mingw-release --target test_beacon_table`
  Expected: FAIL.

- [ ] **Step 3: Implement `beacon_table_model`, `sessions_view`, and `beacon_inspector_drawer`**
  Wire single-click selection → `BeaconInspectorDrawer::setBeacon()`, double-click → `MainWindow::openWorkspaceTab("terminal:" + id, ...)`.

- [ ] **Step 4: Build and run `test_beacon_table` to verify PASS**
  Run: `cmake --build --preset windows-mingw-release; if ($LASTEXITCODE -eq 0) { ctest --preset windows-mingw-release -R test_beacon_table --output-on-failure }`
  Expected: PASS.

- [ ] **Step 5: Commit**
  Run: `git add client-qt/; git commit -m "feat(client-qt): add 10k-row BeaconTableModel, SessionsView, and BeaconInspectorDrawer"`

---

### Task 8: Dockable Multi-Tab Interactive Terminal Workspace

**Files:**
- Create: `client-qt/src/ui/workspaces/terminal_workspace.h` & `.cpp`
- Modify: `client-qt/src/ui/views/sessions_view.cpp`
- Modify: `client-qt/CMakeLists.txt`
- Test: `client-qt/src/tests/test_terminal_workspace.cpp`

**Interfaces:**
- Consumes: `TransportIface` (`POST /agents/:id/command`, `GET /agents/:id/tasks`), `AppState` (`taskUpdated`).
- Produces:
  - `class TerminalWorkspace : public QWidget`:
    - Default **light paper terminal** (`#FAFAFA` bg, `#111827` text, `#2563EB` prompt/command, `#047857` success, `#B91C1C` error) with one-click toolbar toggle to **dark slate** (`#1E2430`).
    - Bounded ring buffer (`maxBlockCount = 20000`) and 50ms coalesced append queue so 500 frames/sec cannot stall the GUI thread.
    - Command input bar with Up/Down history, `QCompleter` tab completion for built-in beacon commands (`shell`, `ls`, `ps`, `download`, `upload`, `sleep`, `bof`, `screenshot`, `whoami`, `kill`), inline `Ctrl+F` search bar, and "导出日志" button.

- [ ] **Step 1: Write failing test `client-qt/src/tests/test_terminal_workspace.cpp`**
  Test:
  1. `burstOutputIsCoalescedAndBounded` — pushes 25,000 log lines in a burst, flushes event loop, verifies `QPlainTextEdit::blockCount() <= 20000` and UI remains responsive (Review Focus #4).
  2. `historyNavigationAndThemeToggle` — verifies Up/Down recalls prior commands and toggling paper/dark updates palette background between `#FAFAFA` and `#1E2430`.

- [ ] **Step 2: Run test to verify FAIL**
  Run: `cmake --build --preset windows-mingw-release --target test_terminal_workspace`
  Expected: FAIL.

- [ ] **Step 3: Implement `terminal_workspace.h/.cpp` and wire into `SessionsView`**

- [ ] **Step 4: Build and run `test_terminal_workspace` to verify PASS**
  Run: `cmake --build --preset windows-mingw-release; if ($LASTEXITCODE -eq 0) { ctest --preset windows-mingw-release -R test_terminal_workspace --output-on-failure }`
  Expected: PASS.

- [ ] **Step 5: Commit**
  Run: `git add client-qt/; git commit -m "feat(client-qt): add dockable TerminalWorkspace with light paper/dark toggle and ring buffer"`

---

## Phase 3: Deep Beacon Workspaces & Topology Graph

### Task 9: File Browser (Chunked Transfers) & Process Tree Workspaces

**Files:**
- Create: `client-qt/src/models/file_tree_model.h` & `.cpp`
- Create: `client-qt/src/ui/workspaces/file_browser_workspace.h` & `.cpp`
- Create: `client-qt/src/ui/workspaces/process_tree_workspace.h` & `.cpp`
- Modify: `client-qt/src/ui/views/sessions_view.cpp`
- Modify: `client-qt/CMakeLists.txt`
- Test: `client-qt/src/tests/test_file_and_process.cpp`

**Interfaces:**
- Consumes: `TransportIface` (`/agents/:id/drives`, `/agents/:id/files/*`, `/agents/:id/transfers/*`, `/api/agents/:id/process-tree`, `/api/agents/:id/processes`, `/agents/:id/inject`, `/agents/:id/migrate`).
- Produces:
  - `class FileBrowserWorkspace : public QWidget` (drive selector, breadcrumb path bar, `QTreeView` + `FileTreeModel`, right-click download/upload/read/mkdir/rename/delete, streaming chunked transfer progress bar — never loads full file into RAM).
  - `class ProcessTreeWorkspace : public QWidget` (parent-child `QTreeView` built from PID/PPID, search filter, refresh, kill/migrate/inject actions).

- [ ] **Step 1: Write failing test `client-qt/src/tests/test_file_and_process.cpp`**
  Test:
  1. `processTreeBuildsParentChildHierarchyAndHandlesOrphans` — verifies flat PID/PPID JSON builds nested tree nodes without infinite cycles when PPID is missing or self-referential.
  2. `fileTreeModelSortsDirectoriesBeforeFiles` — verifies directory-first sorting and human-readable byte formatting.

- [ ] **Step 2: Run test to verify FAIL**
  Run: `cmake --build --preset windows-mingw-release --target test_file_and_process`
  Expected: FAIL.

- [ ] **Step 3: Implement `file_tree_model`, `file_browser_workspace`, and `process_tree_workspace`**

- [ ] **Step 4: Build and run `test_file_and_process` to verify PASS**
  Run: `cmake --build --preset windows-mingw-release; if ($LASTEXITCODE -eq 0) { ctest --preset windows-mingw-release -R test_file_and_process --output-on-failure }`
  Expected: PASS.

- [ ] **Step 5: Commit**
  Run: `git add client-qt/; git commit -m "feat(client-qt): add FileBrowserWorkspace and ProcessTreeWorkspace"`

---

### Task 10: Pure Qt 6 JPEG Remote Desktop / Screen Monitor & Beacon Config/Persistence/Token

**Files:**
- Create: `client-qt/src/ui/workspaces/screen_canvas_widget.h` & `.cpp`
- Create: `client-qt/src/ui/workspaces/remote_desktop_workspace.h` & `.cpp`
- Create: `client-qt/src/ui/workspaces/beacon_manage_workspace.h` & `.cpp` (tabs: Config/Sleep/KillDate, Persistence, Token, Traffic)
- Modify: `client-qt/src/ui/views/sessions_view.cpp`
- Modify: `client-qt/CMakeLists.txt`
- Test: `client-qt/src/tests/test_remote_desktop.cpp`

**Interfaces:**
- Consumes: `TransportIface` (`/agents/:id/screen/start|stop`, `/agents/:id/screenshot`, `/api/agents/:id/input`, `/agents/:id/set_sleep`, `/agents/:id/kill_date`, persistence/token/traffic endpoints).
- Produces:
  - `class ScreenCanvasWidget : public QWidget`:
    - Worker thread (`QThread`) JPEG decoder with **latest-frame-wins** single-slot atomic/mutex buffer (drops stale frames under backpressure, never queues unbounded frames).
    - `mapWidgetPointToRemote(const QPointF& widgetPt, const QSize& widgetSize, const QSize& remoteSize) -> std::optional<QPoint>` accounting for aspect-ratio letterboxing.
    - Pure `QPainter::drawImage` rendering (zero WebRTC/FFmpeg).
  - `class RemoteDesktopWorkspace : public QWidget` (Start/Stop stream, FPS/Quality selector, Snapshot save, Interactive input toggle sending mouse/key events to `/api/agents/:id/input`).
  - `class BeaconManageWorkspace : public QWidget` (Config, Persistence, Token, Traffic tabs).

- [ ] **Step 1: Write failing test `client-qt/src/tests/test_remote_desktop.cpp`**
  Test:
  1. `coordinateMappingHandlesLetterboxing` — verifies clicking center of a `1000x800` widget displaying a `1920x1080` frame maps to `(960, 540)` and clicking black letterbox bars returns `std::nullopt` (Review Focus #5).
  2. `latestFrameWinsDropsStaleFrames` — enqueues 10 JPEG frames while decoder is busy, verifies only the latest frame is decoded and emitted (Review Focus #5).

- [ ] **Step 2: Run test to verify FAIL**
  Run: `cmake --build --preset windows-mingw-release --target test_remote_desktop`
  Expected: FAIL.

- [ ] **Step 3: Implement `screen_canvas_widget`, `remote_desktop_workspace`, and `beacon_manage_workspace`**

- [ ] **Step 4: Build and run `test_remote_desktop` to verify PASS**
  Run: `cmake --build --preset windows-mingw-release; if ($LASTEXITCODE -eq 0) { ctest --preset windows-mingw-release -R test_remote_desktop --output-on-failure }`
  Expected: PASS.

- [ ] **Step 5: Commit**
  Run: `git add client-qt/; git commit -m "feat(client-qt): add pure Qt 6 JPEG RemoteDesktopWorkspace and BeaconManageWorkspace"`

---

### Task 11: Interactive Node Topology Graph (`QGraphicsView`)

**Files:**
- Create: `client-qt/src/ui/views/topology_view.h` & `.cpp`
- Modify: `client-qt/src/ui/views/sessions_view.cpp` (wire `[列表 | 拓扑]` switcher)
- Modify: `client-qt/CMakeLists.txt`
- Test: `client-qt/src/tests/test_topology_view.cpp`

**Interfaces:**
- Consumes: `AppState` (`beacons()`, `listeners()`), `theme::Tokens`.
- Produces:
  - `class TopologyView : public QGraphicsView` — light dot-grid canvas (`#F7F8FA` with `#E5E7EB` subtle dots), rounded white card nodes (`QGraphicsItem`) for Teamserver → Listeners → Beacons (including SMB/TCP pivot parent edges), wheel zoom, middle/drag pan, fit-to-view button, right-click beacon menu, double-click opens TerminalWorkspace.

- [ ] **Step 1: Write failing test `client-qt/src/tests/test_topology_view.cpp`**
  Test: `syncCreatesNodesAndPivotEdges` — feeds 1 listener + 2 beacons (one pivoted via the other) into `TopologyView::syncGraph()`, verifies exact node count (Teamserver + 1 Listener + 2 Beacons = 4) and edge count (3), and verifies updating beacon status changes node status color without recreating the whole scene.

- [ ] **Step 2: Run test to verify FAIL**
  Run: `cmake --build --preset windows-mingw-release --target test_topology_view`
  Expected: FAIL.

- [ ] **Step 3: Implement `topology_view.h/.cpp` and wire into `SessionsView`**

- [ ] **Step 4: Build and run `test_topology_view` to verify PASS**
  Run: `cmake --build --preset windows-mingw-release; if ($LASTEXITCODE -eq 0) { ctest --preset windows-mingw-release -R test_topology_view --output-on-failure }`
  Expected: PASS.

- [ ] **Step 5: Commit**
  Run: `git add client-qt/; git commit -m "feat(client-qt): add QGraphicsView interactive TopologyView"`

---

## Phase 4: Remaining Work Domains & AI Console

### Task 12: Overview, Infra & Payloads, Ops & Loot, and Events & Audit Views

**Files:**
- Create: `client-qt/src/models/task_table_model.h` & `.cpp`
- Create: `client-qt/src/models/event_list_model.h` & `.cpp`
- Create: `client-qt/src/ui/views/overview_view.h` & `.cpp`
- Create: `client-qt/src/ui/views/infra_payloads_view.h` & `.cpp` (Tabs: Listeners, Payload Generator, Malleable Profiles)
- Create: `client-qt/src/ui/dialogs/listener_dialog.h` & `.cpp`
- Create: `client-qt/src/ui/dialogs/payload_dialog.h` & `.cpp`
- Create: `client-qt/src/ui/views/ops_loot_view.h` & `.cpp` (Tabs: Credentials, Loot/Screenshots, BOF, Pivoting, OPSEC)
- Create: `client-qt/src/ui/views/events_audit_view.h` & `.cpp` (Tabs: Global Tasks, Live Events, Audit Chain Verify)
- Modify: `client-qt/src/ui/main_window.cpp`
- Modify: `client-qt/CMakeLists.txt`
- Test: `client-qt/src/tests/test_domain_views.cpp`

**Interfaces:**
- Consumes: `AppState`, `TransportIface`, `PillDelegate`, `theme::Tokens`.
- Produces: Complete widgets for `WorkDomain::Overview`, `WorkDomain::InfraPayloads`, `WorkDomain::OpsLoot`, and `WorkDomain::EventsAudit` bound into `MainWindow`'s `QStackedWidget`.

- [ ] **Step 1: Write failing test `client-qt/src/tests/test_domain_views.cpp`**
  Test:
  1. `overviewKpiCountsReflectAppState` — verifies KPI cards update live when beacons/listeners/events change.
  2. `listenerDialogValidatesPortAndBindAddress` — verifies port out of `1..65535` is rejected before submission.
  3. `eventListModelCapsHistoryAndFiltersBySeverity` — verifies live event model bounds rows and filters cleanly.

- [ ] **Step 2: Run test to verify FAIL**
  Run: `cmake --build --preset windows-mingw-release --target test_domain_views`
  Expected: FAIL.

- [ ] **Step 3: Implement the four domain views, models, and dialogs; register them in `MainWindow`**

- [ ] **Step 4: Build and run `test_domain_views` to verify PASS**
  Run: `cmake --build --preset windows-mingw-release; if ($LASTEXITCODE -eq 0) { ctest --preset windows-mingw-release -R test_domain_views --output-on-failure }`
  Expected: PASS.

- [ ] **Step 5: Commit**
  Run: `git add client-qt/; git commit -m "feat(client-qt): implement Overview, Infra/Payloads, Ops/Loot, and Events/Audit views"`

---

### Task 13: AI Console (SSE Streaming + Tool Approval) & Settings View

**Files:**
- Create: `client-qt/src/net/sse_parser.h` & `.cpp`
- Create: `client-qt/src/ui/views/ai_console_view.h` & `.cpp`
- Create: `client-qt/src/ui/views/settings_view.h` & `.cpp`
- Create: `client-qt/src/ui/views/ai_settings_view.h` & `.cpp` (Tab container for `WorkDomain::AiSettings`)
- Modify: `client-qt/src/net/api_client.h` & `.cpp` (add streaming SSE request method for `/api/ai/chat/stream` + `/api/ai/sessions` + tool approval endpoints)
- Modify: `client-qt/src/ui/main_window.cpp`
- Modify: `client-qt/CMakeLists.txt`
- Test: `client-qt/src/tests/test_ai_console.cpp`

**Interfaces:**
- Consumes: `ApiClient` (streaming `QNetworkReply::readyRead`), `AppState` (active beacons list for context selector).
- Produces:
  - `class SseParser` — incremental UTF-8 line parser handling split TCP chunks, `event:`/`data:` frames, and `[DONE]`.
  - `class AiConsoleView : public QWidget` — left session list (new/switch/delete session), center `QTextBrowser` Markdown stream view with incremental delta append, inline **Tool Call Approval Card** (shows tool name, arguments JSON, Approve/Reject buttons calling backend review endpoint), bottom prompt composer with Beacon context picker and Stop Stream button.
  - `class SettingsView : public QWidget` — Teamserver config viewer/editor, saved connection profiles, and Local Managed Mode settings.

- [ ] **Step 1: Write failing test `client-qt/src/tests/test_ai_console.cpp`**
  Test:
  1. `sseParserHandlesChunkBoundariesAndMultibyteUtf8` — feeds SSE payload split mid-line and mid-UTF-8 character, verifies exact reassembled events.
  2. `aiConsoleRendersToolApprovalCardAndEmitsDecision` — injects a `tool_approval_required` SSE event, verifies approval card appears with Approve/Reject actions and triggers `approveToolCall(callId, true)`.

- [ ] **Step 2: Run test to verify FAIL**
  Run: `cmake --build --preset windows-mingw-release --target test_ai_console`
  Expected: FAIL.

- [ ] **Step 3: Implement `sse_parser`, `ai_console_view`, `settings_view`, and `ai_settings_view`**

- [ ] **Step 4: Build and run `test_ai_console` to verify PASS**
  Run: `cmake --build --preset windows-mingw-release; if ($LASTEXITCODE -eq 0) { ctest --preset windows-mingw-release -R test_ai_console --output-on-failure }`
  Expected: PASS.

- [ ] **Step 5: Commit**
  Run: `git add client-qt/; git commit -m "feat(client-qt): implement AI Console (SSE streaming + tool approval) and Settings view"`

---

## Phase 5: Packaging, CI, Gate Migration & Legacy Decommission

### Task 14: Windows Packaging, CI Job, Go Static Gate Migration & Decommission of Wails/React

**Files:**
- Create: `scripts/build-qt-client.ps1` (builds `sovereign-qt.exe` + `sovereign-server.exe`, runs `windeployqt --release --no-translations --no-opengl-sw`, outputs `dist/sovereign-qt/`)
- Create: `scripts/check-backend-gates.mjs` (migrates all ~20 Go backend static gates out of `frontend/scripts/` — `check:route-auth`, `check:context-keys`, `check:error-sanitization`, `check:tx-queries`, `check:command-separators`, `check:tenant-scope`, `check:owner-scope`, `check:mitre-coverage`, `check:runtime-paths`, `check:discarded-results`, `check:http-status`, `check:guarded-clients`, `check:goroutine-recovery`, `check:test-stdio`, `check:etag-impl` — preserving exact gate logic without weakening any rule)
- Modify: `.github/workflows/ci.yml` (add `windows-qt-client` job using `jurplel/install-qt-action` for Qt 6.8 + CMake + `ctest`; switch Go static gates job to `node scripts/check-backend-gates.mjs`)
- Modify: `README.md`, `AGENTS.md`
- Delete (ONLY after end-to-end acceptance of `dist/sovereign-qt/sovereign-qt.exe`): `desktop/`, `frontend/`, `scripts/build-desktop.ps1`

**Interfaces:**
- Consumes: All tasks 1–13 passing `ctest` and `cmd/server` building cleanly.
- Produces: Self-contained `dist/sovereign-qt/` Windows distribution, green `windows-qt-client` CI job, standalone `node scripts/check-backend-gates.mjs` gate runner, and clean repo free of Wails/React/WebView2.

- [ ] **Step 1: Create `scripts/build-qt-client.ps1` and run a full Release build**
  Run: `powershell -ExecutionPolicy Bypass -File scripts/build-qt-client.ps1`
  Expected: `dist/sovereign-qt/sovereign-qt.exe` and `dist/sovereign-qt/sovereign-server.exe` created; all `ctest` suites green.

- [ ] **Step 2: End-to-end smoke acceptance on `dist/sovereign-qt/sovereign-qt.exe`**
  Verify: (a) Local Managed Mode starts `sovereign-server.exe` and connects cleanly, (b) Overview/Sessions/Topology/Terminal/Files/Process/JPEG Remote Desktop/Listeners/Payloads/Ops/Events/AI Console all work, (c) close hides to tray and tray "退出" terminates `sovereign-server.exe` cleanly.

- [ ] **Step 3: Migrate Go backend static gates to `scripts/check-backend-gates.mjs` and verify**
  Run: `node scripts/check-backend-gates.mjs`
  Expected: All migrated Go backend gates exit 0 with zero regressions.

- [ ] **Step 4: Add `windows-qt-client` to `.github/workflows/ci.yml` and remove legacy `desktop/` & `frontend/`**
  Update `.github/workflows/ci.yml`, `.githooks/pre-push`, `README.md`, and `AGENTS.md` to reflect the Qt 6 Widgets client and standalone Go backend gates. Remove `desktop/`, `frontend/`, and `scripts/build-desktop.ps1`.

- [ ] **Step 5: Run final local verification & commit**
  Run: `gofmt -l cmd/ internal/ pkg/; go vet ./internal/auditchain/... ./internal/config/... ./internal/crypto/... ./internal/db/... ./internal/malleable/... ./internal/obfuscation/... ./internal/server/... ./pkg/... ./cmd/...; go build ./cmd/...; node scripts/check-backend-gates.mjs; ctest --preset windows-mingw-release --output-on-failure`
  Expected: All exit 0. Commit and push to verify CI green.
