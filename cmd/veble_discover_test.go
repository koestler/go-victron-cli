package cmd

import (
	"context"
	"errors"
	"testing"

	"github.com/koestler/go-victron/veble"
	"github.com/koestler/go-victron/veconst"
	"github.com/koestler/go-victron/velog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runDiscoverTest(t *testing.T, duplicates, jsonOut bool, advertisements ...veble.Advertisement) []string {
	t.Helper()
	ch := make(chan veble.DedupAdvertisement, len(advertisements))
	for _, a := range advertisements {
		ch <- veble.DedupAdvertisement{Advertisement: a}
	}
	close(ch)

	var out output
	require.NoError(t, discoverDevices(t.Context(), ch, &out, duplicates, jsonOut, velog.NoOpLogger{}))
	return out.lines()
}

func TestDiscoverDevices(t *testing.T) {
	frame := instantReadout(t, testSolarCharger, veconst.BleSolarCharger, 1, solarChargerRecord)
	adv := func(address, name string, data []byte) veble.Advertisement {
		return veble.Advertisement{Address: address, Name: name, RSSI: -70, ManufacturerData: data}
	}
	const model = "model=SmartSolar MPPT 100|30, recordType=Solar charger, "

	t.Run("once per device", func(t *testing.T) {
		assert.Equal(t, []string{
			"address=aa, name=MPPT, " + model + "RSSI=-70",
			"address=bb, name=MPPT, " + model + "RSSI=-70",
		}, runDiscoverTest(t, false, false,
			adv("aa", "MPPT", frame), adv("aa", "MPPT", frame), adv("bb", "MPPT", frame), adv("aa", "MPPT", frame)))
	})

	t.Run("again when name or model become known, not when missing later", func(t *testing.T) {
		assert.Equal(t, []string{
			"address=aa, name=, RSSI=-70",
			"address=aa, name=, " + model + "RSSI=-70",
			"address=aa, name=MPPT, " + model + "RSSI=-70",
		}, runDiscoverTest(t, false, false,
			adv("aa", "", otherVictronData), adv("aa", "", frame), adv("aa", "MPPT", otherVictronData),
			adv("aa", "", otherVictronData), adv("aa", "", frame), adv("aa", "MPPT", frame)))
	})

	t.Run("duplicates", func(t *testing.T) {
		assert.Equal(t, []string{
			"address=aa, name=MPPT, RSSI=-70, data=e102020000000000000000",
			"address=aa, name=MPPT, RSSI=-70, data=e102020000000000000000",
		}, runDiscoverTest(t, true, false, adv("aa", "MPPT", otherVictronData), adv("aa", "MPPT", otherVictronData)))
	})

	t.Run("non-victron", func(t *testing.T) {
		assert.Equal(t, []string{"address=cc, name=phone, RSSI=-70"},
			runDiscoverTest(t, false, false, adv("cc", "phone", []byte{0x4c, 0x00}), adv("cc", "phone", nil)))
	})

	t.Run("json", func(t *testing.T) {
		unknown := []byte{0xe1, 0x02, 0x10, 0x02, 0xff, 0xff, 0x77, 0x00, 0x00, 0x01, 0x00}
		assert.Equal(t, []string{
			`{"Address":"aa","Name":"","RSSI":-70,"ManufacturerData":"4QICAAAAAAAAAAA="}`,
			`{"Address":"bb","Name":"x","Model":"unknown (0xFFFF)","RecordType":"unknown (0x77)","RSSI":-70,"ManufacturerData":"4QIQAv//dwAAAQA="}`,
		}, runDiscoverTest(t, false, true, adv("aa", "", otherVictronData), adv("bb", "x", unknown)))
	})
}

func TestDiscoverDevicesEnd(t *testing.T) {
	errScan := errors.New("scan error")
	for _, cause := range []error{nil, errScan} {
		ctx, cancel := context.WithCancelCause(t.Context())
		cancel(cause)
		err := discoverDevices(ctx, nil, &output{}, false, false, velog.NoOpLogger{})
		assert.Equal(t, cause, err)
	}
}
