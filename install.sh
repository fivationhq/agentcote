#!/bin/sh
set -eu

VERSION="latest"
PREFIX="${HOME}/.local/bin"
REPO="${COTE_REPO:-${HUB_REPO:-farhad-abtahi/agentcote}}"
RELEASE_BASE="${COTE_RELEASE_BASE:-${HUB_RELEASE_BASE:-}}"

usage() {
  cat <<EOF
Usage: install.sh [--version vX.Y.Z] [--prefix ~/.local/bin]

Environment overrides:
  COTE_RELEASE_BASE  Override release base URL (used for local testing)
  COTE_REPO          GitHub owner/repo (default: farhad-abtahi/agentcote)
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --version)
      [ $# -ge 2 ] || { echo "error: --version requires a value" >&2; exit 2; }
      VERSION="$2"
      shift 2
      ;;
    --prefix)
      [ $# -ge 2 ] || { echo "error: --prefix requires a value" >&2; exit 2; }
      PREFIX="$2"
      shift 2
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "error: unknown argument: $1" >&2
      usage >&2
      exit 2
      ;;
  esac
done

OS_RAW="$(uname -s)"
case "$OS_RAW" in
  Darwin) OS="darwin" ;;
  Linux)  OS="linux" ;;
  *)
    echo "error: unsupported OS: $OS_RAW" >&2
    exit 1
    ;;
esac

ARCH_RAW="$(uname -m)"
case "$ARCH_RAW" in
  arm64|aarch64) ARCH="arm64" ;;
  x86_64|amd64)  ARCH="amd64" ;;
  *)
    echo "error: unsupported architecture: $ARCH_RAW" >&2
    exit 1
    ;;
esac

ARCHIVE_NAME="cote_${OS}_${ARCH}.tar.gz"

if [ -n "$RELEASE_BASE" ]; then
  BASE="${RELEASE_BASE%/}/${VERSION}"
else
  if [ "$VERSION" = "latest" ]; then
    BASE="https://github.com/${REPO}/releases/latest/download"
  else
    BASE="https://github.com/${REPO}/releases/download/${VERSION}"
  fi
fi

TMP_DIR="$(mktemp -d)"
cleanup() {
  rm -rf "$TMP_DIR"
}
trap cleanup EXIT INT TERM

download() {
  url="$1"
  dest="$2"
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL "$url" -o "$dest"
  elif command -v wget >/dev/null 2>&1; then
    wget -qO "$dest" "$url"
  else
    echo "error: curl or wget is required" >&2
    exit 1
  fi
}

sha256_file() {
  file="$1"
  if command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$file" | awk '{print $1}'
  elif command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$file" | awk '{print $1}'
  else
    echo "error: shasum or sha256sum is required" >&2
    exit 1
  fi
}

download "${BASE}/${ARCHIVE_NAME}" "${TMP_DIR}/${ARCHIVE_NAME}"
download "${BASE}/SHA256SUMS" "${TMP_DIR}/SHA256SUMS"

EXPECTED="$(awk -v name="$ARCHIVE_NAME" '($2 == name || $2 == ("*" name)) { print $1; exit }' "${TMP_DIR}/SHA256SUMS")"
if [ -z "$EXPECTED" ]; then
  echo "error: checksum entry for ${ARCHIVE_NAME} not found in SHA256SUMS" >&2
  exit 1
fi

ACTUAL="$(sha256_file "${TMP_DIR}/${ARCHIVE_NAME}")"
if [ "$ACTUAL" != "$EXPECTED" ]; then
  echo "error: checksum mismatch for ${ARCHIVE_NAME} (expected ${EXPECTED}, got ${ACTUAL})" >&2
  exit 1
fi

EXTRACT_DIR="${TMP_DIR}/extract"
mkdir -p "$EXTRACT_DIR"
tar -xzf "${TMP_DIR}/${ARCHIVE_NAME}" -C "$EXTRACT_DIR"

if [ ! -f "${EXTRACT_DIR}/cote" ]; then
  echo "error: cote binary not found inside ${ARCHIVE_NAME}" >&2
  exit 1
fi

mkdir -p "$PREFIX"
STAGE_TARGET="${PREFIX}/.cote.tmp.$$"
cp "${EXTRACT_DIR}/cote" "$STAGE_TARGET"
chmod 0755 "$STAGE_TARGET"
mv "$STAGE_TARGET" "${PREFIX}/cote"

echo "Installed cote (${VERSION}, ${OS}/${ARCH}) to ${PREFIX}/cote"
case ":${PATH}:" in
  *":${PREFIX}:"*) ;;
  *) echo "Note: ${PREFIX} is not in your PATH. Add it with: export PATH=\"${PREFIX}:\$PATH\"" ;;
esac
