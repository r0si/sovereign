# Sovereign Deploy (simplest path)

GitHub Release publication is retired; version tags no longer trigger binary,
archive or container publication. Existing historical releases are retained.
The release-download examples below apply only to those historical assets.

## Option 0 — from a source checkout: one command

The deploy script takes the working tree to a running, verified server:

```
preflight -> build (frontend bundle + Go binary) -> stop the old instance
-> start the new one -> health/ready/login smoke -> rollback
```

```bash
bash scripts/deploy.sh                 # Linux / macOS
powershell -File scripts/deploy.ps1    # Windows
```

What it adds over "build and restart by hand":

- **Preflight** — the toolchain and the config must exist; the probe port is
  read from `server.port`; a wildcard bind is called out so the operator
  knows the console is reachable from other hosts (same-origin access needs
  no configuration; `server.allowed_origins` is only for separately hosted
  consoles).
- **One build path** — `scripts/build-embedded.ps1` owns the
  frontend → `internal/webdist/dist` sync (staged copy, LF-normalized, so the
  committed bundle stays byte-identical on every platform). The deploy script
  never copies the bundle itself.
- **A clean handover** — the old instance is stopped and the port is waited
  out, so the new one never fights for the bind.
- **Verification** — `/health`, `/ready` and `/login` are probed; a failed
  `/health` is not silently ignored.
- **Rollback** — the previous binary is kept as `sovereign-server.prev` (or
  `sovereign-server.exe.prev`). A new instance that does not come up healthy
  is rolled back to it and started again: a bad build never leaves the box
  down.

Useful flags: `--skip-checks` (skip the frontend gates), `--skip-frontend`
(backend-only change), `--no-start` (build only), `--no-rollback`,
`--port`, `--timeout`.

## Prebuilt downloads — one-click start

Every `v*` tag publishes two kinds of asset:

| Asset | Use |
| --- | --- |
| `sovereign-v<version>-windows-<arch>.zip` | unzip, double-click `start.cmd` |
| `sovereign-v<version>-linux-<arch>.tar.gz` | `tar xzf … && cd … && ./start.sh` |
| `sovereign-server-<os>-<arch>[.exe]` | the raw binary, for Docker images and your own packaging |

The archives carry the embedded-console binary (renamed to `sovereign-server` /
`sovereign-server.exe`), `config.example.yaml`, `LICENSE`, `QUICKSTART.txt` and
the launcher. The launcher creates `config.yaml` on first run, prints the
console URL, and the server prints the generated `admin` password in the same
window. No Node.js or Go toolchain is needed; PostgreSQL 18 must already be
reachable through `database.dsn` or `FORGEC2_DB_DSN`.

Both the raw binaries and the archives ship a `.sha256` plus a detached
Ed25519 `.sig` over that checksum:

```bash
sha256sum -c sovereign-v2.7.0-linux-amd64.tar.gz.sha256
# Detached Ed25519 signature over that checksum file (no secret needed):
go run ./cmd/sign-release -verify \
  -key 2583e905edf1b67be9caaf0f7fe4efc402b8456c68fd458a4fb21a9083318d52 \
  sovereign-v2.7.0-linux-amd64.tar.gz.sha256
```

Release signing public key (set it as `crypto.update_signing_key` to require
signatures on hot updates; `crypto.require_release_signature: true` makes an
unverifiable update fail closed):

```
2583e905edf1b67be9caaf0f7fe4efc402b8456c68fd458a4fb21a9083318d52
```

## Option A — Linux, Docker (recommended, PostgreSQL included)

The published image is a **multi-arch manifest** for `linux/amd64` and `linux/arm64`,
so the same `docker pull` works on an Intel/AMD host and on Graviton, Ampere or a
Raspberry Pi. A release publishes it as `vX.Y.Z`, `X.Y.Z` and `:latest`; `edge` is
the rolling development build.

```bash
# a release (recommended)
docker pull ghcr.io/r0si/sovereign:2.7.2

# what does the tag actually contain?
docker buildx imagetools inspect ghcr.io/r0si/sovereign:2.7.2

# pin for a reproducible deployment
docker pull ghcr.io/r0si/sovereign@sha256:<digest>
```

```bash
cp .env.example .env
# Edit .env and set DB_PASSWORD (openssl rand -hex 32).
docker compose up -d --build
curl -k https://127.0.0.1:8000/health   # {"status":"ok",...}
```

PostgreSQL 18 is part of the default Compose stack; no profile is required. The
application waits for `service_healthy`. To use an external database, set
`FORGEC2_DB_DSN` and remove/override the bundled `postgres` service as appropriate.

The image seeds `/data/config.yaml` into the persistent `sovereign_data` volume
on first creation. JWT, beacon and storage secrets auto-generate and are written
there, so later starts keep them. Production overlays may inject `FORGEC2_*`
values; a custom read-only config mount must provide every secret explicitly.
Database rows persist in `postgres_data`; uploads, keys, backups and logs persist
in `sovereign_data`.

> **PostgreSQL backups:** the product creates encrypted `.fbk` snapshots and
> verifies a scratch restore. Keep the storage keys safe: losing them makes the
> backup unreadable even when PostgreSQL itself is intact.

### Backups

Encrypted snapshots (`<data_dir>/backups/*.fbk`, AES-256-GCM) run on a schedule:

```yaml
backup:
  retain: 14          # snapshots kept (0 = default 7)
  schedule: "daily"   # hourly | daily | weekly | monthly
```

Env equivalents: `FORGEC2_BACKUP_RETAIN`, `FORGEC2_BACKUP_SCHEDULE`.

Freshness is observable, so a stalled job is not discovered at restore time:

- `GET /api/v1/health` → `backup` includes `never_succeeded`, `manager_up`,
  `ready`, `warnings`, `probed_at`, `last_success`, `last_failure`,
  `last_restore`, `last_restore_failure`, `last_error` and `restore_checkpoint`.
- Prometheus exports success/failure totals, manager state, last-success time,
  readiness/warnings and probe time. Before the first success,
  `sovereign_backup_age_seconds` is `+Inf`, never a healthy-looking zero.
- Ready-made rules live in [`deploy/prometheus-alerts.yml`](../deploy/prometheus-alerts.yml).
  Alert on `sovereign_backup_ready_status == 0`, manager-down, failures and a
  stale probe; do not rely on backup age alone.

### Production overlay

`docker-compose.prod.yml` hardens the base stack for real deployments:
`read_only` rootfs (+ tmpfs for `/tmp` and home), `mem_limit` / `pids_limit`,
`FORGEC2_JWT_SECRET` required, storage keys forwarded from `.env`, bind
`0.0.0.0` by default.

```bash
cp .env.example .env            # set DB_PASSWORD and FORGEC2_JWT_SECRET
docker compose -f docker-compose.yml -f docker-compose.prod.yml up -d --build
curl -kfsS https://127.0.0.1:8000/health
```

## Option B — Linux, bare binary (external PostgreSQL required)

```bash
# from the GitHub Release page for your version:
curl -LO https://github.com/r0si/sovereign/releases/download/vX.Y.Z/sovereign-server-linux-amd64
chmod +x sovereign-server-linux-amd64
cp config.example.yaml config.yaml
# Edit database.dsn, then start:
./sovereign-server-linux-amd64 -config config.yaml
```

## Option C — Windows, bare binary (external PostgreSQL required)

```powershell
# download sovereign-server-windows-amd64.exe from the GitHub Release page,
# rename it, then from that folder:
Copy-Item config.example.yaml config.yaml
# Edit database.dsn, then start:
.\sovereign-server.exe -config config.yaml
```

Open `https://<host>:8000` (self-signed cert on first run; TLS on by default).
PostgreSQL holds durable rows. `data/` (or the `sovereign_data` volume) holds
uploads, keys, backups and logs; back up both the database and that directory.

The console binds **every interface** by default (`server.host: 0.0.0.0`), so
it can be operated from another host or container network. Two consequences:

- Opening this server's own address from any browser works immediately: a
  same-origin request needs no `server.allowed_origins` entry. List a hostname
  under `server.allowed_origins` only when a console hosted on a **different**
  origin must call this API. A loopback page (Vite dev server) may reach a
  loopback server across ports; a loopback page cannot reach a public host.
- Set `server.host: 127.0.0.1` to keep the console local. The SOCKS relay
  stays local either way (`server.socks_listen_host`).

TLS posture is configurable per termination point: extra `https`/`tls`
listeners can require verified client certificates, verify them against their
own CA, or raise their floor to TLS 1.3 — see
[`docs/LISTENER_TLS.md`](LISTENER_TLS.md) for the merge rules and the
client-certificate path for implants.

## Hot update (from the console)

The console can check for newer releases because the check is opt-in and phones
home to `api.github.com`:

```yaml
# config.yaml
server:
  update_check_enabled: true
  update_check_repo: r0si/sovereign   # defaults to the repository the binary was built from
```

PostgreSQL is the only production driver. A release may run schema migrations,
and swapping the binary back cannot undo those rows. Until the restarter can
restore a verified product snapshot, **console installation is refused before
the swap**. Take a verified encrypted backup, stop the service, replace the
binary and start it with the existing deployment script; that path keeps the
previous binary and rolls back when `/health`, `/ready` or `/login` fails.

The legacy restarter protocol remains defensive: the new process writes its
success marker only after `/ready` passes, and the restarter independently
probes the configured HTTP(S) `/ready` URL before discarding the previous
binary. A bound port alone is never success.

The outcome is audited (`hot_update_result`) and readable at
`GET /api/update-progress` under `last_result`
(`success` / `failed` / `rolled_back` / `interrupted`).

#### The release asset contract

The updater reads the GitHub releases API and installs exactly one asset. A
release (including a fork's) must therefore publish, for the platform it
targets:

| Asset | Required | Purpose |
|---|---|---|
| `sovereign-server-<os>-<arch>[.exe]` | yes | the installable binary |
| `sovereign-server-<os>-<arch>[.exe].sha256` | yes | checksum of **that** binary |
| `sovereign-server-<os>-<arch>[.exe].sha256.sig` | when signing is on | detached Ed25519 signature |

Anything else in the release — the one-click archives, the SBOM, `QUICKSTART.txt`,
other platforms' binaries — is ignored by the picker, and a checksum that
belongs to a different platform is **not** accepted for this one. A release
that publishes no binary for the running platform, or two binaries that both
match it, is refused instead of guessed. `internal/server/update_release_contract_test.go`
pins this contract against a simulated multi-platform release.

### Manual upgrade (and the escape hatch)

The hot update needs a working installation; to replace the binary by hand:

```powershell
# Windows
$env:V = "v2.7.1"
curl.exe -L -o sovereign-server.exe.new "https://github.com/r0si/sovereign/releases/download/$env:V/sovereign-server-windows-amd64.exe"
# verify against the published checksum before swapping:
curl.exe -L -o server.sha256 "https://github.com/r0si/sovereign/releases/download/$env:V/sovereign-server-windows-amd64.exe.sha256"
Get-FileHash sovereign-server.exe.new -Algorithm SHA256   # compare with server.sha256
taskkill /f /im sovereign-server.exe
Move-Item -Force sovereign-server.exe sovereign-server.exe.prev
Move-Item -Force sovereign-server.exe.new sovereign-server.exe
.\sovereign-server.exe -config config.yaml
```

```bash
# Linux
V=v2.7.1
curl -LO "https://github.com/r0si/sovereign/releases/download/$V/sovereign-server-linux-amd64"
sha256sum -c "sovereign-server-linux-amd64.sha256" 2>/dev/null || curl -LO "https://github.com/r0si/sovereign/releases/download/$V/sovereign-server-linux-amd64.sha256"
sha256sum -c sovereign-server-linux-amd64.sha256
mv sovereign-server sovereign-server.prev && mv sovereign-server-linux-amd64 sovereign-server
./sovereign-server -config config.yaml
```

`scripts/deploy.ps1` / `scripts/deploy.sh` do the same thing from a source
checkout, with a health check and an automatic rollback to the `.prev` binary.

> **Upgrading from 2.7.0**: the hot update in 2.7.0 could not select the right
> asset and never restarted the server, so 2.7.0 cannot update itself. Update
> **once by hand** (above), and every later release can be installed from the
> console.

## Cut a release (maintainers)

```bash
git tag vX.Y.Z
git push origin vX.Y.Z   # records a version only; does not publish artifacts
```

The tag is stamped into the binary (`-version` reports it; `/health`
reports it too). The `linux/amd64` build asserts this in CI and fails the
release if the tag didn't make it in. Custom `FORGEC2_PORT` is honored by
both the server and the container healthcheck.

The same tag also publishes the **container**: the release workflow calls
`container.yml`, which builds a multi-arch image (`linux/amd64` **and**
`linux/arm64`) and tags it `vX.Y.Z`, `X.Y.Z` and `:latest`. The image build
takes about three minutes because the builder stages run on the build machine
and cross-compile the Go binary (`TARGETOS`/`TARGETARCH`) instead of emulating
the target architecture. The published binary is stripped (`-s -w`, 59.5 MiB)
and the release fails if it grows past 70 MiB.

## Beacon rate limits

Two budgets guard the beacon path, and they answer different questions:

| Budget | Keyed by | What it stops |
|---|---|---|
| address | the source address | an unauthenticated flood from one address |
| agent | the agent id, once the frame is decrypted | one misbehaving agent spending everyone else's allowance |

The **address budget scales with the number of agents the server has seen
from that address**. A cloud provider's NAT egress is one address for hundreds
of implants, and a fixed per-address budget throttles them all together — the
symptom is a fleet that "went offline" while the server was idle. An address
with no known agent keeps the base budget, so an unauthenticated flood is still
cut, and the scale factor is capped (64 agents per address) so one address
cannot inflate its own budget without bound.

`rate_limit.beacon.limit` / `.window` set both budgets. A refused check-in
answers **429 with `Retry-After`**; the implant treats that as retryable and
backs off instead of failing. `/ready` publishes `checks.beacon_agents`
("N agent(s) tracked, M check-in(s) refused") and warns while M is above zero;
`/api/v1/health` publishes `beacon_agents_tracked` and `beacon_agents_refused`.

```yaml
rate_limit:
  beacon:
    limit: 120      # per agent, and per address (scaled by the agents there)
    window: 60      # seconds
```

## Monitoring what the server says about itself

`GET /health` is liveness and `GET /ready` is readiness, but `/ready` also carries warnings a monitor should act on.
Several describe features that keep running while being useless, which is why they are listed explicitly:

| Check | Warning when | What to do |
|---|---|---|
| `notification_delivery` | a route has **never delivered** since the process started | send a test from the console; the response now says *why* it failed |
| `automation_actions` | a rule's actions have **never landed** | the rule-set health report names the rule and the last dispatch error |
| `plugins` | one or more packages were **rejected at load** | `GET /api/plugins/failures` names them and suggests the next step |
| `auto_retries` | a **burst** of read-only tasks was re-issued automatically (>20 since start) | the link is timing out, not the task: check the beacon's connectivity before the report's reasons |
| `audit_chain` | the chain does not verify in the ready window | treat as an incident: `docs/AUDIT_EXPORT.md` explains what it can and cannot prove |
| `task_queue` | a beacon holds a pending task older than **its own sleep interval plus two minutes** | the beacon is not polling, not slow: `GET /api/stats/tasks/queue` names the host and the age |
| `build_toolchain` | the server process cannot build a payload (`go` missing from its PATH, or an unwritable `GOCACHE`) | `GET /api/generate/toolchain` names the missing piece; a shell where `go` works proves nothing about the service account |
| `build_history` | the last 24 h of builds **all failed** (at least three of them) | `GET /api/stats/builds/failures` names the cause; one failed build is a typo, a run of them is a broken toolchain |
| `ws_slow_clients` | a console socket could not keep up with a **reliable** frame and was closed so it would resync | nothing is lost (the browser reconnects and refetches), but a rising count means browsers are falling behind: check client CPU/network before believing a page is stuck |
| `bundle_signing` | never warns; reports whether handover bundles carry an Ed25519 signature | an unsigned bundle is a legitimate choice; set `FORGEC2_BUNDLE_SIGNING_KEY` when signatures are required |

Both delivery checks use "never delivered", not "anything failed": one failure after a hundred successes is a blip, and a
probe that warns on blips gets muted. Neither makes the server **unready** - the process is fine, the notification path is
not - so `status` stays `ok` and the condition travels in `warnings`.

Alerting on `warnings` being non-empty is the intended integration; alerting on the status code alone will miss warning-only regressions.

`GET /ready?download=1` files the snapshot instead of polling it: the same payload with
`Content-Disposition: attachment; filename="ready_<instant>.json"`, `X-Export-Scope: probe at <RFC3339>` and a `probed_at`
field. Use it when a probe result is going into a ticket — the instant appears in three places because a snapshot without one is
not evidence — and leave the plain `/ready` for the monitor, which is the cheaper request.

The checks below answer **not ready** (503), because the process cannot do its job without them:

| Check | Not ready when | What to do |
|---|---|---|
| `database` | the handle is missing, or a probe query fails | the message distinguishes *unavailable* (never initialised) from *error* (the probe failed) |
| `listeners` | an enabled listener has `status=error`, is absent from the live registry, or its runtime reports stopped | the count includes enabled and disabled profiles; fix or restart the named listener. A count of `0` is **ready** for a console-only deployment, and disabled/stopped profiles are ignored |
| `listener_failures` | at least one enabled listener cannot be confirmed running | an additive array names each `listener_id`, `name`, `scheme`, `address` and actionable `reason`; `listeners` itself remains the legacy numeric count |
| `backup_restore` | PostgreSQL has no verified restore checkpoint, or the latest one is stale | run the PostgreSQL backup/restore drill and investigate `last_error`; this check is mandatory for the only supported production driver |

For PostgreSQL, `backup_restore` has three evidence states: **verified** (`status` is `ok`, with a successful scratch-restore checkpoint no more than 8 days old), **unproven** (the backup manager is not initialised or there is no successful checkpoint), and **stale** (the latest successful checkpoint is older than 8 days). `age_seconds`, `checkpoint_ready` and `restore_checkpoint` describe the evidence; `last_restore`, `last_failure` and `last_error` identify the most recent restore attempt and failure. Only **verified** is ready.

The distinction is the point of this section: `database`, `listeners`/`listener_failures` and PostgreSQL `backup_restore` are **liveness of function**, while the warnings above are **health of features**. A monitor that restarts on a warning restarts a working server; one that ignores the not-ready checks reports a broken one as healthy.

Each warning is **also written to the audit log once per episode** - `observability_warning` when it starts (or its count
rises) and `observability_recovered` when it returns to zero - so the trail records *when* a route started looking broken
and *when* it was fixed. A row per poll would bury the trail in its own alarm, which is why the writes are tied to
transitions rather than to the probe.

A counter that has been fixed can be cleared, which is what removes the warning: `POST /api/notification-routes/stats/reset`
for delivery counters and `POST /api/automation/action-stats/reset` for rule actions, both discoverable at runtime in
`/api/exports/capabilities`.

## Troubleshooting

| Symptom | Cause / fix |
|---|---|
| `port 0.0.0.0:8000 is already in use` | Another instance is running: `taskkill /f /im sovereign-server.exe` (Windows) or `docker compose down` / `pkill sovereign-server` (Linux). Or change `server.port` in `config.yaml`. |
| PostgreSQL connection failure (Docker) | Confirm `DB_PASSWORD` is set and `postgres` is healthy: `docker compose ps` and `docker compose logs postgres sovereign`. The app waits for `service_healthy`; external DSNs must be reachable from the container. |
| `unhealthy` container right after `up` | Normal for ~30s (Go build + first-run migrations). `docker compose ps`; `start_period` covers it. If still unhealthy: `docker compose logs sovereign`. |
| Browser cert warning | Expected: self-signed cert generated at `data/server.crt`. Accept once, or put `cert_file`/`key_file` with a real cert in `config.yaml`. |
| Windows SmartScreen / Defender flag | Unsigned exe — click “More info → Run anyway”; consider adding a Defender exclusion for the folder on lab machines. |
| Windows Firewall prompt on first start | Allow private networks so agents can reach port 8000. |
| `AI not configured` | Set `ai.api_key` in `config.yaml` or `FORGEC2_AI_API_KEY` env. |
| AI provider switch without editing config | `FORGEC2_AI_PROVIDER=commandcode FORGEC2_AI_MODEL=deepseek/deepseek-v4.1-flash` overrides `ai.provider`/`ai.model`; `commandcode` is a built-in provider (endpoint `https://api.commandcode.ai/provider/v1`) whose default model is DeepSeek V4.1 Flash. |
| Agents can't check in (Docker) | Publish the beacon port and point agents at the host address. `FORGEC2_HOST=0.0.0.0` makes the console reachable; set `server.allowed_origins` only for a console hosted on a different origin. |
| `DB_PASSWORD ... required` | Copy `.env.example` to `.env` and set `DB_PASSWORD`; the default Compose stack always starts PostgreSQL. |
