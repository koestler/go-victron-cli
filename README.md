# go-victron-cli
[![Audit & Test](https://github.com/koestler/go-victron-cli/actions/workflows/audit.yml/badge.svg)](https://github.com/koestler/go-victron-cli/actions/workflows/audit.yml)

A simple command line tool to quickly test and play around with the
[go-victron](https://github.com/koestler/go-victron) library (VE.Direct and BLE).
It is only intended for debugging and experimenting, not for production use.

> **Looking for a full-fledged client?** A complete application with MQTT and HTTP interfaces
> is available at https://github.com/koestler/go-iotdevice.

## Install
```bash
go install github.com/koestler/go-victron-cli@latest
```
Pre-built binaries, Debian packages and a Docker image (`ghcr.io/koestler/go-victron-cli`)
are published by the CI.

## Usage
```bash
go-victron-cli --help
go-victron-cli vedirect --device /dev/ttyUSB0
```

## Development
```bash
go run . --help
go build ./...
go vet ./...
go test ./...
```

## License
MIT, see [LICENSE](LICENSE).
