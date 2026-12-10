package vebleapi

import (
	"fmt"
	"strings"
)

// hciErrorHint adds a hint on how to fix common errors when opening a raw HCI socket.
// go-ble flattens the underlying errno into the message, hence the matching on strings.
func hciErrorHint(err error) error {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "RF-kill"):
		return fmt.Errorf("%w (bluetooth is blocked, run: sudo rfkill unblock bluetooth)", err)
	case strings.Contains(msg, "operation not permitted"), strings.Contains(msg, "permission denied"):
		return fmt.Errorf("%w (raw HCI access requires root or CAP_NET_RAW and CAP_NET_ADMIN)", err)
	case strings.Contains(msg, "device or resource busy"):
		return fmt.Errorf("%w (the adapter is in use, e.g. by another instance of this tool)", err)
	}
	return err
}
