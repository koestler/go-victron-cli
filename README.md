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

# VE.Direct
go-victron-cli vedirect discover
go-victron-cli vedirect fetchall /dev/ttyUSB0
go-victron-cli vedirect stream /dev/ttyUSB0

# Bluetooth
go-victron-cli veble discover
go-victron-cli veble fetchall e675a31ea872=713f401f0b05beb18ec0937768162e4e
go-victron-cli veble stream e675a31ea872=713f401f0b05beb18ec0937768162e4e
go-victron-cli veble decode e675a31ea872=713f401f0b05beb18ec0937768162e4e

# only some registers, as json
go-victron-cli vedirect stream --json --register PanelPower,BatteryVoltage /dev/ttyUSB0 | jq .
```

The subcommands are the same for both transports:

| Command | `vedirect` | `veble` |
|---|---|---|
| `discover` | list the VE.Direct to USB cables with the product and firmware version of the connected device (Linux and macOS only) | list the Victron devices in range and their models until Ctrl-C |
| `fetchall` | fetch all registers once | wait for one packet and show its registers |
| `stream` | poll all registers until Ctrl-C | show the registers of every received packet until Ctrl-C; supports multiple devices |
| `decode` | | show every received packet as a whole; supports multiple devices |

`veble` devices are given as `ADDRESS=KEY`; both are shown in the Victron Energy App. `veble discover` needs no key.

- `-r/--register NAME` limits `fetchall` and `stream` to the given registers. It can be repeated or comma separated;
  unknown names are ignored.
- `-j/--json` prints one json object per line. Values that are not available are `null`.
- `-v/--verbose` enables the debug log.

Data is written to stdout, all other messages to stderr. The exit code is `0` on success or after Ctrl-C and `2` on
errors, including an aborted `fetchall`. See `--help` of each command for all flags.

`fetchall` and `stream` print the same json format for both transports:
```json
{"Time":"2026-12-28T14:00:00Z","Device":"/dev/ttyUSB0","Name":"BatteryVoltage","Value":13.5,"Unit":"V"}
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

### Bluetooth on macOS
On macOS, BLE goes through CoreBluetooth, which differs from Linux in two ways:
- The real MAC addresses are not exposed. Devices are identified by a UUID chosen by the OS; use the one shown by `veble discover`.
- The OS deduplicates / filters advertisements before the tool sees them. Fewer duplicates are received and sometimes
  even a packet is missed compared to Linux, so the deduplication statistics (`receivedPrevious` of `veble decode`) are not comparable.

## Development
```bash
go run . --help
go build ./...
go vet ./...
go test ./...
```

## License
MIT, see [LICENSE](LICENSE).
