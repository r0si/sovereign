#!/bin/bash
# Exercise the real encrypted PostgreSQL backup and scratch-restore product path.
# The test migrates and seeds an isolated database, creates an authenticated
# .fbk plus sidecar, restores it through BackupManager, and rejects tampered
# metadata, corrupted ciphertext, and empty dumps.
#
# Requires Linux/macOS with Docker, Go 1.26.12, and permission to publish a
# local PostgreSQL port. PostgreSQL server and client tools are pinned to the
# same PostgreSQL 18 image. No host PostgreSQL client installation is needed.
#
#   bash scripts/ci-pg-restore-drill.sh
#
# Optional environment:
#   BACKUP_DRILL_ARTIFACT_DIR  preserve the .fbk, sidecar, and JSON report
#   BACKUP_DRILL_KEY           64-character hex backup key (random by default)
#   PG_DRILL_DB                disposable source database name
#   PG_DRILL_CONTAINER         container name (must not already exist)
set -euo pipefail

PG_IMAGE="postgres:18-bookworm@sha256:e742a2668255221388004f3a42b6150a2103f5054ab3a4a93ae9e4f01e551c35"
PG_ROLE="sovereign"
PG_PASSWORD="sovereign"
SOURCE_DB="${PG_DRILL_DB:-sovereign_drill_source}"
CONTAINER="${PG_DRILL_CONTAINER:-sovereign-pg-drill-$$}"
DRILL_ROOT="$(mktemp -d "${TMPDIR:-/tmp}/forgec2-pg-drill.XXXXXX")"
ARTIFACT_DIR="${BACKUP_DRILL_ARTIFACT_DIR:-$DRILL_ROOT/artifacts}"
TOOL_DIR="$DRILL_ROOT/tools"
STARTED=0

if ! [[ "$SOURCE_DB" =~ ^[A-Za-z_][A-Za-z0-9_]*$ ]]; then
  echo "PG_DRILL_DB must be a simple PostgreSQL identifier" >&2
  rm -rf "$DRILL_ROOT"
  exit 2
fi
if docker container inspect "$CONTAINER" >/dev/null 2>&1; then
  echo "drill container already exists: $CONTAINER" >&2
  rm -rf "$DRILL_ROOT"
  exit 2
fi

cleanup() {
  status=$?
  trap - EXIT
  if [ "$status" -ne 0 ]; then
    echo "PostgreSQL product backup drill: FAIL" >&2
    if [ "$STARTED" -eq 1 ]; then
      docker logs "$CONTAINER" 2>&1 | tail -n 100 || true
    fi
  fi
  if [ "$STARTED" -eq 1 ]; then
    docker rm -f "$CONTAINER" >/dev/null 2>&1 || true
  fi
  if [ "$ARTIFACT_DIR" = "$DRILL_ROOT/artifacts" ]; then
    rm -rf "$DRILL_ROOT"
  else
    rm -rf "$TOOL_DIR" "$DRILL_ROOT/tmp"
    rmdir "$DRILL_ROOT" 2>/dev/null || true
  fi
  exit "$status"
}
trap cleanup EXIT

mkdir -p "$TOOL_DIR" "$ARTIFACT_DIR" "$DRILL_ROOT/tmp"

# BackupManager executes client tools on the host. This fixed proxy runs the
# pinned PostgreSQL 18 binaries in the drill container. The temporary root is
# bind-mounted at the identical path so pg_dump --file and pg_restore input
# paths work without copying plaintext dumps around. Connection arguments are
# redirected from the host-published port to PostgreSQL's container port.
cat > "$TOOL_DIR/pg-tool-proxy" <<'PROXY'
#!/bin/bash
set -euo pipefail
tool="$(basename "$0")"
case "$tool" in
  pg_dump|pg_restore|createdb|dropdb|psql) ;;
  *) echo "unsupported PostgreSQL drill tool: $tool" >&2; exit 2 ;;
esac
container="${FORGEC2_DRILL_PG_CONTAINER:?FORGEC2_DRILL_PG_CONTAINER is required}"
args=("$@")
for ((i=0; i<${#args[@]}; i++)); do
  case "${args[$i]}" in
    --host|-h)
      if ((i + 1 < ${#args[@]})); then args[$((i + 1))]="127.0.0.1"; fi
      ;;
    --port|-p)
      if ((i + 1 < ${#args[@]})); then args[$((i + 1))]="5432"; fi
      ;;
  esac
done
env_args=()
for name in PGPASSWORD PGSSLMODE PGSSLROOTCERT PGSSLCERT PGSSLKEY PGCONNECT_TIMEOUT; do
  if [[ -v "$name" ]]; then env_args+=("-e" "$name=${!name}"); fi
done
exec docker exec "${env_args[@]}" "$container" "/usr/lib/postgresql/18/bin/$tool" "${args[@]}"
PROXY
chmod 0700 "$TOOL_DIR/pg-tool-proxy"
for tool in pg_dump pg_restore createdb dropdb psql; do
  ln -s pg-tool-proxy "$TOOL_DIR/$tool"
done

echo "starting pinned PostgreSQL 18 drill container: $CONTAINER"
STARTED=1
docker run -d --name "$CONTAINER" \
  -e POSTGRES_USER="$PG_ROLE" \
  -e POSTGRES_PASSWORD="$PG_PASSWORD" \
  -e POSTGRES_DB="$PG_ROLE" \
  -p 127.0.0.1::5432 \
  -v "$DRILL_ROOT:$DRILL_ROOT" \
  "$PG_IMAGE" >/dev/null

# Two consecutive successes avoid the init server's brief ready window.
ready=0
for ((attempt=0; attempt<90; attempt++)); do
  if docker exec "$CONTAINER" pg_isready -U "$PG_ROLE" -d "$PG_ROLE" >/dev/null 2>&1; then
    ready=$((ready + 1))
    if [ "$ready" -ge 2 ]; then break; fi
  else
    ready=0
  fi
  sleep 1
done
if [ "$ready" -lt 2 ]; then
  echo "PostgreSQL did not become ready" >&2
  exit 1
fi

docker exec "$CONTAINER" createdb -U "$PG_ROLE" "$SOURCE_DB"
# dbtest.Open allocates an isolated schema. The drill promotes that migrated
# schema to public because the product verifier intentionally audits public.
# This is safe only in the fresh disposable database created above.
docker exec "$CONTAINER" psql -v ON_ERROR_STOP=1 -U "$PG_ROLE" -d "$SOURCE_DB" \
  -c 'DROP SCHEMA IF EXISTS public CASCADE' >/dev/null

published="$(docker port "$CONTAINER" 5432/tcp | head -n 1)"
host_port="${published##*:}"
if ! [[ "$host_port" =~ ^[0-9]+$ ]]; then
  echo "could not determine published PostgreSQL port: $published" >&2
  exit 1
fi
DSN="postgres://$PG_ROLE:$PG_PASSWORD@127.0.0.1:$host_port/$SOURCE_DB?sslmode=disable"
BACKUP_KEY="${BACKUP_DRILL_KEY:-$(openssl rand -hex 32)}"
if ! [[ "$BACKUP_KEY" =~ ^[0-9a-fA-F]{64}$ ]]; then
  echo "BACKUP_DRILL_KEY must be exactly 64 hexadecimal characters" >&2
  exit 2
fi

export TEST_POSTGRES_DSN="$DSN"
export PG_DRILL_DB="$SOURCE_DB"
export FORGEC2_BACKUP_DRILL_DISPOSABLE=1
export FORGEC2_BACKUP_DRILL_KEY="$BACKUP_KEY"
export FORGEC2_BACKUP_DRILL_ARTIFACT_DIR="$ARTIFACT_DIR"
export FORGEC2_DRILL_PG_CONTAINER="$CONTAINER"
export FORGEC2_PG_DUMP="$TOOL_DIR/pg_dump"
export FORGEC2_PG_RESTORE="$TOOL_DIR/pg_restore"
export FORGEC2_CREATEDB="$TOOL_DIR/createdb"
export FORGEC2_DROPDB="$TOOL_DIR/dropdb"
export FORGEC2_PSQL="$TOOL_DIR/psql"

export TMPDIR="$DRILL_ROOT/tmp"
echo "drill source DSN database: $SOURCE_DB"
echo "running product encrypted backup/restore regression"
go test ./internal/server -run '^TestPostgresProductBackupRestoreDrill$' -count=1 -timeout 15m -v

echo "product backup artifacts: $ARTIFACT_DIR"
cat "$ARTIFACT_DIR/drill-report.json"
echo "PostgreSQL product backup drill: PASS"
