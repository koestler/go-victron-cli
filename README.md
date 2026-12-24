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
go-victron-cli vedirect discovery
go-victron-cli vedirect --device /dev/ttyUSB0
go-victron-cli veble scan
go-victron-cli veble decode e675a31ea872=713f401f0b05beb18ec0937768162e4e
go-victron-cli veble decode --registers e675a31ea872=713f401f0b05beb18ec0937768162e4e
go-victron-cli veble decode --json e675a31ea872=713f401f0b05beb18ec0937768162e4e | jq .
```
`vedirect discovery` lists the connected VE.Direct to USB cables (Linux and macOS only)
and reports the product and firmware version of the device connected to each.

`veble decode` prints one line per received packet by default; `-r/--registers` prints each register value separately.
Both `veble scan` and `veble decode` print human-readable lines by default; with `-j/--json` stdout only contains one json
object per line (values that are not available are `null`) and all other messages go to stderr.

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

### Bluetooth on macOS
On macOS, BLE goes through CoreBluetooth, which differs from Linux in two ways:
- The real MAC addresses are not exposed. Devices are identified by a UUID chosen by the OS; use the one shown by `veble scan`.
- The OS deduplicates / filters advertisements before the tool sees them. Fewer duplicates are received and sometimes
  even a packet is missed compared to Linux, so the deduplication statistics (`receivedPrevious`) are not comparable.

## Development
```bash
go run . --help
go build ./...
go vet ./...
go test ./...
```

## License
MIT, see [LICENSE](LICENSE).
