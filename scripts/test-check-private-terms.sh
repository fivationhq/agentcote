#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
CHECK_SCRIPT="${SCRIPT_DIR}/check-private-terms.sh"

TMPDIR_ROOT="$(mktemp -d)"
trap 'rm -rf "$TMPDIR_ROOT"' EXIT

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

assert_contains() {
  local name="$1" needle="$2" haystack="$3"
  if [[ "$haystack" == *"$needle"* ]]; then
    PASS=$((PASS + 1))
    echo "PASS: $name"
  else
    FAIL=$((FAIL + 1))
    echo "FAIL: $name (expected output to contain '$needle', got: $haystack)" >&2
  fi
}

assert_not_contains() {
  local name="$1" needle="$2" haystack="$3"
  if [[ "$haystack" != *"$needle"* ]]; then
    PASS=$((PASS + 1))
    echo "PASS: $name"
  else
    FAIL=$((FAIL + 1))
    echo "FAIL: $name (expected output NOT to contain '$needle', got: $haystack)" >&2
  fi
}

# Setup term file with a term, blank line, and comment
TERMS_FILE="${TMPDIR_ROOT}/terms.txt"
printf 'AcmeSecretCorp\n\n# a comment\n' > "$TERMS_FILE"

# Setup temp git repo
REPO="${TMPDIR_ROOT}/repo"
mkdir -p "$REPO"
(
  cd "$REPO"
  git init -q -b main
  git config user.email "dev@example.com"
  git config user.name "Dev"
)

# Test 1: repo with file.txt containing acmesecretcorp -> exit 1, file.txt:1, no leaked term
printf 'hello acmesecretcorp world\n' > "${REPO}/file.txt"
(cd "$REPO" && git add file.txt)

set +e
OUT1="$(cd "$REPO" && env -u AGENT_HUB_PRIVATE_TERMS AGENTCOTE_PRIVATE_TERMS="$TERMS_FILE" bash "$CHECK_SCRIPT" 2>&1)"
RC1=$?
set -e

assert_eq "hit returns exit 1 (AGENTCOTE_PRIVATE_TERMS)" "1" "$RC1"
assert_contains "hit prints file.txt:1" "file.txt:1" "$OUT1"
assert_not_contains "hit redacts original term" "AcmeSecretCorp" "$OUT1"
assert_not_contains "hit redacts matched lowercase term" "acmesecretcorp" "$OUT1"

# Test 1b: legacy AGENT_HUB_PRIVATE_TERMS fallback also catches hit
set +e
OUT1B="$(cd "$REPO" && env -u AGENTCOTE_PRIVATE_TERMS AGENT_HUB_PRIVATE_TERMS="$TERMS_FILE" bash "$CHECK_SCRIPT" 2>&1)"
RC1B=$?
set -e

assert_eq "legacy AGENT_HUB_PRIVATE_TERMS fallback returns exit 1" "1" "$RC1B"
assert_contains "legacy fallback prints file.txt:1" "file.txt:1" "$OUT1B"

# Test 2: remove the word, stage it -> exit 0
printf 'hello acme world\n' > "${REPO}/file.txt"
(cd "$REPO" && git add file.txt)

set +e
OUT2="$(cd "$REPO" && env -u AGENT_HUB_PRIVATE_TERMS AGENTCOTE_PRIVATE_TERMS="$TERMS_FILE" bash "$CHECK_SCRIPT" 2>&1)"
RC2=$?
set -e

assert_eq "clean repo returns exit 0" "0" "$RC2"

# Test 3: missing term file locally (unset both env vars, empty HOME, unset CI) -> exit 2
EMPTY_HOME="${TMPDIR_ROOT}/empty-home"
mkdir -p "$EMPTY_HOME"

set +e
OUT3="$(cd "$REPO" && env -u AGENTCOTE_PRIVATE_TERMS -u AGENT_HUB_PRIVATE_TERMS -u CI HOME="$EMPTY_HOME" bash "$CHECK_SCRIPT" 2>&1)"
RC3=$?
set -e

assert_eq "missing term file locally returns exit 2" "2" "$RC3"

# Test 4: CI=true and missing term file -> exit 0 with loud warning on stderr
set +e
STDERR4="${TMPDIR_ROOT}/stderr4.txt"
OUT4="$(cd "$REPO" && env -u AGENTCOTE_PRIVATE_TERMS -u AGENT_HUB_PRIVATE_TERMS HOME="$EMPTY_HOME" CI=true bash "$CHECK_SCRIPT" 2>"$STDERR4")"
RC4=$?
ERR4="$(cat "$STDERR4")"
set -e

assert_eq "CI=true with missing term file returns exit 0" "0" "$RC4"
assert_contains "CI=true emits warning on stderr" "WARNING" "$ERR4"

echo "Summary: ${PASS} passed, ${FAIL} failed"
if [[ "$FAIL" -ne 0 ]]; then
  exit 1
fi
