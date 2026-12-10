package vebleapi

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"encoding/hex"
	"testing"
	"time"

	"github.com/go-ble/ble"
	"github.com/koestler/go-victron/veblerecord"
	"github.com/koestler/go-victron/veconst"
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

func victronMD(payload []byte) []byte {
	return append([]byte{0xe1, 0x02}, payload...)
}

func receive(t *testing.T, l *Listener) Packet {
	t.Helper()
	select {
	case p := <-l.Drain():
		return p
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for packet")
		return Packet{}
	}
}

func assertEmpty(t *testing.T, l *Listener) {
	t.Helper()
	select {
	case p := <-l.Drain():
		t.Fatalf("unexpected packet: %+v", p)
	default:
	}
}

func TestExtractManufacturerData(t *testing.T) {
	md, ok := extractManufacturerData([]byte{0xe1, 0x02, 0x10, 0x00}, veconst.BleManufacturerId)
	assert.True(t, ok)
	assert.Equal(t, []byte{0x10, 0x00}, md)

	_, ok = extractManufacturerData([]byte{0x4c, 0x00, 0x10}, veconst.BleManufacturerId)
	assert.False(t, ok)

	_, ok = extractManufacturerData([]byte{0xe1}, veconst.BleManufacturerId)
	assert.False(t, ok)
}

func TestPacketMatches(t *testing.T) {
	p := Packet{address: "e6:75:a3:1e:a8:72", name: "SmartShunt HQ123"}
	assert.True(t, p.matches("SmartShunt HQ123"))
	assert.True(t, p.matches("e675a31ea872"))
	assert.True(t, p.matches("E6:75:A3:1E:A8:72"))
	assert.True(t, p.matches("e6-75-a3-1e-a8-72"))
	assert.False(t, p.matches("e675a31ea873"))
	assert.False(t, p.matches("other"))
}

func TestAdapterDispatch(t *testing.T) {
	d := newFakeDevice()
	a := newAdapter(d, veconst.BleManufacturerId, velog.NoOppLogger{})
	defer a.Close()
	h := <-d.handler

	def := a.RegisterDefaultListener()
	byAddr := a.RegisterListener("e675a31ea872")
	byName := a.RegisterListener("MPPT")

	// non-victron advertisements are ignored
	h(fakeAdv{addr: "e6:75:a3:1e:a8:72", md: []byte{0x4c, 0x00, 0x01}})
	assertEmpty(t, def)
	assertEmpty(t, byAddr)

	// matched by address, not delivered to default listener
	h(fakeAdv{addr: "e6:75:a3:1e:a8:72", md: victronMD([]byte{0x10, 0x01}), rssi: -70})
	p := receive(t, byAddr)
	assert.Equal(t, -70, p.RSSI())
	assert.Equal(t, []byte{0x10, 0x01}, p.ManufacturerData())
	assertEmpty(t, def)

	// name learned from a packet without manufacturer data is used for later packets
	h(fakeAdv{addr: "aa:bb:cc:dd:ee:ff", name: "MPPT"})
	h(fakeAdv{addr: "aa:bb:cc:dd:ee:ff", md: victronMD([]byte{0x10, 0x02})})
	p = receive(t, byName)
	assert.Equal(t, "MPPT", p.Name())
	assertEmpty(t, def)

	// unmatched devices go to the default listener
	h(fakeAdv{addr: "11:22:33:44:55:66", md: victronMD([]byte{0x10, 0x03})})
	p = receive(t, def)
	assert.Equal(t, "11:22:33:44:55:66", p.Address())

	// End closes the channel and is idempotent
	byName.End()
	byName.End()
	_, ok := <-byName.Drain()
	assert.False(t, ok)
}

func TestAdapterCloseClosesListeners(t *testing.T) {
	d := newFakeDevice()
	a := newAdapter(d, veconst.BleManufacturerId, velog.NoOppLogger{})
	h := <-d.handler
	l := a.RegisterDefaultListener()

	a.Close()
	a.Close()
	l.End()

	_, ok := <-l.Drain()
	assert.False(t, ok)
	assert.NoError(t, a.Err())

	// late advertisements after close must not panic
	h(fakeAdv{addr: "11:22:33:44:55:66", md: victronMD([]byte{0x10})})

	_, ok = <-a.RegisterDefaultListener().Drain()
	assert.False(t, ok)
}

func TestAdapterDoesNotBlockOnSlowListener(t *testing.T) {
	d := newFakeDevice()
	a := newAdapter(d, veconst.BleManufacturerId, velog.NoOppLogger{})
	defer a.Close()
	h := <-d.handler
	a.RegisterDefaultListener()

	for i := 0; i < 2*listenerBufferSize; i++ {
		h(fakeAdv{addr: "11:22:33:44:55:66", md: victronMD([]byte{0x10, byte(i)})})
	}
}

// encryptFrame builds a Victron instant readout frame as sent by a device.
func encryptFrame(t *testing.T, key []byte, recordType veconst.BleRecordType, iv uint16, plain []byte) []byte {
	t.Helper()
	block, err := aes.NewCipher(key)
	require.NoError(t, err)
	ivBytes := make([]byte, 16)
	binary.LittleEndian.PutUint16(ivBytes, iv)
	enc := make([]byte, len(plain))
	cipher.NewCTR(block, ivBytes).XORKeyStream(enc, plain)

	frame := []byte{0x10, 0x00, 0xa3, 0xa3, byte(recordType), 0, 0, key[0]}
	binary.LittleEndian.PutUint16(frame[5:7], iv)
	return append(frame, enc...)
}

func TestApiStreamRegisters(t *testing.T) {
	key, _ := hex.DecodeString("713f401f0b05beb18ec0937768162e4e")
	wrongKey, _ := hex.DecodeString("723f401f0b05beb18ec0937768162e4e")
	plain, _ := hex.DecodeString("ffffe50400000000030000f40140df03") // battery monitor test vector of go-victron

	d := newFakeDevice()
	a := newAdapter(d, veconst.BleManufacturerId, velog.NoOppLogger{})
	defer a.Close()
	h := <-d.handler

	type result struct {
		rssi int
		regs veblerecord.Registers
	}
	results := make(chan result, 10)
	errs := make(chan error, 10)

	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		NewApi(a, "e675a31ea872", key, velog.NoOppLogger{}).StreamRegisters(ctx,
			func(rssi int, regs veblerecord.Registers) { results <- result{rssi, regs} },
			func(err error) { errs <- err },
		)
		close(stopped)
	}()

	// wait until the listener is registered
	require.Eventually(t, func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return len(a.listeners) == 1
	}, time.Second, time.Millisecond)

	addr := "e6:75:a3:1e:a8:72"
	frame := encryptFrame(t, key, veconst.BleBatteryMonitor, 1, plain)

	h(fakeAdv{addr: addr, md: victronMD(frame), rssi: -60})
	select {
	case r := <-results:
		assert.Equal(t, -60, r.rssi)
		assert.NotEmpty(t, r.regs.NumberRegisters())
	case err := <-errs:
		t.Fatalf("unexpected error: %s", err)
	case <-time.After(time.Second):
		t.Fatal("timeout")
	}

	// duplicates are skipped, other prefixes are ignored, errors do not stop the stream
	h(fakeAdv{addr: addr, md: victronMD(frame)})
	h(fakeAdv{addr: addr, md: victronMD(append([]byte{0x11}, frame[1:]...))})
	h(fakeAdv{addr: addr, md: victronMD(encryptFrame(t, wrongKey, veconst.BleBatteryMonitor, 2, plain))})
	select {
	case err := <-errs:
		assert.ErrorContains(t, err, "encryption key does not match")
	case <-time.After(time.Second):
		t.Fatal("timeout")
	}

	h(fakeAdv{addr: addr, md: victronMD(encryptFrame(t, key, veconst.BleBatteryMonitor, 3, plain))})
	select {
	case <-results:
	case <-time.After(time.Second):
		t.Fatal("timeout")
	}
	assert.Empty(t, results)
	assert.Empty(t, errs)

	cancel()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("StreamRegisters did not stop")
	}
}
