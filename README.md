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
go-victron-cli veble scan
go-victron-cli veble decode e675a31ea872=713f401f0b05beb18ec0937768162e4e
```

### Bluetooth on Linux / Raspberry Pi OS
BLE is implemented using [go-ble/ble](https://github.com/go-ble/ble), which accesses `hci0` directly
via a raw HCI socket. This requires root or the corresponding capabilities, and `bluetoothd` cannot use
the adapter while the tool is running:
```bash
sudo setcap 'cap_net_raw,cap_net_admin+eip' "$(which go-victron-cli)"
```
If you get `operation not possible due to RF-kill`, the radio is blocked (default on a fresh Raspberry Pi OS):
```bash
sudo rfkill unblock bluetooth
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
