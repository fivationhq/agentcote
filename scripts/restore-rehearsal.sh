#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 1 ]]; then
  echo "Usage: $0 <backup.zip>" >&2
  exit 2
fi

BACKUP_ZIP="$1"
if [[ ! -f "$BACKUP_ZIP" ]]; then
  echo "ERROR: backup file not found: ${BACKUP_ZIP}" >&2
  exit 1
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
BIN="${REPO_ROOT}/server/bin/pocketbase"

TMPDIR_ROOT="$(mktemp -d)"
SERVER_PID=""
cleanup() {
  if [[ -n "$SERVER_PID" ]]; then
    kill "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
  fi
  rm -rf "$TMPDIR_ROOT"
}
trap cleanup EXIT

RESTORE_DIR="${TMPDIR_ROOT}/pb_data"
mkdir -p "$RESTORE_DIR"

# 1. Unzip backup (fails non-zero on corrupted archive)
unzip -q "$BACKUP_ZIP" -d "$RESTORE_DIR"

if [[ ! -f "${RESTORE_DIR}/data.db" ]]; then
  echo "ERROR: restored archive does not contain data.db" >&2
  exit 1
fi

# 2. Ensure pinned PocketBase binary exists
if [[ ! -x "$BIN" ]]; then
  (cd "${REPO_ROOT}/server" && go build -o bin/pocketbase .)
fi

# 3. Upsert temporary rehearsal superuser on the temp restored DB
TEMP_EMAIL="rehearsal@example.com"
TEMP_PASS="RehearsalPass1234!"
"$BIN" superuser upsert "$TEMP_EMAIL" "$TEMP_PASS" \
  --dir "$RESTORE_DIR" \
  --migrationsDir "${REPO_ROOT}/server/pb_migrations" \
  --hooksDir "${REPO_ROOT}/server/pb_hooks" >/dev/null 2>&1

# 4. Start temp PocketBase instance on a free loopback port
PORT="$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1]); s.close()')"
BASE_URL="http://127.0.0.1:${PORT}"

"$BIN" serve \
  --http "127.0.0.1:${PORT}" \
  --dir "$RESTORE_DIR" \
  --migrationsDir "${REPO_ROOT}/server/pb_migrations" \
  --hooksDir "${REPO_ROOT}/server/pb_hooks" \
  --publicDir "${REPO_ROOT}/server/pb_public" \
  --hooksWatch=false >"${TMPDIR_ROOT}/rehearsal.log" 2>&1 &
SERVER_PID=$!

# 5. Verify /api/health returns 200
READY=0
for _ in $(seq 1 60); do
  if curl --noproxy 127.0.0.1 -fsS "${BASE_URL}/api/health" >/dev/null 2>&1; then
    READY=1
    break
  fi
  sleep 0.1
done
if [[ "$READY" -ne 1 ]]; then
  echo "ERROR: restored PocketBase instance failed /api/health" >&2
  cat "${TMPDIR_ROOT}/rehearsal.log" >&2
  exit 1
fi

# 6. Authenticate as superuser and verify projects count > 0
TOKEN="$(curl --noproxy 127.0.0.1 -fsS -X POST "${BASE_URL}/api/collections/_superusers/auth-with-password" \
  -H "Content-Type: application/json" \
  -d "{\"identity\":\"${TEMP_EMAIL}\",\"password\":\"${TEMP_PASS}\"}" \
  | python3 -c 'import json,sys; print(json.load(sys.stdin)["token"])')"

TOTAL="$(curl --noproxy 127.0.0.1 -fsS "${BASE_URL}/api/collections/projects/records?perPage=1" \
  -H "Authorization: ${TOKEN}" \
  | python3 -c 'import json,sys; print(json.load(sys.stdin).get("totalItems", 0))')"

if [[ "$TOTAL" -le 0 ]]; then
  echo "ERROR: restored backup has 0 projects (expected > 0)" >&2
  exit 1
fi

echo "OK: AgentCote restore rehearsal succeeded (${TOTAL} project(s) verified, /api/health 200)"
exit 0
