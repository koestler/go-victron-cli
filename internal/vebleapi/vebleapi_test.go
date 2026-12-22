package vebleapi

import (
	"context"
	"testing"
	"time"

	"github.com/go-ble/ble"
	"github.com/koestler/go-victron/veble"
	"github.com/koestler/go-victron/velog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeDevice struct {
	ble.Device
	handler chan ble.AdvHandler
}

func newFakeDevice() *fakeDevice {
	return &fakeDevice{handler: make(chan ble.AdvHandler, 1)}
}

func (d *fakeDevice) Scan(ctx context.Context, _ bool, h ble.AdvHandler) error {
	d.handler <- h
	<-ctx.Done()
	return ctx.Err()
}

func (d *fakeDevice) Stop() error { return nil }

type fakeAdv struct {
	ble.Advertisement
	name string
	addr string
	md   []byte
	rssi int
}

func (a fakeAdv) LocalName() string        { return a.name }
func (a fakeAdv) ManufacturerData() []byte { return a.md }
func (a fakeAdv) RSSI() int                { return a.rssi }
func (a fakeAdv) Addr() ble.Addr           { return ble.NewAddr(a.addr) }

func TestAdapterForwardsAdvertisements(t *testing.T) {
	d := newFakeDevice()
	got := make(chan veble.Advertisement, 1)
	a := newAdapter(d, func(adv veble.Advertisement) { got <- adv }, velog.NoOpLogger{})
	defer a.Close()

	h := <-d.handler
	md := []byte{0xe1, 0x02, 0x10, 0x01}
	h(fakeAdv{name: "SmartShunt", addr: "e6:75:a3:1e:a8:72", md: md, rssi: -60})
	md[2] = 0xff // the adapter must have copied the data

	select {
	case adv := <-got:
		assert.Equal(t, veble.Advertisement{
			Address:          "e6:75:a3:1e:a8:72",
			Name:             "SmartShunt",
			RSSI:             -60,
			ManufacturerData: []byte{0xe1, 0x02, 0x10, 0x01},
		}, adv)
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for advertisement")
	}
}

func TestAdapterCloseStopsScanning(t *testing.T) {
	d := newFakeDevice()
	a := newAdapter(d, func(veble.Advertisement) {}, velog.NoOpLogger{})
	<-d.handler

	a.Close()
	a.Close()

	select {
	case <-a.Done():
	default:
		t.Fatal("Done not closed after Close")
	}
	require.NoError(t, a.Err())
}
