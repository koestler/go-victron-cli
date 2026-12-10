//go:build !linux && !darwin

package vebleapi

import (
	"errors"

	"github.com/go-ble/ble"
)

func newDevice() (ble.Device, error) {
	return nil, errors.New("bluetooth is only supported on linux and darwin")
}
