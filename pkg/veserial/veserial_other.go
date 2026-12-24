//go:build !linux && !(darwin && cgo)

package veserial

// List is only supported on linux and darwin (with cgo) and returns ErrNotSupported.
func List() ([]string, error) {
	return nil, ErrNotSupported
}
