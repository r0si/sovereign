#!/usr/bin/env bash
# Smoke-test a packaged sovereign-server against a fresh SQLite database.
# Config is exercised by a real boot; /ready and /health are probed, and an
# authenticated API call proves login/session wiring.
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SERVER_BIN="${SERVER_BIN:-$ROOT_DIR/sovereign-server}"
case "$SERVER_BIN" in
  /*) ;;
  *) SERVER_BIN="$ROOT_DIR/$SERVER_BIN" ;;
esac
[ -x "$SERVER_BIN" ] || { echo "FAIL: SERVER_BIN '$SERVER_BIN' is not executable" >&2; exit 1; }

SMOKE_ROOT="$(mktemp -d)"
CONFIG="$SMOKE_ROOT/config.yaml"
LOG="$SMOKE_ROOT/server.log"
READY_BODY="$SMOKE_ROOT/ready.json"
COOKIE_JAR="$SMOKE_ROOT/cookies.txt"
LOGIN_BODY="$SMOKE_ROOT/retired-login.body"
API_BODY="$SMOKE_ROOT/api.json"
BASE_URL="https://127.0.0.1:8011"
READY_TIMEOUT="${READY_TIMEOUT_SECONDS:-60}"
SMOKE_ADMIN_PASSWORD="${SMOKE_ADMIN_PASSWORD:-}"
PID=""

fail() {
  echo "FAIL: $*" >&2
  if [ -f "$LOG" ]; then
    echo "--- package server log (tail) ---" >&2
    tail -n 100 "$LOG" >&2 || true
  fi
  exit 1
}

cleanup() {
  if [ -n "$PID" ]; then
    kill "$PID" 2>/dev/null || true
    wait "$PID" 2>/dev/null || true
  fi
  rm -rf "$SMOKE_ROOT"
}
trap cleanup EXIT

for tool in python3 openssl curl; do
  command -v "$tool" >/dev/null 2>&1 || fail "$tool is required"
done
if [ -z "$SMOKE_ADMIN_PASSWORD" ]; then
  SMOKE_ADMIN_PASSWORD="S1mokeC2-$(openssl rand -hex 16)-9z!Z"
fi

PASSWORD_YAML="${SMOKE_ADMIN_PASSWORD//\\/\\\\}"
PASSWORD_YAML="${PASSWORD_YAML//\"/\\\"}"
cat > "$CONFIG" <<EOF
server:
  host: 127.0.0.1
  port: 8011
  tls_enabled: true
  cert_file: "$SMOKE_ROOT/server.crt"
  key_file: "$SMOKE_ROOT/server.key"
  data_dir: "$SMOKE_ROOT/data"
database:
  driver: sqlite
  path: "$SMOKE_ROOT/data/db/sovereign.db"
auth:
  default_password: "$PASSWORD_YAML"
EOF

"$SERVER_BIN" -config "$CONFIG" >"$LOG" 2>&1 &
PID=$!
sleep 1
kill -0 "$PID" 2>/dev/null || fail "server rejected the config or exited during startup"

echo "package smoke: waiting for /ready (SQLite)"
ready=0
for _ in $(seq 1 "$READY_TIMEOUT"); do
  kill -0 "$PID" 2>/dev/null || fail "server exited before readiness"
  code="$(curl -skS --max-time 5 -o "$READY_BODY" -w '%{http_code}' "$BASE_URL/ready" || true)"
  if [ "$code" = "200" ]; then
    if python3 - "$READY_BODY" <<'PY'
import json
import sys

with open(sys.argv[1], encoding="utf-8") as source:
    payload = json.load(source)
checks = payload.get("checks", {})
assert payload.get("status") == "ok", payload
assert checks.get("database") == "connected", checks
PY
    then
      ready=1
      break
    fi
    echo "package smoke: /ready returned HTTP 200 with unexpected body:" >&2
    cat "$READY_BODY" >&2 || true
    fail "readiness evidence is incomplete"
  fi
  sleep 1
done
[ "$ready" -eq 1 ] || fail "/ready did not pass within ${READY_TIMEOUT}s"

health="$(curl -skfS --max-time 5 "$BASE_URL/health")" || fail "/health failed after readiness"
grep -Eq '"status"[[:space:]]*:[[:space:]]*"ok"' <<<"$health" || fail "/health did not report ok"

code="$(curl -skS --max-time 5 -H 'Accept: application/json' -o "$LOGIN_BODY" -w '%{http_code}' "$BASE_URL/login" || true)"
[ "$code" = "404" ] || fail "retired GET /login answered HTTP $code (want JSON 404)"
login_code="$(curl -skS --max-time 10 -o "$SMOKE_ROOT/login-response.txt" -w '%{http_code}' \
  -c "$COOKIE_JAR" -b "$COOKIE_JAR" -X POST "$BASE_URL/api/login" \
  -H "Content-Type: application/x-www-form-urlencoded" -H "Accept: application/json" \
  --data-urlencode "username=admin" --data-urlencode "password=$SMOKE_ADMIN_PASSWORD" || true)"
[ "$login_code" = "200" ] || { cat "$SMOKE_ROOT/login-response.txt" >&2 || true; fail "login returned HTTP $login_code"; }
grep -Eq '"success"[[:space:]]*:[[:space:]]*true' "$SMOKE_ROOT/login-response.txt" || fail "login did not return a success envelope"
grep -q 'sovereign_session' "$COOKIE_JAR" || fail "login did not issue a session cookie"

api_code="$(curl -skS --max-time 10 -o "$API_BODY" -w '%{http_code}' \
  -b "$COOKIE_JAR" -H 'Accept: application/json' "$BASE_URL/api/v1/dashboard")"
[ "$api_code" = "200" ] || { cat "$API_BODY" >&2 || true; fail "authenticated API returned HTTP $api_code"; }
grep -Eq '"success"[[:space:]]*:[[:space:]]*true' "$API_BODY" || fail "authenticated API did not return a success envelope"

echo "package smoke: ok (config, readiness, login and authenticated API)"
