#!/usr/bin/env bash
# Smoke-test a packaged sovereign-server against a fresh PostgreSQL database.
# Config is exercised by a real boot; readiness includes a verified restore
# checkpoint, and an authenticated API call proves login/session wiring.
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SERVER_BIN="${SERVER_BIN:-$ROOT_DIR/sovereign-server}"
case "$SERVER_BIN" in
  /*) ;;
  *) SERVER_BIN="$ROOT_DIR/$SERVER_BIN" ;;
esac
[ -x "$SERVER_BIN" ] || { echo "FAIL: SERVER_BIN '$SERVER_BIN' is not executable" >&2; exit 1; }

SOURCE_DSN="${TEST_POSTGRES_DSN:-postgres://sovereign:sovereign@127.0.0.1:5432/sovereign?sslmode=disable}"
# Keep the backup/restore client toolchain identical to the product image. The
# host-network wrappers also connect to the CI PostgreSQL service, while the
# smoke directory is mounted so pg_dump/pg_restore can exchange dump files.
POSTGRES_TOOLS_IMAGE="postgres:18-bookworm@sha256:e742a2668255221388004f3a42b6150a2103f5054ab3a4a93ae9e4f01e551c35"
SMOKE_ROOT="$(mktemp -d)"
TOOLS_DIR="$SMOKE_ROOT/tools"
CONFIG="$SMOKE_ROOT/config.yaml"
LOG="$SMOKE_ROOT/server.log"
READY_BODY="$SMOKE_ROOT/ready.json"
COOKIE_JAR="$SMOKE_ROOT/cookies.txt"
LOGIN_BODY="$SMOKE_ROOT/login.html"
API_BODY="$SMOKE_ROOT/api.json"
BASE_URL="https://127.0.0.1:8011"
READY_TIMEOUT="${READY_TIMEOUT_SECONDS:-180}"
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
  if [ -x "$TOOLS_DIR/dropdb" ] && [ -n "${DB_DATABASE:-}" ]; then
    "$TOOLS_DIR/dropdb" --if-exists --force --host "$DB_HOST" --port "$DB_PORT" \
      --username "$DB_USER" "$DB_DATABASE" >/dev/null 2>&1 || true
  fi
  rm -rf "$SMOKE_ROOT"
}
trap cleanup EXIT

for tool in docker python3 openssl curl; do
  command -v "$tool" >/dev/null 2>&1 || fail "$tool is required"
done
mkdir -p "$TOOLS_DIR"
if [ -z "$SMOKE_ADMIN_PASSWORD" ]; then
  SMOKE_ADMIN_PASSWORD="S1mokeC2-$(openssl rand -hex 16)-9z!Z"
fi

# Parse both URI and keyword DSNs without exposing shell metacharacters. The
# package test gets its own database so auth.default_password is exercised on
# first boot even when an earlier CI smoke populated the source database.
eval "$(python3 - "$SOURCE_DSN" <<'PY'
import shlex
import sys
import urllib.parse

dsn = sys.argv[1]
keyword_parts = None
if "://" in dsn:
    parsed = urllib.parse.urlsplit(dsn)
    if parsed.scheme not in ("postgres", "postgresql") or not parsed.username or not parsed.path.strip("/"):
        raise SystemExit("TEST_POSTGRES_DSN must be a PostgreSQL URI with user and database")
    params = urllib.parse.parse_qs(parsed.query)
    values = {
        "host": urllib.parse.unquote(parsed.hostname or "127.0.0.1"),
        "port": str(parsed.port or 5432),
        "user": urllib.parse.unquote(parsed.username),
        "password": urllib.parse.unquote(parsed.password or ""),
        "database": urllib.parse.unquote(parsed.path.strip("/")),
        "sslmode": params.get("sslmode", ["prefer"])[0],
    }
else:
    values = {"host": "127.0.0.1", "port": "5432", "sslmode": "prefer"}
    keyword_parts = shlex.split(dsn)
    for item in keyword_parts:
        key, separator, value = item.partition("=")
        if not separator:
            raise SystemExit("invalid keyword TEST_POSTGRES_DSN")
        values[key] = value
    if not values.get("database") and values.get("dbname"):
        values["database"] = values["dbname"]
    for required in ("user", "database"):
        if not values.get(required):
            raise SystemExit(f"TEST_POSTGRES_DSN must specify {required}")

values["database"] = "sovereign_pkg_smoke_%d_%d" % (__import__("time").time_ns(), __import__("os").getpid())
if keyword_parts is None:
    smoke_dsn = urllib.parse.urlunsplit((
        parsed.scheme,
        parsed.netloc,
        "/" + urllib.parse.quote(values["database"], safe=""),
        parsed.query,
        "",
    ))
else:
    replaced = []
    for item in keyword_parts:
        key, separator, value = item.partition("=")
        replaced.append(f"{key}={values['database']}" if key in ("dbname", "database") else item)
    smoke_dsn = shlex.join(replaced)

outputs = {
    "DB_HOST": values.get("host", "127.0.0.1"),
    "DB_PORT": values.get("port", "5432"),
    "DB_USER": values["user"],
    "DB_PASSWORD": values.get("password", ""),
    "DB_DATABASE": values["database"],
    "DB_SSLMODE": values.get("sslmode", "prefer"),
    "SMOKE_DSN": smoke_dsn,
}
for key, value in outputs.items():
    print(f"{key}={shlex.quote(value)}")
PY
)" || fail "could not parse TEST_POSTGRES_DSN"
export PGPASSWORD="$DB_PASSWORD"
export PGSSLMODE="$DB_SSLMODE"

for tool in pg_dump pg_restore createdb dropdb psql; do
  cat > "$TOOLS_DIR/$tool" <<EOF
#!/usr/bin/env bash
set -euo pipefail
exec docker run --rm --network host \\
  --entrypoint "/usr/lib/postgresql/18/bin/$tool" \\
  -e PGPASSWORD -e PGSSLMODE -e PGSSLROOTCERT -e PGSSLCERT -e PGSSLKEY -e PGCONNECT_TIMEOUT \\
  -v "$SMOKE_ROOT:$SMOKE_ROOT" \\
  "$POSTGRES_TOOLS_IMAGE" "\$@"
EOF
  chmod +x "$TOOLS_DIR/$tool"
  version="$("$TOOLS_DIR/$tool" --version)" || fail "$tool could not run from the pinned PostgreSQL 18 image"
  case "$version" in
    *"PostgreSQL) 18."*) ;;
    *) fail "$tool is not PostgreSQL 18: $version" ;;
  esac
done
export FORGEC2_PG_DUMP="$TOOLS_DIR/pg_dump"
export FORGEC2_PG_RESTORE="$TOOLS_DIR/pg_restore"
export FORGEC2_CREATEDB="$TOOLS_DIR/createdb"
export FORGEC2_DROPDB="$TOOLS_DIR/dropdb"
export FORGEC2_PSQL="$TOOLS_DIR/psql"

"$TOOLS_DIR/createdb" --host "$DB_HOST" --port "$DB_PORT" --username "$DB_USER" "$DB_DATABASE" \
  || fail "could not create disposable smoke database $DB_DATABASE"

# Only the database name changes; credentials and TLS options remain exactly as
# supplied by CI. Quote the resulting connection string as a YAML scalar.
SMOKE_DSN_YAML="${SMOKE_DSN//\\/\\\\}"
SMOKE_DSN_YAML="${SMOKE_DSN_YAML//\"/\\\"}"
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
  driver: postgres
  dsn: "$SMOKE_DSN_YAML"
auth:
  default_password: "$PASSWORD_YAML"
EOF

# A real launch is the config check: -version exits before config.Load and
# cannot validate this file. Startup failures are fatal and dump the response.
"$SERVER_BIN" -config "$CONFIG" >"$LOG" 2>&1 &
PID=$!
sleep 1
kill -0 "$PID" 2>/dev/null || fail "server rejected the config or exited during startup"

echo "package smoke: waiting for /ready and the first verified PostgreSQL restore checkpoint"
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
backup = checks.get("backup_restore", {})
assert payload.get("status") == "ok", payload
assert checks.get("database") == "connected", checks
assert backup.get("checkpoint_ready") is True, backup
assert isinstance(backup.get("restore_checkpoint"), dict), backup
PY
    then
      ready=1
      break
    fi
    echo "package smoke: /ready returned HTTP 200 without valid restore evidence:" >&2
    cat "$READY_BODY" >&2 || true
    fail "readiness evidence is incomplete"
  fi
  if [ "$code" != "000" ]; then
    echo "package smoke: /ready HTTP $code" >&2
    cat "$READY_BODY" >&2 || true
    echo >&2
  fi
  sleep 1
done
[ "$ready" -eq 1 ] || fail "/ready did not pass within ${READY_TIMEOUT}s"

health="$(curl -skfS --max-time 5 "$BASE_URL/health")" || fail "/health failed after readiness"
grep -Eq '"status"[[:space:]]*:[[:space:]]*"ok"' <<<"$health" || fail "/health did not report ok"

curl -skfS --max-time 5 -c "$COOKIE_JAR" -b "$COOKIE_JAR" -o "$LOGIN_BODY" "$BASE_URL/login" \
  || fail "could not load login page"
[ "$(wc -c < "$LOGIN_BODY")" -gt 100 ] || fail "login page is empty"
grep -qi '<html' "$LOGIN_BODY" || fail "login page is not the console bundle"
login_code="$(curl -skS --max-time 10 -o "$SMOKE_ROOT/login-response.txt" -w '%{http_code}' \
  -c "$COOKIE_JAR" -b "$COOKIE_JAR" -X POST "$BASE_URL/login" \
  -H "Content-Type: application/x-www-form-urlencoded" \
  --data-urlencode "username=admin" --data-urlencode "password=$SMOKE_ADMIN_PASSWORD")"
case "$login_code" in
  200|302) ;;
  *) cat "$SMOKE_ROOT/login-response.txt" >&2 || true; fail "login returned HTTP $login_code" ;;
esac
grep -q 'sovereign_session' "$COOKIE_JAR" || fail "login did not issue a session cookie"

api_code="$(curl -skS --max-time 10 -o "$API_BODY" -w '%{http_code}' \
  -b "$COOKIE_JAR" -H 'Accept: application/json' "$BASE_URL/api/v1/dashboard")"
[ "$api_code" = "200" ] || { cat "$API_BODY" >&2 || true; fail "authenticated API returned HTTP $api_code"; }
grep -Eq '"success"[[:space:]]*:[[:space:]]*true' "$API_BODY" || fail "authenticated API did not return a success envelope"

echo "package smoke: ok (config, readiness checkpoint, login and authenticated API)"