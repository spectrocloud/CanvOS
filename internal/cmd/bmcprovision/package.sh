#!/usr/bin/env bash
# Build a shareable Linux binary bundle: binary, docs, and examples.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TOOL_DIR="$SCRIPT_DIR"
cd "$TOOL_DIR/../.."

GOOS="${GOOS:-linux}"
GOARCH="${GOARCH:-amd64}"
VERSION="${VERSION:-$(sed -n 's/^const version = "\(.*\)"$/\1/p' "$TOOL_DIR/main.go")}"
VERSION="${VERSION:-0.1.0}"

NAME="bmcprovision-${VERSION}-${GOOS}-${GOARCH}"
DIST="$TOOL_DIR/dist"
STAGE="$DIST/$NAME"

rm -rf "$STAGE"
mkdir -p "$STAGE/examples"

echo "building $NAME"
CGO_ENABLED=0 GOOS="$GOOS" GOARCH="$GOARCH" \
  go build -trimpath -ldflags "-s -w" -o "$STAGE/bmcprovision" ./cmd/bmcprovision

cp "$TOOL_DIR/README.md" "$TOOL_DIR/RUNBOOK.md" "$STAGE/"
cp "$TOOL_DIR/examples/hosts.csv" "$TOOL_DIR/examples/secrets.yaml" "$TOOL_DIR/examples/markers.yaml" "$STAGE/examples/"

TARBALL="$DIST/$NAME.tar.gz"
tar -C "$DIST" -czf "$TARBALL" "$NAME"

if command -v sha256sum >/dev/null 2>&1; then
  (cd "$DIST" && sha256sum "$NAME.tar.gz" > "$NAME.tar.gz.sha256")
else
  (cd "$DIST" && shasum -a 256 "$NAME.tar.gz" > "$NAME.tar.gz.sha256")
fi

echo
echo "bundle:  $TARBALL"
echo "checksum: $TARBALL.sha256"
echo "binary:  $(du -h "$STAGE/bmcprovision" | cut -f1) ($(wc -c < "$STAGE/bmcprovision" | tr -d ' ') bytes)"
echo "tarball: $(du -h "$TARBALL" | cut -f1)"
