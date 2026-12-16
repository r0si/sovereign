#!/usr/bin/env bash
# Unauthenticated + optional default-admin authenticated API smoke (Linux CI).
# Runs against the SECURE default: HTTPS with a self-signed cert (curl -k).
set -euo pipefail

BASE_URL="${BASE_URL:-https://127.0.0.1:8000}"
COOKIE_JAR="$(mktemp)"
trap 'rm -f "$COOKIE_JAR"' EXIT
CURL=(curl -sk)

echo "=== Sovereign CI API smoke ($BASE_URL) ==="

# health
health="$("${CURL[@]}" -f "$BASE_URL/health")"
echo "$health" | grep -q '"status"[[:space:]]*:[[:space:]]*"ok"' || {
  echo "FAIL health"
  exit 1
}
echo "PASS health"

# modules unauthenticated → 401
code="$("${CURL[@]}" -s -o /tmp/modules.body -w '%{http_code}' "$BASE_URL/api/modules")"
test "$code" = "401" || { echo "FAIL modules expected 401 got $code"; exit 1; }
grep -Eqi 'unauthorized|error|success' /tmp/modules.body || true
echo "PASS modules auth gate (401)"

# Retired HTML login page must be gone; the API login is the only entry point.
code="$("${CURL[@]}" -s -H "Accept: application/json" -o /tmp/login.json -w '%{http_code}' "$BASE_URL/login")"
test "$code" = "404" || { echo "FAIL retired GET /login HTTP $code (want JSON 404)"; exit 1; }
echo "PASS retired GET /login (JSON 404)"

# Authenticated path with the CI-injected first-boot admin password
SMOKE_ADMIN_PASSWORD="${SMOKE_ADMIN_PASSWORD:-}"
if [[ -z "$SMOKE_ADMIN_PASSWORD" ]]; then
  echo "FAIL: SMOKE_ADMIN_PASSWORD must be set (CI generates a strong one, config.example.yaml has no default)"
  exit 1
fi

login_code="$("${CURL[@]}" -s -o /tmp/login_post.body -w '%{http_code}' \
  -c "$COOKIE_JAR" -b "$COOKIE_JAR" \
  -X POST "$BASE_URL/api/login" \
  -H "Content-Type: application/x-www-form-urlencoded" \
  -H "Accept: application/json" \
  --data-urlencode "username=admin" --data-urlencode "password=$SMOKE_ADMIN_PASSWORD" \
  --max-redirs 0 || true)"

# A successful login is 200 with a JSON envelope and a session cookie.
has_session=0
if grep -q 'sovereign_session' "$COOKIE_JAR" 2>/dev/null; then
  has_session=1
fi

if [[ "$login_code" = "200" ]] && grep -q '"success"[[:space:]]*:[[:space:]]*true' /tmp/login_post.body && [[ "$has_session" -eq 1 ]]; then
  echo "PASS login (HTTP $login_code session=$has_session)"
else
  echo "FAIL login HTTP $login_code session=$has_session (expect admin / \$SMOKE_ADMIN_PASSWORD from auth.default_password on fresh DB)"
  cat /tmp/login_post.body 2>/dev/null || true
  tail -n 30 /tmp/sovereign-smoke.log 2>/dev/null || true
  exit 1
fi

CSRF="$(grep -E 'sovereign_csrf' "$COOKIE_JAR" | awk '{print $NF}' | tail -n1 || true)"
AUTH_H=(-b "$COOKIE_JAR" -H "Accept: application/json")
if [[ -n "${CSRF:-}" ]]; then
  AUTH_H+=(-H "X-CSRF-Token: $CSRF")
fi

for path in /api/agents /api/modules /api/listeners /api/v1/dashboard /api/v1/task-types /api/generate/profiles; do
  code="$("${CURL[@]}" -s -o /tmp/auth_body -w '%{http_code}' "${AUTH_H[@]}" "$BASE_URL$path")"
  if [[ "$code" == "200" ]]; then
    echo "PASS GET $path"
  else
    echo "FAIL GET $path HTTP $code"
    head -c 200 /tmp/auth_body || true
    exit 1
  fi
done

echo "=== All smoke checks passed ==="
