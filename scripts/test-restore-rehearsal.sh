#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
REHEARSAL_SCRIPT="${SCRIPT_DIR}/restore-rehearsal.sh"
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

PASS=0
FAIL=0

assert_eq() {
  local name="$1" expected="$2" actual="$3"
  if [[ "$expected" == "$actual" ]]; then
    PASS=$((PASS + 1))
    echo "PASS: $name"
  else
    FAIL=$((FAIL + 1))
    echo "FAIL: $name (expected '$expected', got '$actual')" >&2
  fi
}

assert_ne() {
  local name="$1" unexpected="$2" actual="$3"
  if [[ "$unexpected" != "$actual" ]]; then
    PASS=$((PASS + 1))
    echo "PASS: $name"
  else
    FAIL=$((FAIL + 1))
    echo "FAIL: $name (did not expect '$unexpected')" >&2
  fi
}

if [[ ! -x "$BIN" ]]; then
  (cd "${REPO_ROOT}/server" && go build -o bin/pocketbase .)
fi

DATA_DIR="${TMPDIR_ROOT}/pb_data"
mkdir -p "$DATA_DIR"

PORT="$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1]); s.close()')"
BASE_URL="http://127.0.0.1:${PORT}"

"$BIN" superuser upsert "super@example.com" "superpass1234" \
  --dir "$DATA_DIR" \
  --migrationsDir "${REPO_ROOT}/server/pb_migrations" \
  --hooksDir "${REPO_ROOT}/server/pb_hooks" >/dev/null 2>&1

"$BIN" serve \
  --http "127.0.0.1:${PORT}" \
  --dir "$DATA_DIR" \
  --migrationsDir "${REPO_ROOT}/server/pb_migrations" \
  --hooksDir "${REPO_ROOT}/server/pb_hooks" \
  --publicDir "${REPO_ROOT}/server/pb_public" \
  --hooksWatch=false >"${TMPDIR_ROOT}/server.log" 2>&1 &
SERVER_PID=$!

# Wait for /api/health
READY=0
for _ in $(seq 1 60); do
  if curl --noproxy 127.0.0.1 -fsS "${BASE_URL}/api/health" >/dev/null 2>&1; then
    READY=1
    break
  fi
  sleep 0.1
done
if [[ "$READY" -ne 1 ]]; then
  echo "Server failed to start:" >&2
  cat "${TMPDIR_ROOT}/server.log" >&2
  exit 1
fi

TOKEN="$(curl --noproxy 127.0.0.1 -fsS -X POST "${BASE_URL}/api/collections/_superusers/auth-with-password" \
  -H "Content-Type: application/json" \
  -d '{"identity":"super@example.com","password":"superpass1234"}' \
  | python3 -c 'import json,sys; print(json.load(sys.stdin)["token"])')"

WS_ID="$(curl --noproxy 127.0.0.1 -fsS -X POST "${BASE_URL}/api/collections/workspaces/records" \
  -H "Authorization: ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{"name":"Acme","color":"#2563eb","status_interval_min":30}' \
  | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')"

curl --noproxy 127.0.0.1 -fsS -X POST "${BASE_URL}/api/collections/projects/records" \
  -H "Authorization: ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d "{\"workspace\":\"${WS_ID}\",\"key\":\"github.com/acme/demo-api\",\"title\":\"Demo API\",\"env\":\"dev\"}" >/dev/null

curl --noproxy 127.0.0.1 -fsS -X POST "${BASE_URL}/api/backups" \
  -H "Authorization: ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{"name":"rehearsal-test.zip"}' >/dev/null

BACKUP_ZIP="${DATA_DIR}/backups/rehearsal-test.zip"
if [[ ! -f "$BACKUP_ZIP" ]]; then
  echo "Backup zip not found at ${BACKUP_ZIP}" >&2
  exit 1
fi

# Test 1: valid backup zip -> exit 0
set +e
bash "$REHEARSAL_SCRIPT" "$BACKUP_ZIP"
RC_VALID=$?
set -e
assert_eq "valid backup passes restore rehearsal" "0" "$RC_VALID"

# Test 2: corrupted zip -> non-zero exit
CORRUPT_ZIP="${TMPDIR_ROOT}/corrupt.zip"
printf 'this is not a valid zip archive\n' > "$CORRUPT_ZIP"

set +e
bash "$REHEARSAL_SCRIPT" "$CORRUPT_ZIP" >/dev/null 2>&1
RC_CORRUPT=$?
set -e
assert_ne "corrupted backup fails restore rehearsal" "0" "$RC_CORRUPT"

echo "Summary: ${PASS} passed, ${FAIL} failed"
if [[ "$FAIL" -ne 0 ]]; then
  exit 1
fi
