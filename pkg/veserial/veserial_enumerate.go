//go:build linux || (darwin && cgo)

package veserial

import (
	"fmt"
	"path/filepath"

	"github.com/koestler/go-victron/vedirect"
	"go.bug.st/serial/enumerator"
)

// List returns the device paths of all connected adapters.
// On linux, the stable /dev/serial/by-id symlink is preferred over /dev/ttyUSB*.
// The list is empty if there are none.
func List() ([]string, error) {
	ports, err := enumerator.GetDetailedPortsList()
	if err != nil {
		return nil, err
	}

	links, err := filepath.Glob("/dev/serial/by-id/*")
	if err != nil {
		return nil, err
	}

	// the enumerator reports the ids as upper case hex strings
	vendorId := fmt.Sprintf("%04X", vedirect.UsbCableVendorId)
	modelId := fmt.Sprintf("%04X", vedirect.UsbCableModelId)

	devices := []string{}
	for _, p := range ports {
		if p.VID != vendorId || p.PID != modelId {
			continue
		}

		if p.Manufacturer != vedirect.UsbCableManufacturer || p.Product != vedirect.UsbCableProduct {
			continue
		}

		devices = append(devices, stablePath(p.Name, links))
	}
	return devices, nil
}

// stablePath returns the first of the links pointing to device, or device itself if there is none.
func stablePath(device string, links []string) string {
	for _, link := range links {
		if target, err := filepath.EvalSymlinks(link); err == nil && target == device {
			return link
		}
	}
	return device
}
