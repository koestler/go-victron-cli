#!/bin/sh
# Builds the go-victron-cli binary into the current directory.
set -e
VERSION=${VERSION:-$(git describe --always --tags 2>/dev/null || echo unknown)}
BUILD_TIME=$(date -u +%Y-%m-%dT%H:%M:%SZ)
echo "version=$VERSION"

go build -trimpath -ldflags="-s -w -X main.buildVersion=$VERSION -X main.buildTime=$BUILD_TIME"
