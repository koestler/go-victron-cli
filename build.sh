#!/bin/sh
# Builds the go-victron-cli binary into the current directory.
set -e
VERSION=$(git describe --always --tags)
BUILD_TIME=$(date -u +%Y-%m-%dT%H:%M:%SZ)
echo "version=$VERSION"

go build -trimpath -ldflags="-s -w -X main.buildVersion=$VERSION -X main.buildTime=$BUILD_TIME"
