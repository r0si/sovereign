# AGENTS.md

Instructions for AI coding agents working in this repository.

## Important: This is a Windows PowerShell 5.1 environment
The `bash` tool runs **PowerShell 5.1**, not bash. Adapt accordingly:
- `head`, `grep`, `rm`, `&&` DO NOT work. Use `Select-Object -First N`, `Select-String`, `Remove-Item`, and chain sequential dependent commands with `if ($?) { ... }`.
- Use `-LiteralPath` for paths containing brackets/spaces.
- Do NOT use `Set-Content`/`Get-Content` on Go source files (corrupts UTF-8). Use the dedicated edit/write tools instead.
- Prefer full cmdlet names (`Get-ChildItem`, `Remove-Item`) over aliases.
- `cd` is discouraged; use the `workdir` parameter of the shell tool instead.

### Local backend test execution

- Do not run Windows backend test binaries (including `server.test.exe`) on this workstation: they trigger a security confirmation requiring user interaction. This includes launching them indirectly through `go test`.
- Run backend execution tests in CI or an isolated environment instead. Local source/static checks and build-only validation remain available; do not disable system protection, add exclusions, or suppress security prompts to make tests run.
- Keep every existing backend test and quality gate. An unexecuted or interrupted test is pending, not passed; report that limitation explicitly.

### Completion contract

"Done" for an optimization round = every applicable box checked, not "looks clean":

- `npm run check` green (nav-perms 16/16, webdist byte-identical, bundle ≤ 675 kB public / 720 kB authenticated, coverage ≥ 44.5%).
- CI on the tip is `completed/success` (fuzz alone skipped).
- When a container image ships, the demo host pins the new digest by UI or
  compose value and the boundary checks (read-only edges, 404 controls) pass.
- Every numbers claim (floors, measurements) is updated in the same commit
  that raises it — a floor never raised stops guarding anything.

### Objective acceptance criteria ("提升C2功能，优化产品体验")

The objective is open-ended and has no natural terminal state. This
repository measures "improved" against the following concrete, checkable
criteria instead of vibes:

These criteria remain mandatory. The 2026-12-07 evidence snapshot below names the exact run and SHA it
measured; it is not a promise about a later tip. Recheck the SHA and deployment before declaring a
round complete.

| # | Criterion | Last evidence / remaining verification |
|---|---|---|
| 1 | CI on the tip is `completed/success` (fuzz skipped) | Run [47672995494](https://github.com/r0si/sovereign/actions/runs/47672995494) on `f4a3ed44e1` (2026-12-07): every job success, only Fuzz skipped. Recheck the SHA after this evidence edit. |
| 2 | `npm run check` green (nav-perms 16/16, bundle ≤ 675kB public / 720kB authenticated critical / 5.0MB total, webdist byte-identical) | Local 2026-12-07: nav-perms 16/16 (flat sidebar), 643 kB public / 690 kB authenticated, 284 dist files byte-identical, route-auth 371 mutating routes gated; the same step is green in run 47672995494. |
| 3 | Gosec / lint debt at 0 on both GOOS targets | golangci-lint v2.14.0 full tree 2026-12-07: windows 0, linux 0; `scripts/lint-backlog.txt` ceilings `windows=0`, `linux=0`; the lint job is green in run 47672995494. |
| 4 | Go statement coverage ≥ 58% | **60.5%** from the CI coverage step in run 47672995494 (floor 58%). |
| 5 | Frontend statements ≥ 44.5% | **48.18%** (11,468 / 23,801 statements) in the CI frontend job, run 47672995494; floor 44.5%. |
| 6 | Demo image pin matches GHCR `edge` digest; boot log error patterns at 0; read-only boundary assertions green | 2026-12-07, redeployed: the host runs `ghcr.io/r0si/sovereign@sha256:1cf93b10…` (the multi-arch `edge` build of `ec576f29`, container run 47742971060) and `verify-image.sh` reports content-identical. `docker compose` health is `healthy`, `/ready` 200, `/health` 200 with `demo_mode:true`, and the fleet API answers 0 agents. The three stale-driver boot patterns are 0; `/ws`, `/extc2/ws`, `/payloads/*`, `/api/v1/collect` and phishing landing/oauth 404, every non-auth POST 403. The historical audit fork at row 4315 still appears in `backup_restore.last_error`, but the new server treats the successful checkpoint as authoritative and no longer answers 503. |
| 7 | Wiki / Pages / sitemap live with 200s | 2026-12-07: `https://r0si.github.io/sovereign/` 200, `/sitemap.xml` 200, the GitHub wiki 200. |
| 8 | Knowledge search: recall@5 regression test green in CI over a 200-chunk corpus (SQLite path) | `TestSearchRerankerLiftsPhraseRecall` (200-chunk, SQLite) green in run 47672995494. |
| 9 | Demo backup restore drill: row counts match after a real restore; CI mirrors the dump → scratch restore → count check on PostgreSQL | 2026-12-07 on the redeployed demo: `backup.sh` + `restore-drill.sh` passed on the new image with users 2/2, implants 0/0, tasks 0/0, tenants 1/1, agent_groups 0/0, agent_tags 0/0. CI `PostgreSQL product backup restore drill` green in run 47674512969. The demo is intentionally empty: the three local test agents that shared its PostgreSQL through an SSH tunnel were stopped, their rows truncated, and the tunnel/server left down. |

A round that leaves any of 1–9 red is not done; a round that holds all of
them while shipping a feature or gate is on-goal, regardless of how many
times the goal can be re-chosen. New criteria are added here when a new
class of regression is worth gating.

⑨ has two legs now: `deploy/demo/restore-drill.sh` on the demo host (sudo/postgres, real backup) and
the CI `backup-restore` job running `scripts/ci-pg-restore-drill.sh` against a throwaway
`postgres:16-alpine`. The CI leg compares the same six tables (`users`, `implants`, `tasks`,
`tenants`, `agent_groups`, `agent_tags`) and seeds one row per table so an empty dump cannot pass.

## Project overview
Sovereign is a mature Go (net/http + PostgreSQL) C2 server plus a Vite + React TypeScript frontend.
- Server binary: `sovereign-server.exe` (built with `go build ./cmd/server`).
- Default: port **8000**, config `config.yaml`, PostgreSQL via `database.driver`/`database.dsn` (see `config.example.yaml`); SQLite survives only in in-memory tests.
- Version: 2.7.1 (single source: `VERSION`).

## Frontend build & embedding (IMPORTANT)
The frontend is **Vite** (not Next.js).
- Build: `npm run dev` for dev; production: `npm run build` → outputs to `frontend/out`.
- Frontend is embedded into the Go server via `//go:embed all:dist` in `internal/webdist/webdist.go`, which embeds the directory `internal/webdist/dist`.
- **Canonical sync script**: `scripts/build-embedded.ps1` (uses `Remove-Item` + `Copy-Item -Recurse frontend/out/*` → `internal/webdist/dist`; includes assets; runs `scripts/normalize-webdist.mjs` afterwards). Use this, NOT robocopy directly.
- After syncing, verify with `scripts/check-webdist.mjs` (expects "OK: matches frontend/out").
- **Check out with LF line endings.** CI builds the bundle on Linux and compares it byte for byte, so the committed `internal/webdist/dist` must come from an LF checkout. With `core.autocrlf=true`, `frontend/index.html` is CRLF and vite's static export re-converts the newlines, emitting a doubled CR (`\r\r\n`) that no amount of normalization removes. `check-webdist.mjs` detects exactly that case and prints the fix; the short version is `git config core.autocrlf false` in this clone, then re-checkout and rebuild.
- **The bundle must be byte-identical on every platform.** Two traps, both fixed but easy to re-introduce:
  - The CSS target is pinned to `safari16` (`vite.config.ts`). With an older target, lightningcss downgrades the `oklch()` palette to `lab()` and prints the converted numbers with a platform-dependent precision (36.4219 on Windows, 36.422 on Linux) — one byte changes the CSS hash, then every chunk name and every HTML page name, so the Windows build never matches the CI's Linux build.
  - **No two modules may share a basename.** The bundler disambiguates chunk names from the module path, which Windows and Linux spell differently (`pages/traffic/TrafficPage` vs `pages/beacons/detail/traffic/TrafficPage` produced different chunk names on the two platforms). Keep the page components uniquely named (`BeaconTrafficPage`, `BeaconFilesPage`, …).
  - To refresh the committed bundle from a Linux host: dispatch `.github/workflows/webdist-export.yml` (upload-artifact) and replace `internal/webdist/dist` with the artifact — the same way the Linux visual baselines are refreshed.

A local `npm run build` regenerates `frontend/out` from the **working tree**. If anyone has
uncommitted frontend changes, `out/` stops matching the committed
`internal/webdist/dist` and `check:webdist` fails — that failure means "out is not the
committed bundle", not "dist is stale". Restore it by copying the committed bundle back
(`Remove-Item -Recurse -Force frontend/out`, recreate it, then
`Copy-Item -Recurse -Force internal/webdist/dist/* frontend/out/`), and do **not** commit a
dist built from a tree with someone else's work in it.

## Frontend verification
Node **24.15+** is the floor (CI and release workflows use `24`; Vitest 5 and
jsdom 30 set the minimum). Run from `frontend/`:
- `npm run build` (vite)
- `npm run check` (strict gate running all `check:*` scripts)
- `npm run test` (vitest)
- `npm run lint` (eslint)
- `npx tsc --noEmit` (typecheck)
- `npm run gen:openapi` regenerates `src/lib/api-schema.d.ts`

## Static gates
`npm run check` also runs structural guards over the Go source, and CI runs the
same set through `npm run check:pre`. They were defined as scripts for a while
but never added to either task list (`concurrently -n` still listed the labels),
so they enforced nothing until that wiring was fixed — when you add a gate, add it
to **both** lists. Each one exists because the class of bug it catches was found
by hand at least once; do not weaken one to make a change pass — fix the change.
- `check:route-auth` (`scripts/check-route-auth.mjs`) — every mutating route must
  sit behind `middleware.RequirePermission`/`RequireRole`, or carry a handler-level
  gate. The intentional public routes (login, session extend/logout, the language
  setter, the rate-limited phishing landing) are listed with a reason in the script, as are the
  implant-facing endpoints that authenticate a beacon instead of a session. It scans **every**
  server file, not just `routes*.go`: mutating routes registered in `server.go`, `api.go` or a
  `handler_*.go` `register*` function were invisible, and `POST /api/dns/start` (which starts a
  listener on :53) sat on the global auth group with no permission check because of it. Its
  GATE_MARKERS are **only** authorizers: `currentUserID` (identity resolution) and the scoping
  helpers (`tenantScope`, `findTenantOrFail`, `getAgentOrFail`) were removed after
  `/emergency-stop` turned out to pass on identity alone, and the script now refuses to accept any
  of them as a gate — proven non-load-bearing, since all 402 mutating routes still pass without
  them.
- `check:context-keys` (`scripts/check-context-keys.mjs`) — a gin context key read
  with `c.Get*` must be written by production code; test-only setters do not count, and `const`
  key names are resolved. "`c.Get*`" means **every context accessor**, not just `Get`,
  `GetString` and `MustGet`: `c.GetBool("auth_via_api_key")` decides whether an API key is
  scoped or a legacy full-access key, and the narrow pattern could not see that read at all.
- `check:error-sanitization` (`scripts/check-error-sanitization.mjs`) — a 5xx must
  answer a literal or `sanitizeError(...)`, never a raw `err.Error()`. It reads **both** ways a
  5xx is written — the `respondError(…)` helper **and** a direct `c.JSON`/`c.String`/
  `c.AbortWithStatusJSON` with any 5xx status or a numeric `500` — because knowing only the
  helper (and only `StatusInternalServerError`) left a **503** in the WebRTC path echoing the
  TURN resolver error verbatim.
- `check:tx-queries` (`scripts/check-tx-queries.mjs`) — no query through the pool
  handle inside a transaction block: SQLite is pinned to one connection, so the
  nested query waits forever and the handler hangs instead of erroring. The receiver may be a
  **chain with arguments** (`s.db.WithContext(ctx).Transaction(…)`): the first pattern required
  bare method names, so that whole block — it exists in `audit.go` — was never recognised as a
  transaction, and the pool handle beneath the chain is flagged too.
- `check:command-separators` (`scripts/check-command-separators.mjs`) — a function
  that joins a task command with `"|"` must validate its fields first
  (`validateCommandArg` or `credentialCommandHasSeparator`). The implant splits the
  command on `"|"`, so an unvalidated separator in one field shifts every later
  field and the task silently means something else. That shipped four times:
  password_spray re-targeted the domain, cred_check probed the wrong account **and
  bypassed the lockout fuse**, persistence removed a different entry, uac_bypass
  ran a different payload. In-memory key builders are allowlisted with a reason.
- `check:task-docs` and `check:docs` are **retired** with the generated command
  reference and capability matrix they compared against. The guarantee they carried
  is now structural and lives in Go: `TestEveryConstantHasSpec`
  (`pkg/protocol`) fails when a `TaskType*` constant has no spec, and
  `TestAgentModuleCatalogMatchesRegistry` fails when a module registry file
  registers a task its catalog does not declare. Re-adding a markdown-task-table
  gate means re-adding the table it reads.
- `check:tenant-scope` (`scripts/check-tenant-scope.mjs`) — a query scoped with
  `tenantScope`/`auditTenantScope` must target a model that **has a tenant column**; those
  helpers append `WHERE tenant_id = ?`, so scoping a table without one produced
  `no such column: tenant_id` and answered **500** for every tenant-scoped operator
  (`agent_status_events` did). The model is resolved from the scope line, its statement, the
  query destination variable, or the function's only table; a call it cannot resolve is
  **reported, not guessed**, and a deliberate exception carries `// check:tenant-scope-ok`.
- `check:mitre-coverage` (`scripts/check-mitre-coverage.mjs`) — every task type named in
  the ATT&CK coverage map (`attackTacticMap` in `handlers_mitre.go`) must be a **dispatchable
  spec** in `pkg/protocol`; the map carries its own warning about "fantasy names ... which no
  agent handler implements", and a comment cannot enforce that. It also rejects a malformed
  technique id. Measured when added: 32 techniques, 28 mapped, 4 honestly uncovered, 0 unknown
  types.
- `check:runtime-paths` (`scripts/check-runtime-paths.mjs`) — a file operation in server code
  must not start from a path relative to the **process working directory**. This shape shipped
  five times with five different symptoms: hosted payloads and uploads wrote a relative
  `payloads`/`uploads` directory (files next to wherever the binary started, cleanup scanning
  another tree), the ACME handler put a TLS **private key** there, build output resolved to
  `<cwd>/agents`, `GET /api/docs/openapi.yaml` answered 500 in every release (the archives ship
  no `api/` directory), and plugin **quarantine** moved deleted sources into `<cwd>/data`. The
  implant is exempt: absolute host paths (`/etc/hosts`, `/proc/<pid>`) are the point. A
  deliberate relative path carries a reason in the script's ALLOWLIST.
- `check:docker-context` (`scripts/check-docker-context.mjs`) — the image must build from
  exactly the files the Dockerfile copies. Stage 2 COPYs `cmd/ internal/ pkg/` and (now)
  `api/`, but `internal/server/handlers_api_docs.go` imports `github.com/r0si/sovereign/api`
  (which `//go:embed`s openapi.yaml — the same embed that fixed the runtime-paths 500
  above). The image was missing `api/` and `docker build` failed with "no required module
  provides package …/api", while `go build ./...` stayed green on every checkout because
  there `api/` EXISTS — only the image context lacked it. The gate reads the Dockerfile's
  COPY set, follows in-module imports transitively from the production Go files (test files
  and `//go:build ignore` helpers excluded), and fails if the closure needs a top-level
  directory the Dockerfile never copies or `.dockerignore` excludes wholesale.
- `check:docker-go-version` (`scripts/check-docker-go-version.mjs`) — the builder image's Go
  version must equal go.mod's `toolchain`. The builder's stdlib is **linked into the shipped
  binary**, so it is a security input; the grouped `docker-base` Dependabot PR moved it to
  `golang:1.27.0` and merged green because govulncheck scans the module with the CI toolchain
  and never looks at the base image. `GO-2026-6859` is fixed in 1.26.11 and 1.27.**4**, so the
  1.27.0 bump silently reintroduced it. The gate carries a 4-case self-test (`--self-test`) and
  runs in both task lists; `.github/dependabot.yml` ignores `golang` for the same reason.
- `check:owner-scope` (`scripts/check-owner-scope.mjs`) — a request handler that touches a
  table **without a tenant column** by id must scope through the owning relationship. Fourteen
  rounds of this audit found the same shape by hand (scripts, BOF blobs, phishing templates and
  campaigns, workflows, one-shot schedules, agent status history, agent tags), each time with the
  same fix and each time reachable by any operator who guessed an id. The gate knows the table →
  helper mapping, accepts any approved scope helper (including the `findVisible*` wrappers) and
  documents its known gap: `agent_groups`' tenant column was added (round 200) and its `created_by`
  column added 2026-11-07; the tenant scope is the isolation boundary.
- `check:nav-perms` (`frontend/scripts/check-nav-perms.mjs`) — a sidebar entry must not be gated by a
  permission its page's API does not check. The nav hides entries with `perms` the operator lacks
  ("any-of"); the keys are typed, so a typo is a compile error, but **nothing compared them to the
  backend**, and two entries disagreed: `/dns` had no perms at all while every `/api/dns/*` route
  requires `listeners.read`, and `/ai` required `settings.read` while its page handler and
  `/api/ai/runs` require `ai.use`. The built-in `user` role carries all three, so only **custom-role**
  deployments saw it — a page that answers 403 everywhere, or a page you can use but cannot reach. The
  gate parses route groups (`X.Use(RequirePermission(db.PermFoo))` plus inline overrides) and compares
  the first path segment, bare dual-use GETs at the page's own path (`/loot`, `/tokens`, ...), and a
  hand-verified PAGE_DATA_ROUTES map for pages whose data lives at cross-segment endpoints. Pages
  whose `/api/<segment>` GETs disagree on permission are resolved through that map when every data
  read shares one permission (e.g. `/automation`, whose one write-gated GET is a diagnostic);
  otherwise they are skipped as ambiguous, so all 44 are checked and none are counted, not guessed.
  It resolves `PermFoo`
  to its string through `internal/db/models.go` after a CamelCase guess turned `PermAIUse` into
  `AIUse` and produced a false mismatch.
- `check:discarded-results` (`frontend/scripts/check-discarded-results.mjs`) — a delivery that failed must
  not be discarded. Four rounds found the same shape by hand (automation script result thrown away,
  `create_task`/`set_sleep` skipping silently, webhook response status never inspected, notification
  delivery error ignored with `_ =`), and a discarded error is invisible both at the call site and in
  the UI. It matches `_ = <receiver>.<send|deliver|dispatch|notify|push|post|webhook|execute>…(` and a
  **bare call** to a known error-returning delivery function; close/flush ignores and
  `_ = json.Unmarshal(…)` are not matched. Its allowlist is empty on purpose: the first version
  allowlisted the notification file and let a probe reintroduce the exact defect.
- `check:http-status` (`frontend/scripts/check-http-status.mjs`) — an outbound call must read the status it
  got. The notification webhook had this defect in 227 (a receiver answering 500 looked like a 200) and
  the GeoIP lookup had it one layer down: `ip-api` answers **200** with `{"status":"fail"}` and **429**
  once the free tier is exhausted, and the decoder turned both into empty fields with no explanation.
  The gate requires a `StatusCode` check within 45 lines of any `http.Client.Do` /
  `http.Get/Post/Head/PostForm`; 13 such calls currently comply, and the allowlist is empty.
- `check:guarded-clients` (`frontend/scripts/check-guarded-clients.mjs`) — the outbound-client guard has
  exactly **one** implementation. `ssrfSafeClient` and `aiSSRFClient` were the same construct written
  twice and rounds 232/233 fixed the zero-timeout hole **one copy at a time**; both now call
  `guardedClient(base, fallbackTimeout, validate)`. The gate fails if `Timeout: base.Timeout` or
  `base = http.DefaultClient` appears outside `guarded_client.go`, so a future copy cannot reintroduce
  the half-fixed state.
- `check:goroutine-recovery` (`frontend/scripts/check-goroutine-recovery.mjs`) — a **new** goroutine in a
  request path must not be able to kill the process. Go has no process-wide panic handler; all 11 legacy
  request-path goroutines in `handlers_*.go` have now been guarded with `defer recover()` so the frozen
  list is empty (0 legacy sites) and any new unguarded goroutine fails the gate.
- `check:test-stdio` (`frontend/scripts/check-test-stdio.mjs`) — a **test** must not close a handle it does not own.
  Round 254 found the flake that had been read as a product bug for many rounds: the log-rotation test's
  cleanup closed every `io.Closer` sink of the fanout writer, and **`os.Stdout` implements `io.Closer`**.
  Closing it cost the test binary its final `PASS` line, so `go test` reported `FAIL` **with no failing
  test named** and verbose output that stopped mid-run — and it hid a real regression (a rerun answering
  400 instead of 429) for several rounds. The gate flags a `for … range *.sinks` loop that calls
  `Close()` without skipping `os.Stdout`/`os.Stderr` **inside the loop body** (the first version checked
  the whole file and passed a reintroduced defect). Scope is stated on purpose: it catches the construct
  that shipped, not every way to misuse a handle.
- `check:etag-impl` (`frontend/scripts/check-etag-impl.mjs`) — the **If-None-Match comparison has exactly one
  implementation**. Rounds 3 and 4 added conditional requests to two exports and each grew its own copy
  of the parse-and-compare loop, on top of `etagMatches` in `static_assets.go` which had served the
  static-asset middleware for far longer — **three** copies of one comparison, the same shape that
  produced `check:guarded-clients` after rounds 232/233 fixed one of two HTTP-client wrappers. The gate
  flags the duplicate marker (stripping the `W/` prefix with `strings.TrimPrefix`) outside `etag.go`, so
  a file may still *read* the header and delegate, but it may not re-implement the compare. The
  canonical `etagMatches(header, etag)` now lives in `etag.go` with `ifNoneMatch(c, etag)` as the
  handler-side wrapper, and the restored test (`TestIfNoneMatchUnit`) covers exact, unquoted, wildcard
  and non-matching inputs.
- `check:envelope-reads` (`frontend/scripts/check-envelope-reads.mjs`) — a **raw-body read must go through an
  envelope helper**. Every JSON 200 from this server is `{"success":true,"data":{...}}`, and the api client
  unwraps one level by default, so a caller that opts out with `unwrap:false` gets the *envelope*, not the
  payload. Reading a payload field off that value returns `undefined`, and a list endpoint answers "0 rows"
  while the rows sit right there in the response — **that is how the fleet list shipped empty on every
  deployment**: the API returned the agents, the Beacons page rendered none, and nothing failed loudly. The
  gate requires the value of every `unwrap:false` call to reach `unwrapEnvelope`/`firstArray`/`firstField`/
  `asRecord`/`normalizeListEnvelope`/`unwrapBody` **before** it is used; the first use of the value must be
  that helper call. The allowlist is empty on purpose — a call shape the script cannot recognise is reported,
  not ignored. The detector is exported (`analyzeSource`) and pinned by `frontend/scripts/check-envelope-reads.test.mjs`
  (7 cases: the defect, the helper, a call spread over lines, the `Promise.all` element, a comment that only
  mentions `unwrap:false`, and a value that is never normalised).
- `check:win7shim` (`scripts/sync-win7shim.mjs --check`) — the Win7 compatibility shim keeps
  its own copy of `pkg/protocol` (`tasks.go`, `taskspec_data.go`, `types.go`, …), because a
  Go 1.20 build target cannot import the main module. Adding `watchdog_start`/`watchdog_stop`
  to the spec registry left the mirror stale: the Go spec test passed (it reads the real
  registry), but CI's "Win7 shim mirror freshness" step failed and a local `npm run check`
  stayed green because the step existed **only** in CI. The gate is now wired into both
  `check` and `check:pre`, so the next protocol change fails locally instead of on the runner.
  Fix is mechanical: `node scripts/sync-win7shim.mjs` and commit the mirror.
- `check:persistence-methods` (`scripts/check-persistence-methods.mjs`) — the
  `method` field of `persistence_add`/`persistence_remove` is still a wire string,
  but its value set now lives in `pkg/protocol/persistence_methods.go`. The gate
  compares that set with every `case "..."` in the three agents'
  `applyPersistence`/`removePersistence` functions, in both directions. Without
  it, two real defects shipped: installs using the configurable prefix were
  invisible to `listPersistence`, and Windows-only methods fell through to a
  default install on Linux/macOS. Wired into both `check` and `check:pre`.
- `check:audit-writes` (`scripts/check-audit-writes.mjs`) — every audit row must
  go through `persistAuditBatch`, the single place that assigns PrevHash/EntryHash,
  signs rows and appends the external anchor. A direct `Create`/`Save` of an
  `AuditLog` elsewhere produces an unsigned, unanchored row that looks like part
  of the chain. The gate also checks the canonical writer still calls `SignRow`,
  `VerifyRow` and `appendAuditAnchor`; it is wired into both `check` and
  `check:pre`. Its pattern is deliberately narrow (the model name on the write
  line): archive helpers also call `Create("audit.ndjson")`.
- `check:config-drivers` (`scripts/check-config-drivers.mjs`) — every tracked config
  template/generator (`config.example.yaml`, `scripts/setup-dev.sh`, `deploy/demo/deploy.sh`)
  must declare a driver the server ships (`postgres`). v2.8 removed SQLite, but
  `setup-dev.sh` kept emitting `driver: sqlite` from its heredoc: the documented
  dev entry point produced a config the server rejected at boot. The exported
  `analyzeSource` detector is pinned by `scripts/check-config-drivers.test.mjs`
  (6 cases: unquoted/quoted sqlite, postgres, a commented legacy example, a missing
  declaration, and all tracked sources). Wired into both `check` and `check:pre`.
- `TestDocumentedAPIRoutesAreInTheSpec` (Go) — the other direction from `TestFrontendAPIPathsExist`: every
  route the **router actually registers** under `/api` must appear in `api/openapi.yaml`, with a
  shrink-only allowlist for the beacon-facing endpoints, the WebSocket upgrades and the public landing
  pages. It exists because three endpoints added in this batch were code-only and `check:openapi-types`
  could not see them — that gate compares the generated types to the spec, so a route the spec never
  mentions is invisible. **The first version of this check reported 25+ missing paths that were all its
  own normalisation:** the spec is inconsistent about the `/api` prefix and writes parameters as `{id}`
  where gin reports `:id`, so both spellings are now accepted. Measured after the fix: **226 distinct
  /api paths, 0 undocumented**.
- `TestSuccessEnvelope` / `TestErrorEnvelope` (Go) — ratchets over raw (non-envelope)
  JSON success and error responses, per file, failing in both directions: a new raw
  response, or a file that improved without lowering its number. Update the matching
  `internal/server/envelope*_baseline.txt` in the same commit.

## Tables without a tenant column

`tenantScope` appends `WHERE tenant_id = ?`, so it can only be used on a model that HAS the
column. Several tables deliberately (or historically) do not, and scoping them has to run
through a relationship instead:

| table | scope through |
|---|---|
| `agent_status_events`, `one_shot_tasks` | the **agent** (`agent_id IN (SELECT id FROM implants …)`) |
| `agent_tags`, `agent_groups`, `auto_tag_rules` | their own **`tenant_id`** column (added in round 200; tag names are unique per tenant) |
| `scripts`, `bof_files`, `phishing_templates`, `phishing_campaigns`, `workflows` | the **uploader/creator** via `creatorScope` (`created_by IN (SELECT username FROM users WHERE tenant_id = ?)`) |
| `ai_attachments`, `ai_chat_sessions` | the **owner column** plus the tenant on the row |
| `custom_roles` | **not scoped** — global RBAC config, and create/update/delete are admin-only |

`findOrFail(c, &row, id, name)` takes the context and **ignores it** for scoping — it is a plain
`First` by id. It now flags nothing, which is why every caller must think about the table. The
`check:tenant-scope` gate covers the models that DO have the column; the remainder are tracked
here so the next change does not assume they are isolated.

## In-memory registries and eviction
The server keeps several per-agent registries in memory. The recurring bug in this
area is a registry that has a **writer but no reachable eviction** — the entry is
only removed on a clean stop, so a crash, a panicking handler or a closed console
leaves it behind. The visible damage is rarely memory: a stale entry keeps
answering "still active" to code that gates real behaviour.

Rules that came out of those defects:
- **Evict on the read path**, not only in a sweep. `IsScreenMonitoring` expires a
  stale entry when asked; do not assume the periodic cleanup will cover you.
- `cleanupStaleMapEntries` is only reached from `runPeriodicCleanup`, whose ticker
  is `PeriodicCleanupInterval` = **24h**. Anything that must be reclaimed sooner
  needs its own timeout or a lazy check.
- A single-flight reservation (a map entry that blocks a second operation) must
  **expire**: the handler's cleanup is skipped when the handler panics.
- A long-lived map entry that holds payload bytes (a cached frame, a queued tunnel
  frame) must be dropped with the session that owns it.

Current timeouts, and where they live:

| registry | reclaim | value |
|---|---|---|
| `screenMonitorImplants` | lazy in `IsScreenMonitoring` + start-handler sweep | 2 min |
| `screenFrames` | dropped with the expired monitor entry | — |
| `screenMonitorOps` | expired by `reserveScreenMonitorOp` | 2 min |
| `ntlmRelayStore` | sweep in `handleNTLMRelayStatus`, and `add` replaces per agent | 12 h |
| backup snapshots / `.fbk.tmp` | `removeStaleTempFiles` in `cleanupOldBackups` | 1 h |
| `socksRelayEngine` connections | `cleanupStaleSocks` ticker | 5 min |
| `socksRelayEngine` control/rportfwd queues | cleared by `stopSession` | — |
| `login_geos` (table, not a map) | `cleanupOldData` → `cleanupExpiredLoginGeo` at startup and every 24h | 7 d TTL |

## Audit chain
The audit log is a hash chain (`auditEntryHash`, `PrevHash` -> `EntryHash`).
Three things are easy to get wrong here:

- **Do not call the whole chain authenticated.** The legacy hash is unkeyed,
  public and does not include PrevHash, so rows without a signature detect only
  **partial** edits. With `crypto.audit_signing_key` (or
  `FORGEC2_AUDIT_SIGNING_KEY`) new rows and the external anchor head carry
  Ed25519 signatures (`<pubhex>.<sighex>`), which do resist a full rewrite that
  recomputes every hash. The seed is a secret: keep it out of DB backups, and
  archive the `/audit/chain/anchor` response (it carries the signatures) out of
  band as the trust root.
- **Anything that deletes rows must leave a marker.** handlePurgeAuditLogs
  writes an `audit_purge` record before deleting, and `verifyAuditChain` accepts a
  discontinuity only at the window start when the id sequence has a gap - a
  legitimate purge must not make /ready cry tampering, and an interior deletion
  must still fail.
- **Keep an out-of-band copy.** GET /audit/export streams NDJSON with every
  hashed field plus both hashes, so a third party can verify offline; a later
  rewrite of the whole table cannot match their copy.

/ready reports checks.audit_chain and a warnings entry when verification
fails, but deliberately stays **ready**: a tampered log is an alarm about the past.

## Recurring defect shapes, and where the guard lives

Nine audited rounds found the same few shapes over and over. Each now has a test or a
gate, so the point of this section is: **when you touch one of these areas, the guard
tells you if you break it — do not delete the guard to make a change pass.**

| shape | what it looked like | guard |
|---|---|---|
| "reports success, nothing happened" | `Load` applied 21 `FORGEC2_*` vars, the reload path applied none; `CopyFrom` skipped four sections; reload reported a token it had no handler for | `TestReloadKeepsEnvironmentOverrides`, `TestCopyFromCoversEverySection`, `TestReloadTokensMatchBetweenDiffAndTable`, `TestDiffConfigHasNoDuplicates` |
| config silently dropped or deleted | a misspelled key was ignored; a console save rewrote the file and deleted keys the build did not know | `TestUnknownConfigKeysFindsTypos`, `TestSavePreservesUnknownKeys`, `TestShippedExampleConfigHasNoUnknownKeys` |
| a filter plus a sort the index cannot serve | `WHERE tenant_id = ? ORDER BY created_at DESC LIMIT 50` read every row of the tenant and sorted in a TEMP B-TREE | `TestHotQueriesHaveNoUnindexedSortOrScan`, `TestListPageIndexesExist` |
| a comment that describes the opposite of the code | "walks the newest rows" while querying `ORDER BY id ASC LIMIT n` — the verifier re-checked ancient history forever | `TestAuditVerifyChecksTheNewestWindow`, `TestAuditVerifySeesDeletionNearTheHead` |
| a guarantee that lived only in a comment | "each chunk is HMAC-chained", but the push chain was keyed per chunk so every chunk restarted from the zero seed | `TestPushChainCarriesAcrossChunks`, `TestPushChainCatchesReordering` |
| a failure path that un-did its own protection | a rejected chunk reset the chain, so the same chunk matched again (4 of 8 concurrent duplicates accepted) | `TestFileChainRejectsReplay`, `TestFileChainConcurrentDuplicateOnlyOneWins` |
| a local failure treated as tampering | a disk error advanced the chain, poisoning the transfer permanently | `TestChainRollbackAfterLocalFailure`, `TestRollbackClearsPoison` |
| a lookup by id with no tenant or visibility check | bulk history, build jobs, approval prompts | the tenant tests in `bulk_history_tenant_test.go`, `build_job_tenant_test.go`, `approval_expiry_test.go` |
| a hot path re-doing work per request | profile JSON re-read and re-parsed per beacon; the transform chain re-parsed per decode | `BenchmarkActivePlacements`, `BenchmarkParseWireCached`, `TestActivePlacementsCacheIsUsed` |
| "the stream is complete" while events vanish | a full client queue dropped `task_update … completed` at debug level, so a spinner never ended; `broadcastToTenant` promised both operator endpoints and wired only `/ws` | `TestReliableFanoutClosesSlowClientInsteadOfDropping`, `TestDroppableFanoutKeepsSlowClientConnected`, `TestTenantFanoutReachesOperatorSessions`, `TestScreenshotFanoutRespectsScreenGateOnOperatorSessions` |
| an API call whose "failure" check can never pass | `mouse_event`/`keybd_event` are Win32 `VOID`, but the dispatcher treated their always-zero return as a `BOOL`, so every remote click and keystroke reported failure *after* injecting; the WebRTC path swallowed the error and looked "connected" while ignoring input. Linux/macOS had the mirror-image bug: they typed the JSON contract into the target | `TestRemoteInputVoidCallsAreNotChecked` (reads the source), `TestRemoteInputKeyToVK`, `TestRemoteInputBudgetsAreSplit`, `TestMapWebRTCInputKeepsExtendedFields` |
| a feature whose only writer lives in its test | the remote-desktop frame endpoint (removed) read a package map that production never wrote, so every call answered 404 - and the tests "passed" by filling that map by hand. The route, buffer and dead broadcast are gone | `TestDocumentedAPIRoutesAreInTheSpec` (a re-added route must appear in the spec), plus the control-lease tests for the paths that replaced it |

Two habits produced all of these, and both are cheap:

- **Measure before claiming.** The clean example is the task-list index: the
  whole-handler benchmark was noisy and showed nothing, while the isolated query went
  983µs → 555µs. Reporting the handler number would have been a story.
- **When a guard fails on your change, first ask whether the guard is wrong.** Three times
  the answer was "the code is right, my expectation was not" (the placements staleness
  bound, the manager quota default when the config says 0, and a test that demanded
  instant profile refresh); once it was "the guard is right, the code is wrong" (the
  concurrent-duplicate test that exposed the poisoned-transfer bug). Read the real values
  before editing either side.

## Coverage floors are ratchets

Both sides carry a coverage floor, and **a floor that is never raised stops guarding anything**:

| side | floor | measured | where |
|---|---|---|---|
| Go | **58%** | 59.1% (2026-11-07; was 51.5 at a 52.8 measurement — a 7-point regression would have passed) | `.github/workflows/ci.yml` "Coverage floor" |
| frontend | **44.5%** | 45.74% statements / 28 054 (2026-12-01) | `frontend/scripts/check-coverage.mjs` (override with `COVERAGE_FLOOR`) |
| first-paint bundle | **675 kB public / 720 kB authenticated** | 658 kB public, 708 kB authenticated (4.80 MB total under a 5.0 MB cap; 2026-12-01) | `frontend/scripts/check-bundle.mjs` |
| server binary | **70 MiB** | 59.5 MiB (linux/amd64, stripped with `-s -w`; 80.7 MiB unstripped) | `release.yml` size budget; profile with `node scripts/binary-size.mjs --build` |

Raise a floor in the same change that adds tests; lower it only as part of that change, never to make
a regression pass. ~1 point of headroom is deliberate: it absorbs ordinary page work while a large
new component shipping without tests still trips the check. The frontend floor had drifted 18 points
below the measured figure, which meant roughly half the suite could be deleted unnoticed.

The **bundle budget is the same kind of ratchet**: it sat at 1090 kB while the critical path fell to
798 kB, so the "~122 kB of headroom" its comment promised had quietly become 292 kB — enough for a
few-hundred-kB route chunk to re-leak and still pass. It went to 900 kB then, to **800 kB** on
2026-11-09 when the icon and web-vitals split took the measured path to 744 kB, and to **740 kB** when
the deferred toaster took it to 713 kB (27 kB headroom — less than the 33 kB sonner chunk it removed,
so putting it back trips the gate). The single-page dictionary batch then added 1 kB of entry import
map (714 kB); making the on-demand shell UI lazy (command palette, shortcuts help, update
banner/dialog, agent status banner) took it to **694 kB**, and the budget went to 720 kB. The
report/auto/workflows/users/tasks/dashboard/listeners batch then added 1 kB of entry import map
(**695 kB**), and the zh fragment loader/gate added another 1 kB (**696 kB**), then the
generate/ai/cred zh fragments another (**697 kB**), then the remaining page-owned zh fragments
(**700 kB**), then the demo-mode /health preflight (**701 kB**). Splitting the shell chrome into
lazy Sidebar/TopBar chunks then took the **public** path to **660 kB** while the **authenticated**
path (public + the chrome closure) is **708 kB**; the two budgets are 675 and 720 kB. **When a
budget's comment states a headroom, check that arithmetic against the current measurement.**

## Testing

### Local Windows: no backend test executables

Follow the stricter **Local backend test execution** rule above: the user reported
that `server.test.exe` itself requires security confirmation. The old exception for
targeted `go test -run ...` commands is withdrawn; those commands still launch a
backend test executable. Generated implant tests and full backend suites also stay
in CI or an isolated environment, not on this Windows workstation.

Local frontend tests, `npm run check`, TypeScript, ESLint, `gofmt`, `go vet` and
build-only validation remain available. Do not bypass system protection to run a
backend test; record its execution as pending until the CI result is available.

### A targeted `-run` is not a suite

`go test -run 'TestTheThingIChanged'` answers one question: *"did I break what I was thinking about"*. It does **not** answer
*"is the suite green"*, and the difference is not academic — in one session two red lights sat unread for **dozens of rounds**
because every check was a targeted pattern:

- `TestSuccessEnvelope` had been failing since a feature added `c.JSON` document exports without a baseline entry. The JSON
  exports were correct; the ratchet needed the entry. Nobody saw it, because the only tests run were the ones named after the
  change.
- `TestHandleExportAuditChainStreamsVerifiableRows` asserted a filename **without** the timestamp that had been added on
  purpose (two exports in a day must not collide). Again correct code, stale expectation, invisible to `-run`.

Before saying a change is verified, require the **package** (`go test ./internal/server/`) and, at the end of a batch,
the **suite** (`go test ./internal/... ./pkg/... ./cmd/...`) in CI or an isolated environment, not this workstation.
When a guard fails, first decide which side is wrong — all four
of the cases above were stale expectations, not code.

### Do not author Go source through the shell

PowerShell here parses single quotes, backticks and `/` in ways that silently change what lands in the file. Two real defects
came from it:

- **Regex character classes.** Patterns written through a heredoc reached the source with `\s` spelled `\\s`, so the class
  meant *"not a backslash and not the letter s"*. The end-to-end test still passed (its fixture used forward slashes); only a
  **unit test on the normaliser** exposed it. Use `write`/`edit`, and keep regexes in a small file with a table test.
- **CRLF.** `[IO.File]::WriteAllLines` emits CRLF, so one `AGENTS.md` edit produced a 478-line whitespace diff. Markdown and
  Go are LF here; use `edit`, or normalise with `.Replace("`r`n", "`n")` before writing.

The reliable pattern is: read the file, `edit` a literal (never a whole-file rewrite), then run `gofmt -l` and the package
tests.

Backend test suite via CI (`.github/workflows/ci.yml`):
```
go test ./internal/config/... ./internal/crypto/... ./internal/db/... ./internal/malleable/... ./internal/obfuscation/... ./internal/payload/... ./internal/plugin/... ./internal/scripting/... ./internal/server/... ./pkg/... ./cmd/... -count=1 -timeout 8m -coverprofile=coverage.out
```
- The race job runs in two parallel legs: `./internal/server/...` and
  `./internal/db/... ./internal/plugin/... ./internal/scripting/... ./internal/payload/agent/...`
  (`-race -timeout 20m` each). Locally the server leg alone takes 11–14 m, which is why it is not
  bundled with the rest.
- **Windows caveat:** `go test -race ./internal/payload/agent/...` aborts on Windows with
  `fatal error: checkptr: pointer arithmetic result points to invalid allocation`. The agent's
  Windows-only shellcode/PE/EDR code walks raw pointers on purpose, and checkptr (implied by `-race`)
  rejects that arithmetic. CI never sees it because the leg runs on Linux, where those files do not
  compile. Keep execution on the appropriate CI runners; do not run the package locally or disable
  pointer checking to bypass this failure. Making the package fully checkptr-clean would mean
  rewriting ~40 `unsafe.Pointer(base + offset)` sites to `unsafe.Add` — a separate, risky batch in
  security-sensitive code.
- `go vet ./internal/... ./pkg/... ./cmd/...` — but **ignore `internal/payload/agent`** (known unsafe.Pointer warnings; also filtered in CI).
- CI requires **gofmt** on all changed Go files.

## Build caveats
- `go build ./...` passes (the `data/e2e/` helpers have `//go:build ignore` tags).
- Go version: **1.26.0** (go.mod) with `toolchain go1.26.12` pinned for the standard-library security patches (net/http, crypto/tls, html/template, net/textproto, mime/multipart). The Dockerfile's `golang:1.26.12-alpine` builder must equal that toolchain — the builder's stdlib is **linked into the shipped binary**, so the image base is a security decision, not a build detail. `scripts/check-docker-go-version.mjs` enforces the equality (in `check` and `check:pre`) because Dependabot's grouped `docker-base` bump moved it to `golang:1.27.0` and **every job stayed green**: govulncheck scans the module with the CI toolchain, never the base image. `GO-2026-6859` (net/http) is fixed in **go1.26.11 and go1.27.4**; the 1.26.12 backport then closed `GO-2026-7052` (httputil trailer CPU), `GO-2026-7051` (IDNA CPU), `GO-2026-7049` (HTTP/2 proxy connection pooling), `GO-2026-7039` (multipart field-name pinning) and `GO-2026-7037` (media-type allocation). Both are fixed in 1.26.12 and 1.27.5, so a 1.27 move needs 1.27.5+ and a matching `toolchain` line. The CI `setup-go` pins name 1.26.12 as well, so govulncheck scans with the patched standard library (`go install golang.org/x/vuln/cmd/govulncheck@v1.1.4` is compiled by the installed toolchain, and `toolchain go1.26.12` carries the same version into the module); the `ci-go-1.26.11.patch` delivery file is retired and `.github/dependabot.yml` ignores `golang` so the base-image group cannot undo this.
- Production DB is PostgreSQL (`gorm.io/driver/postgres`); SQLite is **test-only**:
  in-memory unit tests use **`github.com/glebarez/sqlite`** (pure Go, no cgo). Any
  DB-verification temp program that needs the test path MUST use that driver, NOT
  `gorm.io/driver/sqlite` (which needs cgo). Config-template driver drift is caught
  by `check:config-drivers`.
- **The PostgreSQL pool is a pool, not one connection.** It was clamped to 1/1
  ("single writer") for years, which serialised the whole process: a beacon check-in
  held the only connection while console reads, `/ready` and the audit writer queued
  behind it. Ordering does not depend on the pool — the audit chain runs through one
  async worker (with `auditChainMu` as the synchronous fallback) and beacon/task
  claims take `FOR UPDATE` row locks — so the default is now 10/5
  (`server.db_max_open_conns` / `db_max_idle_conns`, ceiling
  `config.DBMaxOpenConnsCeiling`). `syncDBPool` still forces 1 for SQLite, whose
  in-memory databases are per-connection. `TestPoolLetsWorkProceedWhileAConnectionIsBusy`
  measures both directions, and `TestSyncDBPoolAppliesTheConfiguredSize` pins that the
  configured value reaches the live handle.

## CSRF Protection (IMPORTANT)
- Login (`POST /api/login`) now sets `sovereign_csrf` cookie to the session-derived token (`DeriveCSRFToken(session, csrf_key)`), not a random value.
- `CSRFProtect` middleware validates **both** `X-CSRF-Token` header **and** `sovereign_csrf` cookie against the derived token (true double-submit).
- On GET/HEAD, the middleware rotates the cookie to the derived token.
- Frontend `src/lib/api.ts` reads the cookie via `readCsrfCookie()` and echoes it as `X-CSRF-Token` on mutations.
- E2E automation must: login → GET `/api/v1/tasks` (or any authenticated GET) → POST with `X-CSRF-Token` = cookie value.

## C-Implant E2E
- One-click script: `scripts/e2e-c-implant.bat <HOST> <PORT> <USER> <PASS> <AGENT_ID> [TASK_TYPE] [COMMAND]`
- Supported task types: `shell` (default), `wechat_history`
- Release build: `proto/c-implant/build-release.bat` (uses `-Os -s -Wl,--strip-all -ffunction-sections -fdata-sections -Wl,--gc-sections`)
- Local E2E build: `proto/c-implant/build-e2e-local.bat` (gitignored; takes `SECRET_ID`/`SECRET_B64` from env vars or args — no secret is stored in the file)
- Tracked template `build-e2e.bat` contains placeholders only (`YOUR_SECRET_ID`, `YOUR_SECRET_B64`, port 8001).

## Plugin authoring (IMPORTANT)
Plugins (command/hook/report; interpreters python, python3, powershell, pwsh, bash, sh, go, wasm) are packages: a directory with `manifest.yaml` + an entry file.
- Scaffold a package that is valid by construction: `go run ./cmd/plugin-init -name <name> -type <command|hook|report> -interpreter <interpreter> -dir <dir>` (omit `-interpreter` to auto-detect the first one that runs here).
- Validate like the server does, then execute once: `go run ./cmd/plugin-check <dir> -run` (add `-json` for the machine-readable report, `-key <hex>`/`-require-signed` to exercise the trust policy).
- Every finding has a stable code (`manifest.invalid`, `wasm.bad_abi`, `result.bad_json`, …); fix error-level findings only — warnings do not fail. Exit code 1 means errors.
- Contract reference for humans and agents: `docs/schemas/plugin-manifest.schema.json` (the generated manifest and entry carry the runtime contract inline); tier guarantees/quotas: `docs/PLUGIN_TIERS.md`; WASM ABI v1 sample: `examples/wasm/hello-report`.
- Never hand-edit `digest`/`signature`: stamp with `PLUGIN_SIGNING_KEY=<seed> go run ./cmd/sign-plugin <dir>` (`-gen` to create a key). Native tiers run as real child processes; only `wasm` is sandboxed.

## Engagement handover bundles

`GET /api/engagements/{id}/bundle` assembles one zip for delivery: `summary.md`, `timeline.md`, `tasks.csv`,
`audit.ndjson`, `agents.json`, `credentials.json`, `iocs.json`, `plugins.json` and `MANIFEST.json`.

- **`?include=`** selects members. `MANIFEST.json` is not selectable: it is generated from whatever was written, so
  "everything except the manifest" would produce a package nobody can check.
- **`credentials.json` is metadata only** - a bundle leaves the console, so passwords and hashes stay behind, in the
  system that audits their use.
- **`MANIFEST.json` publishes a SHA-256 per member**, captured by the hashing writer as the bytes enter the archive, so
  a receiver can prove the files survived transit. It is generated from the members actually written, and it lists itself.
- **Signing is opt-in:** `FORGEC2_BUNDLE_SIGNING_KEY` (hex 32-byte Ed25519 seed) signs a NUL-joined canonical payload.
  Without it bundles are unsigned, the startup log says so, and `/api/exports/capabilities` reports it.
- **`signature.valid` is not `trusted`.** A public key carried inside the archive proves nothing about origin: swap
  the manifest and the key together and every digest still matches. `POST /api/engagements/{id}/bundle/verify` takes
  `?public_key=` and only then reports `trusted`. Do not collapse the two - that would be a false comfort.
- An empty member publishes the digest of the **empty file**, so "empty" and "unverifiable" stay distinguishable.

## AI plugin authoring

The assistant can own a plugin end to end, and the four tools are the whole surface:

| tool | permission | risk | what it does |
|---|---|---|---|
| `create_plugin` | `plugins.write` | write (approval) | writes `manifest.yaml` + entry, validates, registers; **never runs** it |
| `run_plugin` | `plugins.execute` | write (approval) | runs a **command** plugin through `Manager.ExecuteCommand` |
| `update_plugin` | `plugins.write` | write (approval) | rewrites the entry of an **assistant-authored** package, patch-bumps the version, re-registers |
| `delete_plugin` | `plugins.delete` | destructive (approval) | unregisters: unload + record + package directory |

Rules that make this safe, and the reasons they exist:

- **The ABI is one JSON object on stdout** — read the input JSON from stdin, then print
  `{"success":true,"output":"..."}` or `{"success":false,"error":"..."}`. Plain text is a **parse
  error, not a result**, which is why both tool descriptions and the default system prompt state it;
  the first version of the prompt only said "write your result to stdout" and every generated plugin
  failed with `failed to parse plugin result`.
- **Writing is not running.** `create_plugin` and `update_plugin` never execute the package; running
  needs `plugins.execute` and (in the console) a human clicking Run. Generated code is code, and code
  is reviewed before it runs.
- **A model may only modify or delete its own output** (`author == "sovereign-ai"`). The installed set is
  the operator's inventory and a model cannot see what depends on an entry it did not write.
- **`Manager.Unregister` deletes the package directory and the DB record**, so an in-place update reads
  the old files into memory first, then unregisters, recreates, registers, and recreates the record
  (`FirstOrCreate`, not `Update`). Writing new files first and unregistering second leaves `Register`
  loading a manifest whose files were just removed — that shipped once and showed up as `plugin failed`
  only when the updated plugin was run.
- **A failed call removes only what it created.** A duplicate name is refused *before* the directory is
  created; otherwise the cleanup path deletes the plugin that already exists (this also shipped once).

`TestAICreatePluginTool`, `TestAIRunPluginTool`, `TestAIUpdatePluginTool`, `TestAIDeletePluginTool` and
`TestDefaultPromptTeachesPluginAuthoring` pin these; the last one exists because the prompt is part of
the feature — tools the model does not know about are tools it will not use.

## Reset Password
CLI tool: `go run ./cmd/reset-password -db data/db/sovereign.db -user <user> -pass <newpass>`
Or build: `go build -o reset-password.exe ./cmd/reset-password`

## Mint a Registration Secret (no UI)
CLI tool: `go run ./cmd/mint-reg-secret -config config.yaml` (or `-db <path> -beacon-key <hex>`)
Prints the `set SECRET_ID=` / `set SECRET_B64=` pair for a build. It writes the sealed row straight into `reg_secrets` (no UI, no audit entry) and binds to the first agent id that registers with it. Optional `-tenant <n>` stamps the row with a tenant id so the first agent that registers with it lands in that tenant (0 = legacy/unscoped: the agent goes to the default tenant, the pre-batch-N behavior). Used by `scripts/e2e-c-implant-local.ps1`.

## Deploying the server
One command (build + webdist sync + gates + restart + health + rollback):
- Windows: `powershell -ExecutionPolicy Bypass -File scripts/deploy.ps1`
- Linux/macOS: `bash scripts/deploy.sh`

It preflights the toolchain and the config, builds through `scripts/build-embedded.ps1` (the canonical
frontend → `internal/webdist/dist` sync), keeps the previous binary as `sovereign-server.exe.prev`
(`sovereign-server.prev` on Linux), stops the old instance and waits for the port, starts the new one
detached with `logs/stdout.log` + `logs/stderr.log`, probes `/health` (HTTP and the self-signed HTTPS
profile), `/ready` and `/login`, and rolls back to `.prev` — then starts it — when the new build does
not come up healthy. The log tail is printed on failure. Flags: `-SkipChecks`, `-SkipFrontend`
(backend-only change), `-NoStart` (build only), `-NoRollback`, `-Port`, `-HealthTimeoutSeconds`.

Manual equivalent when a step has to be isolated:
1. `npm run build` (from `frontend/`)
2. Sync dist via `scripts/build-embedded.ps1` (add `-NoRestart` to build without touching a running server)
3. `go build -o sovereign-server.exe ./cmd/server`
4. Kill running instance: `taskkill /f /im sovereign-server.exe`
5. Start detached and redirect the child's stdout/stderr: without the redirect the server inherits the
   caller's console handles and a script that started it blocks until the server exits.
   `Start-Process -WindowStyle Hidden -FilePath ".\sovereign-server.exe" -ArgumentList "-config config.yaml" -PassThru -RedirectStandardOutput logs\stdout.log -RedirectStandardError logs\stderr.log`
6. Logs go to `logs/sovereign.log`. Verify with `GET /health` (expects `ok`).
7. The server binds `0.0.0.0` by default (reachable from other hosts). A browser opening this server's
   own address works without configuration — the origin policy allows strict same-origin requests (CORS
   and the WebSocket share `middleware.OriginAllowed`). `server.allowed_origins` is only for a console
   hosted on a DIFFERENT origin; with an empty list, loopback↔loopback cross-port passes for Vite dev,
   and a loopback page may never reach a public Host.
8. **Plane separation is a switch, not a second binary.** `server.console_enabled: false` makes an
   instance serve the beacon plane only — beacon ingest, `/health`, `/ready`, `/payloads`, `/stage`,
   phishing, external C2 and the implant WebSockets — while `/login`, the SPA, `/lang/set`, `/ws`,
   `/ws/operator` and the whole operator API are never registered (they answer 404). That is what a
   front-facing box behind a redirector should run: the port the target talks to has no login page.
   The operator console then runs on a second instance against the same database (`cluster.enabled`),
   which is also how the demo separates the two planes. `TestConsolePlaneIsAbsentWhenDisabled` and
   `TestConsolePlaneIsPresentWhenEnabled` pin both directions.
9. **Or keep one process and two ports: `server.console_listen`.** With an address
   (`127.0.0.1:8001`, `:8443`) the operator plane is registered on a second gin engine served by its
   own listener; the beacon engine keeps the main port and has no `/login`, `/api/login` or operator
   API route at all — not a filtered one. The second engine is built by `newPlaneEngine` with the
   same global middleware chain as the main router, and a bind failure is fatal on purpose: a split
   deployment that silently lost its console would send the operator looking on the port they closed.
   `TestConsoleListenerSplitsTheEngines` asserts both engines' handler tables and the shared security
   headers; `TestValidateConsoleListen` pins the address validation (host:port, no collision with
   `server.port`, and `console_enabled` must be true to have a plane to move).

## Releasing
GitHub Release publication is retired. There is no release workflow and pushing a
`v*` tag must not publish binaries, archives or container images. Historical
releases and their verification tools remain available. The independent container
workflow is unchanged; do not dispatch it implicitly as part of maintenance.

## Misc
- `scripts/setup-dev.sh` generates `config.yaml` (port 8000).
- `scripts/gitleaks-pre-commit.sh` runs a gitleaks scan pre-commit.
- Frontend source lives under `frontend/src/pages/` and `frontend/src/lib/`; i18n strings in `frontend/src/lib/i18n/en.ts` and `zh.ts`.
