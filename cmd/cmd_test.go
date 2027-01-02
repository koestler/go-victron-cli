package cmd

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/koestler/go-victron/veble"
	"github.com/koestler/go-victron/veblemux"
	"github.com/koestler/go-victron/veconst"
	"github.com/koestler/go-victron/veproduct"
	"github.com/stretchr/testify/require"
)

const (
	testSolarCharger = veproduct.Product(0xA056)
	testInverter     = veproduct.Product(0xA2E1)
)

var (
	testKey  = []byte{0x01, 0x23, 0x45, 0x67, 0x89, 0xab, 0xcd, 0xef, 0x01, 0x23, 0x45, 0x67, 0x89, 0xab, 0xcd, 0xef}
	wrongKey = []byte{0xff, 0x23, 0x45, 0x67, 0x89, 0xab, 0xcd, 0xef, 0x01, 0x23, 0x45, 0x67, 0x89, 0xab, 0xcd, 0xef}

	// float charging, no error, 13.5V, current not available, 120Wh, 42W, 0A
	solarChargerRecord = []byte{0x05, 0x00, 0x46, 0x05, 0xff, 0x7f, 0x0c, 0x00, 0x2a, 0x00, 0x00, 0x00}
	// inverting, low battery voltage and overload, 12V, 0VA, 0V, 0A
	inverterRecord = []byte{0x09, 0x01, 0x01, 0xb0, 0x04, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}

	// Victron manufacturer data that is not an instant readout frame
	otherVictronData = []byte{0xe1, 0x02, 0x02, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}
)

// instantReadout returns the manufacturer data of a record encrypted using testKey.
// Different values of iv result in different data, i.e. in packets that are not deduplicated.
func instantReadout(t *testing.T, product veproduct.Product, rt veconst.BleRecordType, iv uint16, record []byte) []byte {
	t.Helper()

	block, err := aes.NewCipher(testKey)
	require.NoError(t, err)
	ivBytes := make([]byte, aes.BlockSize)
	binary.LittleEndian.PutUint16(ivBytes, iv)
	encrypted := make([]byte, len(record))
	cipher.NewCTR(block, ivBytes).XORKeyStream(encrypted, record)

	data := []byte{0xe1, 0x02, 0x10, 0x02}
	data = binary.LittleEndian.AppendUint16(data, uint16(product))
	data = append(data, byte(rt))
	data = binary.LittleEndian.AppendUint16(data, iv)
	data = append(data, testKey[0])
	return append(data, encrypted...)
}

func solarAdvertisement(t *testing.T, address string, iv uint16) veble.Advertisement {
	t.Helper()
	return veble.Advertisement{
		Address:          address,
		Name:             "MPPT",
		RSSI:             -70,
		ManufacturerData: instantReadout(t, testSolarCharger, veconst.BleSolarCharger, iv, solarChargerRecord),
	}
}

func newTestMux(t *testing.T) *veblemux.Mux {
	t.Helper()
	mux, err := veblemux.New(veblemux.DefaultConfig())
	require.NoError(t, err)
	return mux
}

// output collects what is written by concurrent goroutines.
type output struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (o *output) Write(b []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buf.Write(b)
}

var timeMatcher = regexp.MustCompile(`(?m)^\d{4}-\S+ |"Time":"[^"]+",`)

// lines returns the written lines without their time.
func (o *output) lines() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.buf.Len() == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(timeMatcher.ReplaceAllString(o.buf.String(), ""), "\n"), "\n")
}

var dataMatcher = regexp.MustCompile(`"ManufacturerData":"[^"]+"`)
