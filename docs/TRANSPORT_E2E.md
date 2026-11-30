# Advanced Transport E2E Checklist

Authorized lab validation only. Goal: prove **Generate → Listener → Check-in → Task** for each advanced channel.

## Common prerequisites

1. Server running (`sovereign-server.exe -config config.yaml`), `/health` → `ok`.
2. Operator logged into UI with generate + listeners permissions.
3. Implant host can reach the listener (firewall, NAT, TLS certs as needed).
4. After implant code/ldflags change: **regenerate** payload (do not rely on `set_sleep` alone).

## HTTP(S) baseline (Core)

| Step | Action | Pass? |
|------|--------|-------|
| 1 | Create HTTP listener (e.g. `:8443`) | |
| 2 | Generate page: select listener, transport HTTP(S) | |
| 3 | Build Windows EXE / Linux ELF | |
| 4 | Run implant; agent appears online | |
| 5 | Shell `whoami` / `id` returns output | |

## Multi-C2 failover (HTTP(S) baseline extension)

| Step | Action | Pass? |
|------|--------|-------|
| 1 | Create two HTTP(S) listeners, e.g. primary `:8443` and backup `:9443` | |
| 2 | Generate page: select the primary listener; set **Failover C2** to `https://backup-host:9443` | |
| 3 | Confirm the preview/sent `c2_url` is `https://primary-host:8443,https://backup-host:9443` | |
| 4 | Build a Go artifact (EXE/ELF/DLL) or token stager; the full comma-separated list is embedded | |
| 5 | Run the artifact with both listeners up; the beacon registers over the primary | |
| 6 | Stop the primary listener (keep the backup up); the next beacon fails over and returns online | |
| 7 | Restart the primary; the agent may continue on the backup or move back, and tasks still round-trip | |
| 8 | Re-register/restart the artifact; the server-delivered primary replaces the first entry but the backup list survives | |
| 9 | Repeat with a Go artifact built for a raw transport (`tcp://primary:4444,tcp://backup:4444`, or `quic://`): stop the primary listener; the next beacon answers from the backup and keeps using it | |

Pass criteria:

- The generated config contains the whole list, not just the listener origin.
- A server-delivered network config updates the primary without deleting the operator's backups.
- The stager's stage-1 fetch goes to the primary origin; stage-2 keeps the full list.
- Unsupported failover schemes, credentials or query strings are rejected at generate time (400), not baked into a dead payload.
- The PowerShell one-liner is intentionally single-endpoint (its template dials one URL); use a Go artifact for failover.
- Endpoint failover is not HTTP-only: TCP/TLS, UDP, QUIC and ICMP sweeps try every configured endpoint of their own scheme (active endpoint first), remember the one that answered, and never dial a foreign-scheme entry with the wrong framing. DNS keeps its dedicated `dns.domain`/`dns.server` config and SMB its local pipe/socket.

## Backpressure, 5xx and invalid 200s

| Step | Action | Pass? |
|------|--------|-------|
| 1 | Temporarily lower `rate_limit.beacon` in the lab config or drive more than the default 100 requests/60 s from one IP | |
| 2 | Observe the 429 response: `Retry-After` header and JSON `retry_after` are both present | |
| 3 | Keep the agent running; it stays registered and wakes after the advertised delay instead of re-handshaking in a tight loop | |
| 4 | Return 503 (or 500) from the beacon route for a few requests; the agent backs off and recovers without dropping its ECDH session | |
| 5 | Put a proxy/captive portal in front that answers `200 text/html`; the agent treats it as a failure, keeps pending results and retries | |
| 6 | Return a malformed 200 once, then restore the real beacon; queued results arrive after recovery and are not lost | |
| 7 | Force a 400 on the register frame (e.g. clear the local state marker against an already-registered UUID); the next beacon uses the authenticated handshake path | |
| 8 | Trigger a server-side re-registration (`reregister`); the local `registered` marker is removed, so a restart re-enrolls instead of assuming a stale registration | |

Pass criteria:

- 429/5xx do not invalidate the session or force immediate fast-mode retries; the backoff floor is at least the server's `Retry-After`.
- Invalid 200 bodies do not clear `beaconConsecutiveFailures` and do not silently drop task results.
- Encrypted-frame results/acks are re-queued on transport/parse failure; auth frames requeue before transmission because they carry no task body.
- Result replay is safe: the server's ResultID idempotency cache absorbs a duplicate when the request was processed but the reply was lost.

## Online config refresh, network changes and secret TTL

| Step | Action | Pass? |
|------|--------|-------|
| 1 | Keep a Go beacon online with a long sleep (e.g. 300 s) and note its listener endpoint / sleep values | |
| 2 | Change the bound listener's host or port, or change the agent's sleep via the UI / `set_sleep`, without rebuilding | |
| 3 | On the next beacon the encrypted response carries `network_config`; the agent applies the new endpoint/sleep and persists it | |
| 4 | Leave the config unchanged for several beacons: no `network_config` is attached; after 15 minutes it is resent as a self-heal | |
| 5 | Restart the agent: it starts from the persisted applied config, not the original build-time values | |
| 6 | Toggle the network (Wi-Fi/VPN unplug/replug); the agent wakes within ~40 s instead of sleeping out the interval and reconnects | |
| 7 | Set the agent host clock 10 minutes behind (or ahead) and restart it: the first registration is rejected, the agent learns the offset from the response `Date`, and the next attempt succeeds without touching the server | |
| 8 | Lower `rate_limit.beacon`, exceed it, and scrape `/metrics`: `sovereign_beacon_rate_limited_total` increases while the 429 keeps `Retry-After` | |
| 9 | Mint a secret and leave it unused past `server.reg_secret_orphan_ttl_hours` (age the row to avoid waiting): registration is refused before the hourly sweep runs | |
| 10 | Use a secret that is already bound to a deployed agent after any TTL: it still authenticates | |
| 11 | Enable a sleep mask (`set_sleep_mask`) or evasion on a build with a long sleep, then change networks during the sleep | |

Pass criteria:

- Config delivery is change-triggered and periodic (15 min); an unchanged config is not retransmitted on every beacon.
- Datagram transports (UDP/ICMP/DNS) skip a blob that cannot fit one response frame; the next fitting beacon delivers it.
- Re-applying the identical config is a no-op — no persisted-blob rewrite and no network reparse.
- Both the regular sleep and the JIT-scheduler sleep are interrupted by a confirmed network change (two consecutive polls); a flapping link does not wake the agent on every poll, and confirmed wakes are capped at one per minute.
- Masked and evasive sleeps observe the same confirmed change: a masked sleep runs in 5 s chunks inside one encrypt/decrypt window and returns early, and the evasion path checks the wake after each chunk, so a multi-hour sleep does not delay the reconnect beyond the monitor's confirmation window.
- A clock-skewed agent recovers from the `Date` header of the rejection itself; no server-side change is needed, and the offset drops back to zero once the host clock is correct.
- Expired unbound secrets are refused at authentication, not only deleted later; bound secrets never expire; the orphan sweep runs at startup and hourly.

## Pending-result spool (crash recovery)

Run this with a Go-agent build on plain HTTP so the server can be stopped without certificate noise.

| Step | Action | Pass? |
|------|--------|-------|
| 1 | Queue a task whose output carries a unique marker (e.g. `shell` → `echo spool-marker`), then stop the server (or firewall the beacon port) before the result is delivered | |
| 2 | Wait ~2 s, then inspect the agent state directory: `results.spool` exists, and a string search finds no `spool-marker` plaintext in it | |
| 3 | Kill the agent process abruptly (Task Manager / `taskkill /f`), restart it while the server is still unreachable | |
| 4 | Start the server again; after the first encrypted beacon the result arrives exactly once, with the marker intact | |
| 5 | Deliver another result successfully, restart the agent, and confirm no duplicate result row appears | |
| 6 | Append bytes to `results.spool`, restart the agent, and confirm it discards the file and beacons normally (no crash loop) | |
| 7 | Copy the state directory to a build with a different registration secret/identity key and start it: the spool is discarded instead of decrypted | |
| 8 | Queue >1024 results (or >16 MiB of output) with the server unreachable, restart, and confirm the oldest are dropped and `dropped_results` reports the gap | |

Pass criteria:

- Results enqueued more than the 1 s debounce before the crash are restored in order; only results created inside the final debounce window may be lost.
- The spool is AES-256-GCM ciphertext (`FC2SP1` header, random nonce, AAD bound to the agent UUID); no task output, filename or path appears in plaintext.
- In-flight results stay in the snapshot until the server reply decrypts, so a mid-beacon kill replays them; ResultID idempotency absorbs the replay.
- A successful delivery shrinks the spool and an empty queue removes the file; a restart after a clean delivery does not resurrect results.
- Corrupt, foreign or otherwise unauthentic spools are removed, never retried forever; the restored queue is re-bounded on load.
- A failed quick send from a self-exiting task (`kill`, `uninstall`, `migrate`) is flushed before the caller exits; a result lost while its initial fast-path send is still on the wire is not covered (it was never queued).
- Task acks are not restored: unacknowledged tasks may be redelivered and re-executed after a restart, exactly as before this change.

## Crash-safe agent state

The agent state directory holds the identity (`agent.uuid`, the X25519 key), the frame
sequence (`beacon.seq`), the registration marker, the pinned update key and the
last delivered network config. All of them are replaced through a same-directory
temp file + rename, so an interrupted write leaves the previous value instead of a
truncated file.

| Step | Action | Pass? |
|------|--------|-------|
| 1 | Start an agent and record the SHA-256 of `agent.uuid` and the identity key file | |
| 2 | While results are flowing, kill the process (`taskkill /f` / `kill -9`) and restart it | |
| 3 | Compare the hashes: the UUID and identity key are unchanged and `results.spool` still decrypts | |
| 4 | Run a second restart loop with the machine powered off mid-session (or simulate it by truncating `beacon.seq` to `0`) | |
| 5 | Confirm the agent recovers on the next beacon (signed resync / handshake); it does not stay stuck in a replay loop | |
| 6 | Drop a fake `.state-dead.tmp` (and `.results-dead.tmp`) into the state dir and start the agent | |
| 7 | Confirm both temp files are gone, `beacon.seq`/`agent.uuid`/the key are intact, and no plaintext key material remains on disk | |
| 8 | Leave the agent running for several beacons: the `registered` file's mtime stops changing (it is only rewritten when its value changes) | |

Pass criteria:

- A crash can leave the old or the new value, never a zero-length/partial state file; on Unix the mode stays `0600`, on Windows the files stay hidden.
- `beacon.seq` is flushed before the frame is sent; a lost/regressed sequence is recovered by the existing signed resync instead of a permanent replay rejection.
- The identity key is synced before its first use, so a power cut right after first start cannot rotate the identity and orphan the result spool.
- The delivered network config and pinned update key survive a crash; the agent does not silently fall back to a dead build-time endpoint or drop update pinning.
- Startup removes stale `.state-*.tmp` / `.results-*.tmp` files without touching live state, so a crashed write cannot leave private key bytes in a stray temp file.
- The registration marker is not rewritten on every beacon; a `reregister` still removes it and the next start attempts registration again.

## WSS (Hardened / Experimental)

| Step | Action | Pass? |
|------|--------|-------|
| 1 | Listener that serves WebSocket beacon path (same host as C2 HTTP or dedicated) | |
| 2 | Generate: **Beacon Transport = wss**, C2 URL `wss://host:port/...` or scheme from listener | |
| 3 | Ensure TLS cert trusted or `skip_tls` for lab only | |
| 4 | Implant check-in over WSS | |
| 5 | One interactive shell command | |

Notes: implant uses `SkipTLSVerify` when skip_tls is set. Production must use real certs.

## gRPC (Experimental)

| Step | Action | Pass? |
|------|--------|-------|
| 1 | Enable gRPC listener (`grpc_enabled` + `grpc_addr`) | |
| 2 | Generate: **Beacon Transport = grpc** | |
| 3a | Lab: C2 URL `grpc://host:port` (plaintext / insecure credentials) | |
| 3b | Prefer TLS: enable `server.tls_enabled` + cert/key; C2 URL `grpcs://host:port` | |
| 4 | Implant check-in | |
| 5 | Task round-trip | |

Notes:
- Implant uses **TLS when URL is `grpcs://`**, otherwise insecure `grpc://` (lab only).
- Server enables gRPC TLS when `tls_enabled` and cert/key load successfully.
- `SkipTLSVerify` applies to grpcs self-signed certs (same as HTTPS C2).
- Do not expose insecure gRPC on real networks.

## SSH transport (Experimental)

| Step | Action | Pass? |
|------|--------|-------|
| 1 | Server SSH transport listener (`ssh_enabled`, host key path, user) | |
| 2 | Generate: **Beacon Transport = ssh**, fill SSH user/password or base64 client key | |
| 3 | Optional: pin host key (`ssh_host_key` form field or auto from `server.ssh_host_key` private key file) | |
| 4 | Implant connects via SSH tunnel to C2 | |
| 5 | Task round-trip | |

Notes:
- When **SSHHostKeyStr** is set at generate time (auto from server host key file if present), implant **pins** the server host key.
- When pin is empty, implant falls back to `InsecureIgnoreHostKey` — **lab only**.

## DNS (Hardened)

| Step | Action | Pass? |
|------|--------|-------|
| 1 | DNS page: set domain/addr, Start | |
| 2 | Generate: protocol/transport DNS, optional DoH/DoT fields | |
| 3 | Implant check-in via DNS (or DoH fallback) | |
| 4 | Task round-trip | |

## Beacon plaintext compression (negotiated, gzip)

Both peers advertise `"comp":"gzip"` in their authenticated plaintext. A peer
compresses only after seeing the other's advertisement, so this is wire-compatible
with an older agent or server (no version bump, no plaintext fallback removal).

| Step | Action | Pass? |
|------|--------|-------|
| 1 | New agent checks in against this server; capture a beacon body | |
| 2 | Body carries `comp:gzip` in the decrypted request | |
| 3 | Queue a task producing >1 KiB of repetitive output; capture the next request | |
| 4 | Its decrypted plaintext begins with `FCZ1` and inflates to the same `BeaconRequest` | |
| 5 | Server's encrypted response also begins with `FCZ1` and inflates to the tasks | |
| 6 | Pair an old server (no `comp` in response) with the new agent: next request is plain JSON with `comp:gzip` present | |

Pass criteria:

- gzip is applied **before** AES-GCM; the `FCZ1` prefix is inside the ciphertext
  bound to `uuid || seq`, so a MITM cannot switch compression on or off.
- Frames <512 B or with <5 % savings stay byte-identical; an incompressible
  frame is not wrapped in a gzip header.
- Inflate is capped at 16 MiB; a corrupt gzip header or an expansion bomb is
  rejected as a beacon failure (results remain queued) instead of allocating
  arbitrary memory.
- Measured: 9,323 B request → 179 B; 10,875 B response → 152 B (at the
  original default compression level). The pooled BestSpeed writer used in
  production yields 225 B for the same 9 KiB frame but costs ~8 µs / 260 B
  instead of ~112 µs / 815 KiB, verified race-clean with 64 concurrent frames.

## WebSocket beacon framing

The beacon WebSocket carries the same v2 envelope as HTTP, with an optional
outer gzip layer and a `{"messages":[...]}` batch envelope. Plain `ws` uses a
raw TCP dial; `wss` performs exactly one uTLS handshake through Gorilla's TLS
dial hook. The implant decodes gzip and batches before beacon parsing, caps the
decoded frame at 16 MiB, and demultiplexes `remote_input` controls instead of
mistaking them for a beacon response. A malformed frame closes the connection
so the endpoint is retried.

| Step | Action | Pass? |
|------|--------|-------|
| 1 | Return a plain single-envelope WebSocket frame | |
| 2 | Return the same envelope gzip-compressed | |
| 3 | Return a batch containing a control message and an envelope | |
| 4 | Send a control frame before the envelope in a separate frame | |
| 5 | Send a gzip stream that expands beyond 16 MiB | |

Pass criteria: all four valid shapes yield the envelope; the control is
consumed without entering beacon JSON parsing; the oversized stream is rejected
without unbounded allocation.

## UDP fragmentation (beacons larger than one MTU)

UDP and ICMP share the transport-neutral FC2I framing in `pkg/protocol`.

| Step | Action | Pass? |
|------|--------|-------|
| 1 | Generate a UDP-protocol agent; queue a task whose output is >2 KiB | |
| 2 | Capture the beacon: multiple datagrams, each with the 12-byte FC2I header | |
| 3 | Deliver them out of order / drop one part and replay it | |
| 4 | Agent appears online and the result arrives exactly once (gRPC/HTTP task view) | |
| 5 | Force a large task list: the response arrives as several parts and the agent reassembles it | |
| 6 | Enable a malleable prepend/append profile and repeat plain and fragmented replies | |

Pass criteria:

- Parts carry a random 32-bit message id, a total count and a 0-based index;
  a partial set never reaches the beacon parser.
- Per-key assembly is capped at 256 KiB, 256 parts and 1024 concurrent keys;
  entries expire after 30 s and are swept periodically even when traffic stops.
- The splitter refuses a body above 256 KiB, matching the assembler. Datagram
  payloads are capped at 1220 bytes so FC2I + UDP + IPv6 headers fit a 1280-byte
  MTU; healthy IPv4 links still use the configured 1200-byte part size.
- Identical duplicate parts are idempotent even near the byte cap; conflicting
  duplicates, invalid total/index values and empty parts are rejected.
- Unfragmented datagrams remain byte-identical to the old transport. Both plain
  and reassembled replies have the configured malleable cover removed; non-JSON
  noise is ignored rather than reported as a successful beacon.
- Healthy link (8+ fast samples) uses 1200 B parts, medium 768 B, degraded/no
  data 512 B; every size reassembles to the same body.

## Length-prefixed stream framing

TCP, SMB and P2P beacon streams use one codec in `pkg/protocol`: a four-byte
big-endian payload length followed by exactly that many bytes. Beacon frames
are limited to 16 MiB; gossip control frames retain their 64 KiB limit. Reads
validate the length before allocation and use `io.ReadFull`; writes loop until
every byte is delivered, so a legal short write cannot truncate an envelope.
QUIC and SSH apply the same full-write and bounded-response rules to their
stream-framed exchanges.

| Step | Action | Pass? |
|------|--------|-------|
| 1 | Exchange a beacon over TCP, Unix SMB and P2P with short reads/writes | |
| 2 | Send zero length, a length above the transport limit, and a truncated body | |
| 3 | Verify the peer rejects each invalid frame without allocating its claimed body | |

## Link-quality adaptation (beacon cadence)

The agent samples one RTT per beacon exchange (no extra packets): an 8-entry
RTT ring plus an EWMA loss ratio. A pure 0–100 score maps median RTT and loss
into a sleep multiplier in [0.85, 1.75].

| Step | Action | Pass? |
|------|--------|-------|
| 1 | Fresh agent with configured interval; observe first beacons | |
| 2 | No samples -> sleep unchanged (scale exactly 1.0) | |
| 3 | Low-latency network; after 8 successes the interval tightens ~15% | |
| 4 | Add 100 ms artificial latency/loss; after ~8 beacons the interval lengthens | |
| 5 | Remove the impairment; cadence recovers without restarting the agent | |

Pass criteria:

- The multiplier is bounded and never negative; fast mode and explicit sleep
  modes still win (the factor is applied before jitter, once per sleep).
- Failures are measured at the transport layer only; a reached-but-rejected
  envelope is not counted as packet loss.

## Explicit transport migration

`POST /agents/:id/transport` with `{"transport":"tcp","c2_url":"tcp://host:4444"}`.

| Step | Action | Pass? |
|------|--------|-------|
| 1 | Open the agent detail page -> Transport migration card; queue `{transport:"tcp", c2_url:"tcp://host:4444"}` and confirm the audit row | |
| 2 | The next beacon response carries `transport_migrate` (inside the AEAD frame) | |
| 3 | Following beacon arrives over the new transport with the SAME session | |
| 4 | No re-registration, no sequence reset, no duplicate/lost results | |
| 5 | Queue with an unsupported scheme -> 400; viewer -> 403 | |
| 6 | Leave the agent offline past 5 min: the command expires and is never delivered | |

Pass criteria:

- One-shot and bounded (10 000 keys); expired commands are dropped, not applied late.
- A supplied URL becomes the primary endpoint while the failover chain survives.
- The agent refuses a command naming a transport it has no endpoint for.

## DNS and WSS fallback hardening

| Step | Action | Pass? |
|------|--------|-------|
| 1 | Set `ContentLengthJitter > 0`, block all WSS endpoints, keep an HTTP endpoint | |
| 2 | Next beacon falls back to HTTP and reaches the server (not rejected as malformed JSON) | |
| 3 | Configure `dns.server` with a non-default port (e.g. 127.0.0.1:5353) on UDP and TCP | |
| 4 | Both DNS modes dial the configured port and the agent checks in | |
| 5 | Configure a bare IPv6 DNS server (`::1`); dial is bracketed correctly | |

Pass criteria:

- The length-jitter prefix is applied exactly once per hop; raw envelopes stay
  valid JSON after the server strips the single prefix.
- A configured DNS port is never appended to; IPv6 literals are bracketed.

## Sign-off

| Transport | Date | Operator | Result | Notes |
|-----------|------|----------|--------|-------|
| HTTP(S) | | | | |
| WSS | | | | |
| gRPC | | | | |
| SSH | | | | |
| DNS | | | | |

Related: `docs/CAPABILITY_MATRIX.md`, Generate Shared Settings, Listeners page.

## API smoke (no implant required)

```powershell
powershell -File scripts/api-smoke.ps1 -TryDefaultAdmin
```

Expect health/ready/login SPA + unauthenticated 401 on `/api/*`, then (if login works) agents/modules/listeners/attack coverage + CSRF gate.

## Automated Go-agent E2E (no UI required)

The primary implant has a runtime gate that walks the whole operator path against
a throwaway server - no UI, no manual steps, nothing written outside `-WorkDir`:

```powershell
# Windows: real EXE
powershell -NoProfile -File scripts\e2e-agent-local.ps1
# Linux (also the CI variant): real ELF
pwsh -NoProfile -File scripts/e2e-agent-local.ps1 -WorkDir "$env:RUNNER_TEMP/e2e-agent" -KeepWork
```

What it proves, in order: throwaway server boot + `/health`; login with CSRF
cookie; `POST /api/listeners` (HTTP) reaches `running`; `POST /generate/{linux,exe}`
queues a real build through the job queue; the poll returns `completed` and the
download **is an executable** (magic checked: `MZ` / ELF); the agent registers
over v3, comes online, and its hostname/os/arch/pid/listener are backfilled on
the beacon after the registration frame; then a four-task matrix round-trips -
`shell` (random echo marker), `read` (file content stored as plain text after the
server decodes the wire base64), `find` (`name<TAB>size<TAB>YYYY-MM-DD HH:MM`
for a script-written fixture) and `get_sleep_mode` (`default`). The script also
locks an API contract: `POST /api/v1/tasks` for `read` without `command` answers
`400 task type read requires 'command' parameter` (not the opaque 500 this gate
originally hit).

Two operator-path traps this harness had to encode; they apply to any scripted
integration, not just this one:

1. **The server process must run with its CWD inside the checkout.** The payload
   generator injects its module `replace` directive by walking up from the
   current working directory to find `go.mod`; started elsewhere, every build
   fails and the API only reports a sanitized "Build failed" (the real reason is
   in the server log).
2. **Artifact downloads must ask for JSON.** The SPA middleware
   (`internal/server/server_http.go`) answers any non-API GET that does not carry
   `Accept: application/json`, `X-Requested-With: XMLHttpRequest` or a CSRF
   header with `index.html` - a download request without the header silently
   saves the SPA shell (2 KB "implant") instead of the binary.

`shell` is asserted ops-profile-aware: on a host the agent classifies as a
sandbox (VM heuristics in `env_windows.go`), the ops profile refuses shell by
design, so the gate asserts that refusal - including that no command output
leaks - instead of the marker. Linux probes keep the permissive profile and
assert the marker.

On failure the script keeps the DB, config, binaries and logs and tails the
server log; a fully green run deletes them, because they carry the
server-minted registration secret.
