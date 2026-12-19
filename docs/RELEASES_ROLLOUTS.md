# Fleet Releases and Phased Rollouts

Zshell can upgrade a fleet of agents through its signed `self_update` channel
one cohort at a time, with an observation window, an automatic pause on failure,
and a one-click rollback to a pinned earlier release.

## Release registry

A **release** is a signed record of one agent binary this server may upgrade to:

| Field | Meaning |
|---|---|
| `version` | Opaque label (`[A-Za-z0-9][A-Za-z0-9._+-]{0,63}`), e.g. `2.7.2-r3`. Agents built with `build_version=<label>` report it back as their version. |
| `platform`, `arch`, `format` | Derived from the image headers (`windows`/`linux`; `amd64`, `386`, `arm64`; `exe`/`elf`). Cross-OS or non-PE/non-ELF uploads are refused. |
| `sha256` | SHA-256 of the raw binary. |
| `signature` | Ed25519 signature over the raw SHA-256 digest, made with the teamserver update-signing key. This is exactly what an implant built with the pinned public key verifies. |
| `payload_id`, `filename`, `download_url` | The durable hosted copy served under `/<prefix>/<token>/<filename>` when the dedicated payload-host port is running, otherwise `/payloads/<id>/<filename>`. |
| `revoked` | A revoked release cannot be dispatched or rolled back to; running rollouts that target it are paused. |

Endpoints (operator role, `agents:write` for mutations):

- `POST /api/releases` — register a release from `build_id` (a completed EXE/ELF build job) or from `payload_id` + `filename` (an existing hosted payload). Optional `version`, `platform`, `notes`, `download_url`. The binary is copied into its own payload directory so later build-job cleanup cannot invalidate the download.
- `GET /api/releases` — list releases for the caller's tenant.
- `POST /api/releases/{id}/revoke` — mark a release revoked and pause running rollouts targeting it.

Approve the **built binary** that carries a `build_version` label; do not re-label an older binary with a newer version. The implant derives its reported version from the build stamp (`engine` — see `internal/payload/config_blob.go`), and the rollout scheduler uses the agent's reported version as the upgrade confirmation.

## Rollout state machine

```
POST /api/rollouts
        │  candidates = non-blocked agents in tenant matching selector,
        │               minus agents already reporting the target version
        ▼
   ┌ running ──(wave fails threshold, auto_rollback=false)──► paused
   │    │                                                        │ resume (operator accepts / renews window)
   │    │                                                        ▼
   │    ├── wave passes ──► next wave dispatched … ──► completed running
   │    │
   │    └──(wave fails threshold, auto_rollback=true)──► rolled_back
   ▼
   paused / running ── cancel ──► cancelled
   any non-rolled_back ── rollback ──► rolled_back
```

Request body for `POST /api/rollouts`:

```json
{
  "name": "prod wave rollout",
  "release_id": 3,
  "rollback_release_id": 2,
  "cohort_size": 10,
  "observation_seconds": 600,
  "max_failure_percent": 10,
  "auto_rollback": true,
  "selector": { "os": "windows", "arch": "amd64", "tags": ["prod"] }
}
```

- `cohort_size` (default 10): agents per wave. Candidates are sorted by agent id for determinism; the last wave may be smaller.
- `observation_seconds` (default 300): how long each dispatched wave is watched before evaluation. A wave is evaluated earlier only if every agent confirmed the target version, or the window expires. Agents still `pending_approval` hold the wave open (the two-man rule is not bypassed by the scheduler).
- `max_failure_percent` (default 10): if the percentage of failed or unconfirmed agents in a wave exceeds this, the rollout pauses (or rolls back when `auto_rollback` is set).
- `selector`: empty matches all non-blocked agents in the tenant. `tags` are ANDed; `os`/`arch` are case-insensitive. Agents already reporting the target version are recorded as `skipped` ("already on target version").
- `rollback_release_id`: required for `auto_rollback`; must match the target's platform/arch and not be revoked.

What counts as success: a `self_update` task ending in `completed` means the new binary was verified and staged, not that the new implant is running. An assignment becomes `succeeded` only when the agent reconnects and reports the target version. Agents that never confirm within the observation window are marked `failed` so a silent no-op can never release the next wave.

OpenAPI routes: `/api/rollouts`, `/api/rollouts/{id}`, `/api/rollouts/{id}/pause`, `/api/rollouts/{id}/resume`, `/api/rollouts/{id}/cancel`, `/api/rollouts/{id}/rollback`.

## Tasks and safety gates

Every `self_update` task is created through `createTask`, so all existing gates apply unchanged: argument validation, Rules of Engagement, adaptive OPSEC, kill-switch, engagement windows/deadlines, per-agent pending ceiling, and two-man approval when `security.require_approval` is enabled (`self_update` is in `dangerousTaskTypes`). Rollout tasks use an idempotency key (`rollout-<id>-<agent>-w<n>` / `rollback-<id>-<agent>`), so scheduler retries cannot queue the same upgrade twice.

## Agent version stamping

`build_version` is accepted by the binary build form (`/generate/exe`, `/generate/dll`, `/generate/linux`). It is carried inside the encrypted runtime config blob and reported as the agent's version on every beacon. When absent, the built-in agent version is reported.

## Notes and limits

- `exec_module` modules are PE images: the agent validates machine type, process bitness and export presence before mapping. Non-Windows agents still respond with an explicit unsupported error after static validation.
- `POST /api/tasks/preflight` is the read-only dry run for task creation; see [CAPACITY.md](CAPACITY.md) for the storage sizing background.
