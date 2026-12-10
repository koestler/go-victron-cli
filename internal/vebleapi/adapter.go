// Package vebleapi receives Victron Energy BLE advertisements (Instant Readout) using github.com/go-ble/ble.
package vebleapi

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/go-ble/ble"
	"github.com/koestler/go-victron/velog"
)

// Adapter scans for BLE advertisements, keeps only those containing manufacturer data
// of the given manufacturer id, and dispatches them to the registered listeners.
type Adapter struct {
	manufacturerId uint16
	logger         velog.Logger
	device         ble.Device

	cancel    context.CancelFunc
	done      chan struct{}
	err       error
	closeOnce sync.Once

	mu        sync.Mutex
	closed    bool
	listeners map[*Listener]struct{}
	names     map[string]string // address -> last seen local name
}

// NewDefaultAdapter opens the default bluetooth device and starts scanning.
// On Linux, this uses a raw HCI socket on hci0 which requires root or the
// CAP_NET_RAW and CAP_NET_ADMIN capabilities and takes exclusive control of the device.
func NewDefaultAdapter(manufacturerId uint16, logger velog.Logger) (*Adapter, error) {
	d, err := newDevice()
	if err != nil {
		return nil, fmt.Errorf("cannot open bluetooth device: %w", err)
	}
	return newAdapter(d, manufacturerId, logger), nil
}

func newAdapter(d ble.Device, manufacturerId uint16, logger velog.Logger) *Adapter {
	ctx, cancel := context.WithCancel(context.Background())
	a := &Adapter{
		manufacturerId: manufacturerId,
		logger:         logger,
		device:         d,
		cancel:         cancel,
		done:           make(chan struct{}),
		listeners:      make(map[*Listener]struct{}),
		names:          make(map[string]string),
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

// Close stops scanning, releases the device and closes all listener channels.
func (a *Adapter) Close() {
	a.closeOnce.Do(func() {
		a.cancel()
		<-a.done

		if err := a.device.Stop(); err != nil {
			a.logger.Printf("error while stopping device: %s", err)
		}

		a.mu.Lock()
		defer a.mu.Unlock()
		a.closed = true
		for l := range a.listeners {
			close(l.packets)
		}
		a.listeners = nil
	})
}

// RegisterListener returns a listener receiving packets from devices whose local name
// or address (e.g. "e6:75:a3:1e:a8:72" or "e675a31ea872") equals nameOrAddress.
func (a *Adapter) RegisterListener(nameOrAddress string) *Listener {
	l := &Listener{
		adapter: a,
		filter:  nameOrAddress,
		packets: make(chan Packet, listenerBufferSize),
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		close(l.packets)
		return l
	}
	a.listeners[l] = struct{}{}
	return l
}

// RegisterDefaultListener returns a listener receiving all packets not matched by any other listener.
func (a *Adapter) RegisterDefaultListener() *Listener {
	return a.RegisterListener("")
}

func (a *Adapter) removeListener(l *Listener) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.listeners[l]; ok {
		delete(a.listeners, l)
		close(l.packets)
	}
}

// handleAdvertisement is called concurrently by go-ble.
func (a *Adapter) handleAdvertisement(adv ble.Advertisement) {
	address := adv.Addr().String()
	name := adv.LocalName()
	md, ok := extractManufacturerData(adv.ManufacturerData(), a.manufacturerId)

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return
	}

	// the local name might only be included in some packets (e.g. scan responses); remember it per address
	if name != "" {
		a.names[address] = name
	} else {
		name = a.names[address]
	}

	if !ok {
		return
	}

	p := Packet{
		rssi:             adv.RSSI(),
		address:          address,
		name:             name,
		manufacturerData: md,
	}
	a.logger.Printf("received advertisement from address=%s, RSSI=%d, name=%s, data=%x", p.address, p.rssi, p.name, p.manufacturerData)
	a.dispatch(p)
}

// dispatch sends p to all matching listeners, or to the default listeners if none matched.
// The caller must hold a.mu.
func (a *Adapter) dispatch(p Packet) {
	matched := false
	for l := range a.listeners {
		if l.filter != "" && p.matches(l.filter) {
			a.send(l, p)
			matched = true
		}
	}
	if matched {
		return
	}
	for l := range a.listeners {
		if l.filter == "" {
			a.send(l, p)
		}
	}
}

func (a *Adapter) send(l *Listener, p Packet) {
	select {
	case l.packets <- p:
	default:
		a.logger.Printf("listener for %q is too slow, dropping packet from %s", l.filter, p.address)
	}
}
