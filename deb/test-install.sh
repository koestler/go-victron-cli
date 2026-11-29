#!/bin/bash
# Installs a .deb into an architecture-matched debian:trixie container and verifies the binary runs.
# Usage: deb/test-install.sh <path-to.deb>
set -euo pipefail

DEB="$(cd "$(dirname "${1:?usage: $0 <path-to.deb>}")" && pwd)/$(basename "$1")"

case "$DEB" in
*_amd64.deb) PLATFORM=linux/amd64 ;;
*_arm64.deb) PLATFORM=linux/arm64 ;;
*_armhf.deb) PLATFORM=linux/arm/v7 ;;
*) echo "unsupported Debian package architecture: $DEB" >&2; exit 1 ;;
esac

docker run --rm --platform="$PLATFORM" -v "$DEB:/opt/test.deb:ro" debian:trixie bash -euxc '
    dpkg -i /opt/test.deb
    go-victron-cli --help
    apt-get remove -y go-victron-cli
    ! test -e /usr/bin/go-victron-cli
'
