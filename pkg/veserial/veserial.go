// Package veserial discovers the Victron Energy VE.Direct to USB cables connected to the system.
package veserial

import "errors"

// ErrNotSupported is returned by List on platforms other than linux.
var ErrNotSupported = errors.New("serial adapter discovery is only supported on linux and darwin")
