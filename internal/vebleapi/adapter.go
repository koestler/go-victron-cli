// Package vebleapi scans for BLE advertisements using github.com/go-ble/ble and hands them to a handler,
// e.g. (*veblemux.Mux).Handle.
package vebleapi

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/go-ble/ble"
	"github.com/koestler/go-victron/veble"
	"github.com/koestler/go-victron/velog"
)

// Adapter scans for BLE advertisements and passes every one of them to the handler.
type Adapter struct {
	handler func(veble.Advertisement)
	logger  velog.Logger
	device  ble.Device

	cancel    context.CancelFunc
	done      chan struct{}
	err       error
	closeOnce sync.Once
}

// NewDefaultAdapter opens the default bluetooth device and starts scanning.
// The handler is called concurrently by go-ble.
// On Linux, this uses a raw HCI socket on hci0 which requires root or the
// CAP_NET_RAW and CAP_NET_ADMIN capabilities and takes exclusive control of the device.
func NewDefaultAdapter(handler func(veble.Advertisement), logger velog.Logger) (*Adapter, error) {
	d, err := newDevice()
	if err != nil {
		return nil, fmt.Errorf("cannot open bluetooth device: %w", err)
	}
	return newAdapter(d, handler, logger), nil
}

func newAdapter(d ble.Device, handler func(veble.Advertisement), logger velog.Logger) *Adapter {
	ctx, cancel := context.WithCancel(context.Background())
	a := &Adapter{
		handler: handler,
		logger:  logger,
		device:  d,
		cancel:  cancel,
		done:    make(chan struct{}),
	}
	go a.scan(ctx)
	return a
}

func (a *Adapter) scan(ctx context.Context) {
	defer close(a.done)

	a.logger.Printf("(*Adapter).scan: starting")
	// allowDup is required since Victron devices send changing data under the same address.
	err := a.device.Scan(ctx, true, a.handleAdvertisement)
	if err != nil && !errors.Is(err, context.Canceled) {
		a.err = err
	}
	a.logger.Printf("(*Adapter).scan: stopped, err=%v", err)
}

// Done is closed when scanning has stopped, either due to Close or due to an error.
func (a *Adapter) Done() <-chan struct{} {
	return a.done
}

// Err returns the error that stopped scanning. It must only be called after Done is closed.
func (a *Adapter) Err() error {
	return a.err
}

// Close stops scanning and releases the device.
func (a *Adapter) Close() {
	a.closeOnce.Do(func() {
		a.cancel()
		<-a.done

		if err := a.device.Stop(); err != nil {
			a.logger.Printf("error while stopping device: %s", err)
		}
	})
}

func (a *Adapter) handleAdvertisement(adv ble.Advertisement) {
	a.handler(veble.Advertisement{
		Address:          adv.Addr().String(),
		Name:             adv.LocalName(),
		RSSI:             adv.RSSI(),
		ManufacturerData: append([]byte(nil), adv.ManufacturerData()...),
	})
}
