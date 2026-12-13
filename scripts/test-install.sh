#!/usr/bin/env bash
set -euo pipefail

export NO_PROXY="127.0.0.1,localhost"
export no_proxy="127.0.0.1,localhost"

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
TMP_DIR="$(mktemp -d)"
SERVER_PID=""

cleanup() {
  if [ -n "$SERVER_PID" ]; then
    kill "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
  fi
  rm -rf "$TMP_DIR"
}
trap cleanup EXIT

GOOS="$(cd "$REPO_ROOT/cli" && go env GOOS)"
GOARCH="$(cd "$REPO_ROOT/cli" && go env GOARCH)"
VERSION="v0.0.1-test"
BIN_NAME="hub-${GOOS}-${GOARCH}"
RELEASE_DIR="$TMP_DIR/releases"
VER_DIR="$RELEASE_DIR/$VERSION"
mkdir -p "$VER_DIR"

echo "Building test binary $BIN_NAME ($VERSION)..."
(
  cd "$REPO_ROOT/cli"
  CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.Version=${VERSION}" -o "$VER_DIR/$BIN_NAME" ./cmd/hub
)

if command -v shasum >/dev/null 2>&1; then
  (cd "$VER_DIR" && shasum -a 256 "$BIN_NAME" > SHA256SUMS)
else
  (cd "$VER_DIR" && sha256sum "$BIN_NAME" > SHA256SUMS)
fi

PORT="$(python3 -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1]); s.close()')"
python3 -m http.server "$PORT" --bind 127.0.0.1 --directory "$RELEASE_DIR" >/dev/null 2>&1 &
SERVER_PID=$!

# Wait for HTTP server to come up.
for _ in $(seq 1 30); do
  if curl -fsS "http://127.0.0.1:${PORT}/${VERSION}/SHA256SUMS" >/dev/null 2>&1; then
    break
  fi
  sleep 0.1
done

BASE_URL="http://127.0.0.1:${PORT}"

# Case 1: valid checksum installs and runs `hub --version`.
PREFIX1="$TMP_DIR/prefix1"
HUB_RELEASE_BASE="$BASE_URL" sh "$REPO_ROOT/install.sh" --version "$VERSION" --prefix "$PREFIX1"

if [ ! -x "$PREFIX1/hub" ]; then
  echo "FAIL: expected executable at $PREFIX1/hub" >&2
  exit 1
fi
GOT_VERSION="$("$PREFIX1/hub" --version)"
if [ "$GOT_VERSION" != "$VERSION" ]; then
  echo "FAIL: hub --version = '$GOT_VERSION', want '$VERSION'" >&2
  exit 1
fi
echo "PASS: valid checksum installed hub ($GOT_VERSION)"

# Case 2: tampered binary must fail and install nothing.
printf 'X' >> "$VER_DIR/$BIN_NAME"
PREFIX2="$TMP_DIR/prefix2"
if HUB_RELEASE_BASE="$BASE_URL" sh "$REPO_ROOT/install.sh" --version "$VERSION" --prefix "$PREFIX2" >/dev/null 2>&1; then
  echo "FAIL: tampered binary should have exited non-zero" >&2
  exit 1
fi
if [ -e "$PREFIX2/hub" ]; then
  echo "FAIL: tampered binary should not have been installed at $PREFIX2/hub" >&2
  exit 1
fi
echo "PASS: tampered binary rejected with nothing installed"
