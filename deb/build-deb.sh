#!/bin/bash
# Builds a .deb package.
# Usage: deb/build-deb.sh <amd64|arm64|armhf> [version]
# Requires: go, nfpm
set -euo pipefail

ARCH="${1:?usage: $0 <amd64|arm64|armhf> [version]}"
cd "$(dirname "$0")/.."
VERSION="${2:-$(deb/version.sh)}"

case "$ARCH" in
amd64) GOARCH=amd64; GOARM="" ;;
arm64) GOARCH=arm64; GOARM="" ;;
armhf) GOARCH=arm; GOARM=7 ;;
*) echo "unsupported arch: $ARCH" >&2; exit 1 ;;
esac

echo "building go-victron-cli $VERSION for $ARCH"

mkdir -p "dist/$ARCH"
CGO_ENABLED=0 GOOS=linux GOARCH="$GOARCH" GOARM="$GOARM" go build -trimpath \
    -ldflags="-s -w -X main.buildVersion=$VERSION -X main.buildTime=$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
    -o "dist/$ARCH/go-victron-cli"

# Debian expects a compressed changelog (-n: reproducible, no timestamp)
gzip -9n -c CHANGELOG.md > dist/changelog.gz

export ARCH VERSION
nfpm package -f deb/nfpm.yaml -p deb \
    -t "dist/go-victron-cli_${VERSION}_${ARCH}.deb"
ls -l "dist/go-victron-cli_${VERSION}_${ARCH}.deb"
