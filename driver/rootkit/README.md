# Rootkit 驱动插件工程（kernel_rootkit 模块对应）

> 对应路线图 P4 §6.2 与可选 agent 模块 `kernel_rootkit`（8 个 `rootkit_*` 任务）。
> **仅用于隔离测试 VM（启用驱动测试签名/DVCI）**，仓库不构建、不签名、不加载该驱动，也**不保证**驱动签名与 Win11 HVCI 兼容性。

## 文件

| 文件 | 作用 |
|---|---|
| [public.h](public.h) | 用户态 agent 与驱动共享的 IOCTL 码与结构布局（`rootkit_control_windows.go` 硬编码同一组值） |
| [rootkit.c](rootkit.c) | 参考驱动：`DriverEntry` → `\Device\SovereignRootkit` + `\??\SovereignRootkit`（即 `\\.\SovereignRootkit`）；在 `\\.\SovereignRootkit` 上处理 `RK_IOCTL_*` |
| [Makefile](Makefile) | 操作员在本机用 WDK（x64 `km` 头文件与库）编译并测试签名（`nmake /f Makefile`），产物不入库 |

## 接口契约

| 任务 | IOCTL | 输入 | 输出 |
|---|---|---|---|
| `rootkit_load` | SCM 安装并启动 `.sys`，再打开设备读状态 | `<driver_path>[\|<service>]` | 服务名、路径、状态 JSON |
| `rootkit_status` | `0x222400` | 无 | `RK_STATUS_RESPONSE`：版本、hide/protect 计数、flags；附加服务状态 |
| `rootkit_hide` / `rootkit_unhide` | `0x222404` | `RK_HIDE_REQUEST`：`Kind`（file/dir/regkey/regvalue/process）、`Remove`、`Target` (UTF-16) | 4 字节状态 |
| `rootkit_protect` / `rootkit_unprotect` | `0x222408` | `RK_PROTECT_REQUEST`：`Remove`、`Name` (UTF-16 进程映像名) | 4 字节状态 |
| `rootkit_inject` | `0x22240C` | `RK_INJECT_REQUEST`（pid、shellcode 长度）+ shellcode 字节（上限 64 KiB） | 8 字节状态 |
| `rootkit_unload` | 先 `0x222410`（清空列表），再停服务并删除 | 可选服务名 | 结果文本 |
| （未单独暴露） | `0x222410` | 无 | 清空所有列表（`rootkit_unload` 内部使用） |

## 参考实现已包含 / 有意未包含

- **已包含**：设备与符号链接创建、缓冲 IO、全部 IOCTL 分发；五类目标的隐藏列表存储与去重（`RK_IOCTL_HIDE` 的 add/remove 与计数）；保护镜像列表存储与计数；清除；卸载时释放列表、删除符号链接与设备。
- **有意未包含**（`rootkit.c` 末尾有说明）：
  1. **minifilter 文件/目录隐藏的实际执行**：需要 `FltRegisterFilter` 与 altitude；参考驱动只保存列表、在 STATUS 里报告，不挂载文件系统过滤。
  2. **注册表键/值隐藏的实际执行**：需要 `CmRegisterCallbackEx` 并在回调中改写枚举结果；参考驱动只保存列表。
  3. **进程/句柄保护的实际执行**：需要 `ObRegisterCallbacks` 的进程句柄预操作回调去剥离 `PROCESS_TERMINATE` 等访问位；该回调影响全机安全产品，未在参考驱动中注册。
  4. **`rootkit_inject` 的内核 APC 注入**：需要按目标 Windows 版本解析 `EPROCESS` 或走受支持的 `ZwAllocateVirtualMemory`/`KeStackAttachProcess`/`KeInsertQueueApc` 序列；参考驱动对该 IOCTL 返回 `STATUS_NOT_SUPPORTED`，**不谎报成功**。agent 侧会如实把 `DeviceIoControl` 的失败作为错误返回。
- **结论**：这是一个**接口完整、可编译的参考框架**，不是开箱即用的隐藏/注入成品；真实执行逻辑需操作员针对目标 Windows 版本补全并在测试 VM 验证。unsupported 的 IOCTL 会返回真实错误码，agent 的 `rootkit_*` 任务因此会报错而不是假装成功。

## 安全与验证注意

- 参考驱动不捆绑任何签名证书；正式环境需要操作员自备有效签名的同接口驱动。
- `rootkit_load` 走 SCM（`CreateService` + `StartService`，`\??\<path>` 镜像路径）；启动失败会删除本次创建的服务并返回错误码（驱动未签名时的常见错误）。
- Win11 HVCI 开启与更新后的真实驱动行为另行记录；**驱动签名与 HVCI 兼容性不由本仓库保证**。
- 按 AGENTS.md，本机不加载、不测试该驱动；CI 不编译 `driver/` 目录；Go 侧新测试在 CI 执行。
