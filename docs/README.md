# Documentation

Where to read, by what you are trying to do. Every page in this directory is listed here; the test
`TestDocsIndexListsEveryPage` fails when one is added without an entry — a document nobody can find is a document
nobody reads.

## Using the console

| Page | What it answers |
|---|---|
| [TERMINOLOGY.md](TERMINOLOGY.md) | The words this product uses, and what they mean here |
| [REMOTE_DESKTOP.md](REMOTE_DESKTOP.md) | Screen control: how it is negotiated and what it needs |
| [FILE_INTELLIGENCE.md](FILE_INTELLIGENCE.md) | File listing, download and the intelligence around them |
| [LISTENER_TLS.md](LISTENER_TLS.md) | Certificate handling for listeners |

## Running it

| Page | What it answers |
|---|---|
| [CAPACITY.md](CAPACITY.md) | How many agents/rows the storage and the caches are sized for |
| [RELEASES_ROLLOUTS.md](RELEASES_ROLLOUTS.md) | Signed agent releases, phased fleet rollouts, observation windows and rollback |
| [PARITY_PLAN.md](PARITY_PLAN.md) | Silver Fox (ValleyRAT / Winos) capability parity roadmap: gaps, new tasks/modules, milestones and acceptance |
| [SYSADMIN.md](SYSADMIN.md) | System administration tasks: service control, WinINET proxy, hosts file, registry listing, power/session and operator messages |
| [INTERACTION_MEDIA.md](INTERACTION_MEDIA.md) | Interaction, media and browser automation (P2): two-way chat, screen recording, hidden desktop, browser automation over CDP |
| [SYSTEM_DEPTH_DATA.md](SYSTEM_DEPTH_DATA.md) | P3 system depth and client data: NTFS USN fast search, Defender exclusions, credential purge, Telegram packing, QQKey extraction and QQ database decryption |
| [KERNEL_PLUGINS_STRESS.md](KERNEL_PLUGINS_STRESS.md) | P4/P5 kernel & driver control plane, rootkit driver plugin, resident module host, bounded stress testing, delivery-kit zip and pure-Go QR codes |
| [AUDIT_INTEGRITY.md](AUDIT_INTEGRITY.md) | What the audit chain detects, and what it does not |

## Handing evidence to someone else

| Page | What it answers |
|---|---|
| [DIAGNOSTICS.md](DIAGNOSTICS.md) | The endpoints that answer questions and change nothing, and the few that do |
| [AUTOMATION_RULES.md](AUTOMATION_RULES.md) | Writing a rule: which events exist, how payload fields are addressed, and why matching fails closed |
| [DIRECT_SYSCALLS.md](DIRECT_SYSCALLS.md) | The syscall parsers that exist, what is deliberately not wired, and the two switching options |
| [TASK_RETRIES.md](TASK_RETRIES.md) | Which task types are re-issued automatically after a failure, and why the rest never are |
| [AUDIT_EXPORT.md](AUDIT_EXPORT.md) | Verifying an exported audit log |

## Extending it

| Page | What it answers |
|---|---|
| [AGENT_MODULES.md](AGENT_MODULES.md) | The agent's module layout and how to add one |
| [TRANSPORT_E2E.md](TRANSPORT_E2E.md) | The transport end-to-end checks and how to run them |

## The console frontend

| Page | What it answers |
|---|---|
| [FRONTEND_CONVENTIONS.md](FRONTEND_CONVENTIONS.md) | Pages, hooks, API calls, tokens, spacing and component conventions |
| [FRONTEND_PERF.md](FRONTEND_PERF.md) | The bundle and first-paint budgets, and what spends them |
| [FRONTEND_API_PATHS.md](FRONTEND_API_PATHS.md) | The frontend/backend path contract |
