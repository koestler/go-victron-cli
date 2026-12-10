package vebleapi

import (
	"encoding/binary"
	"strings"
)

// Packet is a single advertisement received from a device with the configured manufacturer id.
type Packet struct {
	rssi             int
	address          string
	name             string
	manufacturerData []byte
}

func (p Packet) RSSI() int {
	return p.rssi
}

func (p Packet) Address() string {
	return p.address
}

func (p Packet) Name() string {
	return p.name
}

// ManufacturerData returns the manufacturer specific data without the leading 2-byte company id.
func (p Packet) ManufacturerData() []byte {
	return p.manufacturerData
}

// matches returns true if filter equals the local name or the address of the packet.
// Addresses are compared case-insensitive and ignoring ':' and '-' separators.
func (p Packet) matches(filter string) bool {
	if filter == p.name {
		return true
	}
	addr := normalizeAddress(p.address)
	return addr != "" && addr == normalizeAddress(filter)
}

func normalizeAddress(s string) string {
	return strings.NewReplacer(":", "", "-", "").Replace(strings.ToLower(s))
}

// extractManufacturerData checks that raw starts with the given company id (little endian)
// and returns a copy of the remaining payload.
func extractManufacturerData(raw []byte, manufacturerId uint16) ([]byte, bool) {
	if len(raw) < 2 || binary.LittleEndian.Uint16(raw[0:2]) != manufacturerId {
		return nil, false
	}
	return append([]byte(nil), raw[2:]...), true
}
