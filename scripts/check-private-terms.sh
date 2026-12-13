#!/usr/bin/env bash
set -euo pipefail

HISTORY_MODE=0
PATHS=()

for arg in "$@"; do
  case "$arg" in
    --history)
      HISTORY_MODE=1
      ;;
    *)
      PATHS+=("$arg")
      ;;
  esac
done

if [[ -n "${AGENTCOTE_PRIVATE_TERMS:-}" ]]; then
  TERMS_FILE="$AGENTCOTE_PRIVATE_TERMS"
elif [[ -n "${AGENT_HUB_PRIVATE_TERMS:-}" ]]; then
  TERMS_FILE="$AGENT_HUB_PRIVATE_TERMS"
elif [[ -f "${HOME}/.config/agentcote/private-terms.txt" ]]; then
  TERMS_FILE="${HOME}/.config/agentcote/private-terms.txt"
else
  TERMS_FILE="${HOME}/.config/agent-hub/private-terms.txt"
fi

if [[ ! -f "$TERMS_FILE" ]]; then
  if [[ "${CI:-}" == "true" ]]; then
    echo "WARNING: Private terms file not found (${TERMS_FILE}); skipping private-terms check in CI." >&2
    exit 0
  fi
  echo "ERROR: Private terms file not found. Set AGENTCOTE_PRIVATE_TERMS (or AGENT_HUB_PRIVATE_TERMS) or create ~/.config/agentcote/private-terms.txt" >&2
  exit 2
fi

CLEAN_TERMS="$(mktemp)"
HITS_FILE="$(mktemp)"
trap 'rm -f "$CLEAN_TERMS" "$HITS_FILE"' EXIT

# Strip CR, blank lines, and comment lines starting with #
tr -d '\r' < "$TERMS_FILE" | sed -e '/^[[:space:]]*$/d' -e '/^[[:space:]]*#/d' > "$CLEAN_TERMS"

if [[ ! -s "$CLEAN_TERMS" ]]; then
  if [[ "${CI:-}" == "true" ]]; then
    echo "WARNING: Private terms file is empty; skipping private-terms check in CI." >&2
    exit 0
  fi
  exit 0
fi

scan_file() {
  local f="$1"
  [[ -f "$f" && ! -L "$f" ]] || return 0
  local lines
  lines="$(grep -n -I -i -F -f "$CLEAN_TERMS" -- "$f" 2>/dev/null | cut -d: -f1 || true)"
  if [[ -n "$lines" ]]; then
    while IFS= read -r ln; do
      [[ -n "$ln" ]] && printf '%s:%s\n' "$f" "$ln" >> "$HITS_FILE"
    done <<< "$lines"
  fi
}

scan_staged() {
  local f lines
  while IFS= read -r -d '' f; do
    [[ -n "$f" ]] || continue
    lines="$(git show ":$f" 2>/dev/null | grep -n -I -i -F -f "$CLEAN_TERMS" 2>/dev/null | cut -d: -f1 || true)"
    if [[ -n "$lines" ]]; then
      while IFS= read -r ln; do
        [[ -n "$ln" ]] && printf '%s:%s\n' "$f" "$ln" >> "$HITS_FILE"
      done <<< "$lines"
    fi
  done < <(git diff --cached --name-only --diff-filter=ACMR -z 2>/dev/null || true)
}

if [[ "$HISTORY_MODE" -eq 1 ]]; then
  while IFS= read -r rev; do
    [[ -n "$rev" ]] || continue
    git grep -n -I -i -F -f "$CLEAN_TERMS" "$rev" 2>/dev/null | cut -d: -f1,2,3 >> "$HITS_FILE" || true
  done < <(git rev-list --all 2>/dev/null || true)
elif [[ "${#PATHS[@]}" -gt 0 ]]; then
  for p in "${PATHS[@]}"; do
    if [[ -d "$p" ]]; then
      while IFS= read -r -d '' f; do
        scan_file "$f"
      done < <(find "$p" -type f -print0)
    else
      scan_file "$p"
    fi
  done
else
  # Scan tracked existing files
  while IFS= read -r -d '' f; do
    [[ -n "$f" ]] || continue
    scan_file "$f"
  done < <(git ls-files -z 2>/dev/null || true)

  # Scan staged content (handles modified/new files in index)
  scan_staged
fi

if [[ -s "$HITS_FILE" ]]; then
  sort -u "$HITS_FILE"
  echo "ERROR: Private term(s) matched at the locations above (terms redacted)." >&2
  exit 1
fi

exit 0
