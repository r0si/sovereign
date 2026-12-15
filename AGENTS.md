# AGENTS.md

Instructions for AI coding agents working in this repository.

## Environment & Execution Rules (Windows PowerShell 5.1)

- Shell is **Windows PowerShell 5.1**, not bash: `head`, `grep`, `rm`, `&&` do not work. Use `Select-Object -First N`, `Select-String`, `Remove-Item`, and `if ($?) { ... }`.
- Use `-LiteralPath` for paths containing brackets/spaces; prefer full cmdlet names over aliases.
- **Do not author Go/Markdown source through the shell** (`Set-Content`/`Get-Content`/`[IO.File]::WriteAllLines` corrupt UTF-8 or emit CRLF). Use the dedicated read/edit/write tools, keep LF line endings, and run `gofmt -l`.
- **No local Windows backend test executables**: do not run `go test` or `*.test.exe` on this workstation (they trigger interactive security confirmations). Run backend tests in CI or an isolated environment; report unexecuted backend tests as pending, not passed. Local static checks (`npm run check`, `npm run test`, `npm run lint`, `npx tsc --noEmit`, `gofmt`, `go vet`, `go build ./...`) remain available. Do not weaken tests/gates or bypass system protection.

## Completion Contract & Acceptance Criteria

"Done" for an optimization round requires every applicable criterion green (recheck tip SHA and deployment before declaring done):

1. **CI on tip**: `completed/success` (only Fuzz skipped).
2. **`npm run check`**: green (`nav-perms`, bundle ≤ 675 kB public / 720 kB authenticated / 5.0 MB total, `webdist` byte-identical, all static gates).
3. **Lint / gosec debt**: `windows=0`, `linux=0` (`scripts/lint-backlog.txt`).
4. **Go coverage**: ≥ **58%** (`.github/workflows/ci.yml`).
5. **Frontend coverage**: ≥ **44.5%** (`frontend/scripts/check-coverage.mjs`).
6. **Demo container**: image pin matches GHCR `edge` (`deploy/demo/verify-image.sh`), boot log error patterns at 0, `/ready` & `/health` 200, read-only boundary assertions green.
7. **Docs / Pages**: live 200s (`https://r0si.github.io/sovereign/`, `/sitemap.xml`, GitHub wiki).
8. **Knowledge search**: `TestSearchRerankerLiftsPhraseRecall` green in CI (200-chunk SQLite corpus).
9. **Backup restore drill**: row counts match across `users`, `implants`, `tasks`, `tenants`, `agent_groups`, `agent_tags` on both `deploy/demo/restore-drill.sh` and CI `scripts/ci-pg-restore-drill.sh`.

Coverage floors and bundle budgets are **ratchets**: raise them in the same commit that improves them; never lower a floor to make a regression pass.

## Project Overview

Sovereign (version in `VERSION`: `2.7.1`) is a Go (`net/http` + Gin + PostgreSQL) C2 server with a Vite + React TypeScript operator console embedded into the Go binary.

- Server binary: `sovereign-server.exe` (`go build ./cmd/server`), default port **8000**, config `config.yaml`.
- Database: PostgreSQL in production (`gorm.io/driver/postgres`, default pool 10/5 via `server.db_max_open_conns` / `db_max_idle_conns`); pure-Go SQLite (`github.com/glebarez/sqlite`, no cgo, pool clamped to 1) for in-memory unit tests only.
- Go version: `go.mod` specifies `1.26.0` with `toolchain go1.26.12`. The Dockerfile builder (`golang:1.26.12-alpine`) must match `toolchain` (`check:docker-go-version` enforces this; `.github/dependabot.yml` ignores `golang`).
- Node version: **24.15+** floor.

## Frontend Build, Embedding & Verification

- Build from `frontend/`: `npm run build` → `frontend/out`.
- Embedded via `//go:embed all:dist` in `internal/webdist/webdist.go` (`internal/webdist/dist`).
- **Canonical sync**: `scripts/build-embedded.ps1` (cleans + copies `frontend/out/*` → `internal/webdist/dist` + runs `scripts/normalize-webdist.mjs`). Verify with `node scripts/check-webdist.mjs`.
- **Cross-platform byte-identity**:
  - Keep LF checkout (`git config core.autocrlf false`) so Vite does not emit `\r\r\n`.
  - Keep CSS target pinned to `safari16` in `vite.config.ts` (prevents lightningcss `oklch()`→`lab()` float drift).
  - Never give two frontend modules the same basename (chunk disambiguation differs between Windows and Linux).
  - Refresh Linux bundle if needed via `.github/workflows/webdist-export.yml`.
- If uncommitted frontend edits make `frontend/out` diverge from committed `internal/webdist/dist`, restore `frontend/out` from `internal/webdist/dist` — do not commit a mixed dist.
- Verification commands (from `frontend/`): `npm run build`, `npm run check`, `npm run test`, `npm run lint`, `npx tsc --noEmit`, `npm run gen:openapi`.

## Static Gates (`npm run check` & `npm run check:pre`)

When adding a gate, wire it into **both** `check` and `check:pre`. Never weaken a gate to pass a change.

| Gate | Enforces |
|---|---|
| `check:route-auth` | Every mutating route across all server files has `RequirePermission`/`RequireRole` or an explicit authorizer (identity/scoping helpers alone do not count). |
| `check:context-keys` | Every Gin `c.Get*` key is written by production code. |
| `check:error-sanitization` | 5xx responses return literals or `sanitizeError(...)`, never raw `err.Error()`. |
| `check:tx-queries` | No outer pool queries inside `Transaction(...)` blocks (prevents SQLite single-conn deadlock). |
| `check:command-separators` | Task commands joined with `"|"` validate fields first (`validateCommandArg` / `credentialCommandHasSeparator`). |
| `check:tenant-scope` | `tenantScope`/`auditTenantScope` only target models with a `tenant_id` column (exceptions: `// check:tenant-scope-ok`). |
| `check:owner-scope` | Handlers accessing tenantless tables by id scope through the owning relationship. |
| `check:mitre-coverage` | Every task type in `attackTacticMap` is a dispatchable spec in `pkg/protocol`. |
| `check:runtime-paths` | Server file ops do not use CWD-relative paths (implants exempt). |
| `check:docker-context` | Dockerfile `COPY` covers all transitive in-module Go imports. |
| `check:docker-go-version` | Dockerfile builder Go version matches `go.mod` `toolchain`. |
| `check:nav-perms` | Sidebar `perms` align with backend route permissions. |
| `check:discarded-results` | Delivery/notification/webhook errors are never discarded (`_ =` or bare calls). |
| `check:http-status` | Outbound HTTP calls check `StatusCode` within 45 lines. |
| `check:guarded-clients` | Outbound SSRF-guarded client lives solely in `guarded_client.go`. |
| `check:goroutine-recovery` | Request-path goroutines include `defer recover()`. |
| `check:test-stdio` | Tests never close `os.Stdout`/`os.Stderr` when cleaning up sinks. |
| `check:etag-impl` | `If-None-Match` parsing lives solely in `etag.go` (`etagMatches` / `ifNoneMatch`). |
| `check:envelope-reads` | Raw (`unwrap: false`) frontend reads go through an envelope helper. |

## Core Backend Invariants

- **Tables without `tenant_id`**: `findOrFail` does not scope by tenant. Scope `agent_status_events`/`one_shot_tasks` through `implants`; `scripts`/`bof_files`/`phishing_templates`/`phishing_campaigns`/`workflows` through `creatorScope`; `ai_attachments`/`ai_chat_sessions` through owner + tenant; `custom_roles` is global admin-only. (`agent_tags`, `agent_groups`, `auto_tag_rules` have `tenant_id`.)
- **In-memory registries**: Always evict lazily on the read path (not only in the 24h `runPeriodicCleanup` sweep). Single-flight reservations must carry expirations (`screenMonitorImplants` / `screenMonitorOps`: 2m, `ntlmRelayStore`: 12h, backup `.fbk.tmp`: 1h, `socksRelayEngine`: 5m, `login_geos`: 7d TTL). Drop payload buffers when sessions end.
- **Audit chain**: Legacy hash is unkeyed; Ed25519 signing via `crypto.audit_signing_key` (`FORGEC2_AUDIT_SIGNING_KEY`) authenticates new rows and `/audit/chain/anchor`. Any deletion must write an `audit_purge` marker first. `/ready` reports chain warnings but stays ready.
- **CSRF**: `POST /api/login` sets `sovereign_csrf` to `DeriveCSRFToken(session, csrf_key)`. `CSRFProtect` validates both cookie and `X-CSRF-Token` header on mutations and rotates the cookie on GET/HEAD. E2E flows must login → authenticated GET → mutate with `X-CSRF-Token`.
- **Plane separation**:
  - `server.console_enabled: false` runs beacon-only (no `/login`, SPA, `/ws`, or operator API — all 404).
  - `server.console_listen` splits the operator plane onto a second Gin engine + listener in the same process (bind failure is fatal).
- **CI test notes**:
  - `go vet ./internal/... ./pkg/... ./cmd/...` excludes `internal/payload/agent` (intentional `unsafe.Pointer` usage; Windows `-race` also trips `checkptr` there, so race tests run on Linux CI).
  - `gofmt` is required on all changed Go files.

## Plugins, Handover Bundles & CLI Utilities

- **Plugin authoring**: Packages contain `manifest.yaml` + entry file (`docs/schemas/plugin-manifest.schema.json`, `docs/PLUGIN_TIERS.md`, `examples/wasm/hello-report`).
  - Scaffold: `go run ./cmd/plugin-init -name <name> -type <command|hook|report> -interpreter <interp> -dir <dir>`
  - Validate & dry-run: `go run ./cmd/plugin-check <dir> -run` (exit code 1 on errors; warnings pass).
  - Sign: `PLUGIN_SIGNING_KEY=<seed> go run ./cmd/sign-plugin <dir>` (`-gen` to generate key). Only `wasm` is sandboxed.
- **AI plugin tools** (`create_plugin`, `run_plugin`, `update_plugin`, `delete_plugin`): stdout ABI is one JSON object (`{"success":true,"output":"..."}` or `{"success":false,"error":"..."}`). Creating/updating never executes; AI may only modify/delete `author == "sovereign-ai"` plugins; failed creation cleans up only what it created.
- **Handover bundles** (`GET /api/engagements/{id}/bundle`): zips summary, timeline, audit, agents, metadata-only credentials, IOCs, plugins, and `MANIFEST.json` (SHA-256 per member; always included). Optional Ed25519 signing via `FORGEC2_BUNDLE_SIGNING_KEY`; `signature.valid` is distinct from `trusted` (requires `?public_key=` on `/bundle/verify`).
- **Utilities**:
  - Reset password: `go run ./cmd/reset-password -db data/db/sovereign.db -user <user> -pass <newpass>`
  - Mint registration secret: `go run ./cmd/mint-reg-secret -config config.yaml` (`-tenant <n>` optional)
  - C-Implant E2E: `scripts/e2e-c-implant.bat <HOST> <PORT> <USER> <PASS> <AGENT_ID> [TASK_TYPE] [COMMAND]` (builds in `proto/c-implant/`).

## Deploying & Releasing

- Local deploy script: `powershell -ExecutionPolicy Bypass -File scripts/deploy.ps1` (Windows) or `bash scripts/deploy.sh` (Linux/macOS) — handles build, webdist sync, checks, detached restart, health probes, and `.prev` rollback.
- Manual detached start on Windows must redirect stdout/stderr (`-RedirectStandardOutput logs\stdout.log -RedirectStandardError logs\stderr.log`) so the process does not hold caller console handles.
- GitHub Release publication is retired; pushing `v*` tags must not publish binaries or containers. The container workflow (`.github/workflows/container.yml`) is independent; do not dispatch it implicitly.
