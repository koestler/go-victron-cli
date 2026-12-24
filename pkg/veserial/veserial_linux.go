package veserial

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/koestler/go-victron/vedirect"
)

// List returns the device paths of all connected adapters, preferring the stable /dev/serial/by-id symlink
// over /dev/ttyUSB*. The list is empty if there are none.
func List() ([]string, error) {
	ttys, err := filepath.Glob("/sys/class/tty/ttyUSB*")
	if err != nil {
		return nil, err
	}
	links, err := filepath.Glob("/dev/serial/by-id/*")
	if err != nil {
		return nil, err
	}

	devices := []string{}
	for _, tty := range ttys {
		if !isAdapter(tty) {
			continue
		}

		device := "/dev/" + filepath.Base(tty)
		for _, link := range links {
			if target, err := filepath.EvalSymlinks(link); err == nil && target == device {
				device = link
				break
			}
		}
		devices = append(devices, device)
	}
	return devices, nil
}

// isAdapter checks the USB ids of the tty given by its sysfs path.
func isAdapter(tty string) bool {
	// resolves to .../<usb device>/<usb interface>/ttyUSBx
	port, err := filepath.EvalSymlinks(tty + "/device")
	if err != nil {
		return false
	}
	usbDevice := filepath.Dir(filepath.Dir(port))

	return hasId(usbDevice+"/idVendor", vedirect.UsbVendorId) &&
		hasId(usbDevice+"/idProduct", vedirect.UsbProductId)
}

func hasId(file string, id uint16) bool {
	b, err := os.ReadFile(file)
	return err == nil && strings.TrimSpace(string(b)) == fmt.Sprintf("%04x", id)
}
