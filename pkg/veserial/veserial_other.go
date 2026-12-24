//go:build !linux

package veserial

// List is only supported on linux and returns ErrNotSupported.
func List() ([]string, error) {
	return nil, ErrNotSupported
}
