#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR/../.."

GOOS="${GOOS:-linux}"
GOARCH="${GOARCH:-amd64}"
OUT="$SCRIPT_DIR/bin/bmcprovision-${GOOS}-${GOARCH}"
mkdir -p "$SCRIPT_DIR/bin"

CGO_ENABLED=0 GOOS="$GOOS" GOARCH="$GOARCH" \
  go build -trimpath -ldflags "-s -w" -o "$OUT" ./cmd/bmcprovision

echo "built $OUT"
