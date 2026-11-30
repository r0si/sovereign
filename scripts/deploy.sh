#!/usr/bin/env bash
# deploy.sh — build, deploy and verify a Sovereign server instance.
#
# One command that takes the working tree to a running, verified server:
#
#   preflight -> build (frontend bundle + Go binary) -> stop the old instance
#   -> start the new one -> health/ready/login smoke -> rollback
#
# The previous binary is kept as sovereign-server.prev. A new instance that
# does not come up healthy is rolled back to that binary and started again,
# so a bad build never leaves the box down.
#
# Usage:
#   bash scripts/deploy.sh
#   bash scripts/deploy.sh --skip-checks --port 8000
#   bash scripts/deploy.sh --no-start
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(dirname "$SCRIPT_DIR")"
cd "$ROOT_DIR"

CONFIG="config.yaml"
PORT=0
SKIP_CHECKS=0
SKIP_FRONTEND=0
NO_START=0
NO_ROLLBACK=0
HEALTH_TIMEOUT=60

while [ $# -gt 0 ]; do
  case "$1" in
    --config)       CONFIG="$2"; shift 2 ;;
    --port)         PORT="$2"; shift 2 ;;
    --skip-checks)  SKIP_CHECKS=1; shift ;;
    --skip-frontend) SKIP_FRONTEND=1; shift ;;
    --no-start)     NO_START=1; shift ;;
    --no-rollback)  NO_ROLLBACK=1; shift ;;
    --timeout)      HEALTH_TIMEOUT="$2"; shift 2 ;;
    -h|--help)      sed -n '2,20p' "$0"; exit 0 ;;
    *) echo "unknown option: $1" >&2; exit 2 ;;
  esac
done

step() { printf '\n\033[36m==> %s\033[0m\n' "$1"; }
ok()   { printf '  \033[32mOK\033[0m   %s\n' "$1"; }
warn() { printf '  \033[33mWARN\033[0m %s\n' "$1"; }
fail() { printf '  \033[31mFAIL\033[0m %s\n' "$1"; }

# ---------------------------------------------------------------- 0. preflight
step "Preflight"
for cmd in go node npm; do
  command -v "$cmd" >/dev/null 2>&1 || { echo "ERROR: $cmd is required but not installed" >&2; exit 1; }
done
[ -f "$CONFIG" ] || { echo "ERROR: config '$CONFIG' not found - run 'bash scripts/setup-dev.sh'" >&2; exit 1; }
ok "toolchain and config present"

# Read a scalar only from the top-level server section. Defaults match config.Load:
# TLS is on, and an omitted port is 8000.
server_setting() {
  awk -v key="$1" '
    /^[^[:space:]#][^:]*:/ { in_server = ($0 ~ /^server:[[:space:]]*$/) }
    in_server && $0 ~ "^[[:space:]]+" key ":[[:space:]]*" {
      sub("^[[:space:]]+" key ":[[:space:]]*", "")
      sub(/[[:space:]]+#.*$/, "")
      gsub(/^["'\'' ]+|["'\'' ]+$/, "")
      print
      exit
    }
  ' "$CONFIG"
}

if [ "$PORT" -le 0 ]; then
  PORT="${FORGEC2_PORT:-$(server_setting port)}"
  [ -n "$PORT" ] || PORT=8000
fi
ok "probe port $PORT"

BIND_HOST="${FORGEC2_HOST:-$(server_setting host)}"
BIND_HOST="${BIND_HOST:-0.0.0.0}"
TLS_ENABLED="$(server_setting tls_enabled)"
if [ "$TLS_ENABLED" = "false" ]; then
  PROBE_SCHEME=http
  CURL_ARGS=(-fsS --max-time 3)
else
  PROBE_SCHEME=https
  # The default server certificate is self-signed. Certificate verification is
  # relaxed only for this loopback deployment probe, never for the server.
  CURL_ARGS=(-k -fsS --max-time 3)
fi
PROBE_BASE="$PROBE_SCHEME://127.0.0.1:$PORT"
ok "probe scheme $PROBE_SCHEME"

# Same-origin access needs no allowlist, so a wildcard bind means any host
# that can route here can reach the login page.
if [ "$BIND_HOST" = "0.0.0.0" ] || [ "$BIND_HOST" = "::" ] || [ -z "$BIND_HOST" ]; then
  warn "the console binds $BIND_HOST - any host that can route to this machine can reach the login page; set server.host: 127.0.0.1 to keep it local"
fi

# Preserve the last good binary BEFORE the build overwrites it. Otherwise a
# failed readiness/login probe would roll back to the same failing candidate.
BINARY="$ROOT_DIR/sovereign-server"
PREVIOUS="$ROOT_DIR/sovereign-server.prev"
if [ "$NO_START" -eq 0 ] && [ -f "$BINARY" ]; then
  cp -f "$BINARY" "$PREVIOUS" && ok "previous binary kept as sovereign-server.prev"
fi

# -------------------------------------------------------------------- 1. build
step "Build"
BUILD_ARGS=("-NoProfile" -ExecutionPolicy Bypass -File "$SCRIPT_DIR/build-embedded.ps1")
[ "$SKIP_CHECKS" -eq 1 ] && BUILD_ARGS+=("-SkipChecks")
[ "$SKIP_FRONTEND" -eq 1 ] && BUILD_ARGS+=("-SkipFrontend")
BUILD_ARGS+=("-NoRestart")
if command -v pwsh >/dev/null 2>&1; then
  pwsh "${BUILD_ARGS[@]}"
else
  # No PowerShell on the box: do the same steps by hand.
  if [ "$SKIP_FRONTEND" -eq 0 ]; then
    ( cd frontend && npm run gen:openapi && npm run build )
    rm -rf internal/webdist/dist.new
    mkdir -p internal/webdist/dist.new
    cp -r frontend/out/. internal/webdist/dist.new/
    rm -rf internal/webdist/dist
    mv internal/webdist/dist.new internal/webdist/dist
    node scripts/normalize-webdist.mjs
    if [ "$SKIP_CHECKS" -eq 0 ]; then ( cd frontend && npm run check ); fi
  fi
  go build -o sovereign-server ./cmd/server
fi
ok "build finished"

if [ "$NO_START" -eq 1 ]; then
  echo
  echo "Build only (--no-start): the running instance was not touched."
  exit 0
fi

# ------------------------------------------------------------- 3. stop the old one
step "Stop the running instance"
if pgrep -f "$BINARY" >/dev/null 2>&1; then
  pkill -f "$BINARY" || true
  for ((attempt = 0; attempt < 20; attempt++)); do
    sleep 0.5
    pgrep -f "$BINARY" >/dev/null 2>&1 || break
  done
  if pgrep -f "$BINARY" >/dev/null 2>&1; then
    pkill -9 -f "$BINARY" || true
    sleep 1
  fi
  ok "old instance stopped"
else
  ok "no running instance found"
fi

# ---------------------------------------------------------------- 4. start it up
# -------------------------------------------------------------------- 5. verify
wait_for_deployment() {
  local pid="$1" deadline=$(( $(date +%s) + HEALTH_TIMEOUT ))
  local body
  PROBE_ERROR="no response"
  while [ "$(date +%s)" -lt "$deadline" ]; do
    if ! kill -0 "$pid" 2>/dev/null; then
      PROBE_ERROR="process $pid exited"
      return 1
    fi

    # A successful loopback HTTP response also proves that the server has
    # bound the configured port; kill -0 alone cannot distinguish a process
    # still starting from one serving requests.
    if ! body="$(curl "${CURL_ARGS[@]}" "$PROBE_BASE/health" 2>/dev/null)"; then
      PROBE_ERROR="/health did not answer"
      sleep 1
      continue
    fi
    if ! grep -Eq '"status"[[:space:]]*:[[:space:]]*"ok"' <<<"$body"; then
      PROBE_ERROR="/health returned a non-ok body: $body"
      sleep 1
      continue
    fi

    if ! body="$(curl "${CURL_ARGS[@]}" "$PROBE_BASE/ready" 2>/dev/null)"; then
      PROBE_ERROR="/ready did not answer"
      sleep 1
      continue
    fi
    if ! grep -Eq '"status"[[:space:]]*:[[:space:]]*"ok"' <<<"$body"; then
      PROBE_ERROR="/ready returned a non-ok body: $body"
      sleep 1
      continue
    fi

    if ! body="$(curl "${CURL_ARGS[@]}" "$PROBE_BASE/login" 2>/dev/null)"; then
      PROBE_ERROR="/login did not answer"
      sleep 1
      continue
    fi
    if [ "${#body}" -le 100 ] || ! grep -qi '<html' <<<"$body"; then
      PROBE_ERROR="/login did not serve the console bundle"
      sleep 1
      continue
    fi
    return 0
  done
  return 1
}
step "Start the new instance"
mkdir -p logs
start_instance() {
  local binary="$1"
  # nohup is available on both Linux and macOS and keeps the server alive after
  # this non-interactive deploy shell exits without a session-detaching command.
  nohup "$binary" -config "$CONFIG" >logs/stdout.log 2>logs/stderr.log &
  START_PID=$!
  sleep 1
  kill -0 "$START_PID" 2>/dev/null
}

if ! start_instance "$BINARY"; then
  fail "the new instance exited during startup (PID ${START_PID:-unknown})"
  [ -f logs/stderr.log ] && tail -n 30 logs/stderr.log
  if [ "$NO_ROLLBACK" -eq 1 ] || [ ! -f "$PREVIOUS" ]; then
    fail "no previous binary to roll back to - the box stays down until the build is fixed"
    exit 1
  fi
  step "Rollback"
  cp -f "$PREVIOUS" "$BINARY"
  if start_instance "$BINARY" && wait_for_deployment "$START_PID"; then
    ok "rolled back to the previous build (PID $START_PID) - the console is ready again"
    exit 1
  fi
  fail "the rollback did not become ready either - check logs/sovereign.log"
  exit 1
fi
NEW_PID="$START_PID"
ok "started (PID $NEW_PID)"


rollback() {
  step "Rollback"
  kill "$NEW_PID" 2>/dev/null || true
  for ((attempt = 0; attempt < 20; attempt++)); do
    kill -0 "$NEW_PID" 2>/dev/null || break
    sleep 0.5
  done
  kill -9 "$NEW_PID" 2>/dev/null || true
  cp -f "$PREVIOUS" "$BINARY"
  if start_instance "$BINARY" && wait_for_deployment "$START_PID"; then
    ok "rolled back to the previous build (PID $START_PID) - health, readiness and login are ok"
  else
    fail "the rollback did not become ready either ($PROBE_ERROR) - check logs/sovereign.log"
  fi
}

if ! wait_for_deployment "$NEW_PID"; then
  fail "the new instance did not pass health + ready + login within ${HEALTH_TIMEOUT}s: $PROBE_ERROR"
  [ -f logs/sovereign.log ] && tail -n 30 logs/sovereign.log
  if [ "$NO_ROLLBACK" -eq 1 ]; then exit 1; fi
  if [ ! -f "$PREVIOUS" ]; then
    fail "no previous binary to roll back to - the box stays down until the build is fixed"
    exit 1
  fi
  rollback
  exit 1
fi
ok "health ok"
ok "ready ok"
ok "console bundle served"

echo
printf '\033[32m==> Deployed (PID %s)\033[0m\n' "$NEW_PID"
echo "    console : $PROBE_BASE/  (bound to $BIND_HOST)"
echo "    health  : $PROBE_BASE/health"
echo "    ready   : $PROBE_BASE/ready"
echo "    logs    : logs/sovereign.log, logs/stdout.log, logs/stderr.log"
