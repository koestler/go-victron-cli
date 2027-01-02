package cmd

import (
	"errors"
	"testing"

	"github.com/koestler/go-victron/registerapi"
	"github.com/koestler/go-victron/veble"
	"github.com/koestler/go-victron/veconst"
	"github.com/koestler/go-victron/veproduct"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// staticMux hands out a single advertisement.
type staticMux struct{ a veble.Advertisement }

func (m staticMux) Subscribe(string) (<-chan veble.DedupAdvertisement, func()) {
	ch := make(chan veble.DedupAdvertisement, 1)
	ch <- veble.DedupAdvertisement{Advertisement: m.a}
	return ch, func() {}
}

func fetchTestValues(t *testing.T, product veproduct.Product, rt veconst.BleRecordType, record []byte) registerapi.RegisterValues {
	t.Helper()
	cfg := registerapi.DefaultBleConfig()
	cfg.Address = "aa"
	cfg.EncryptionKey = testKey
	device, err := registerapi.NewBle(cfg, staticMux{veble.Advertisement{
		Address: "aa", Name: "MPPT", ManufacturerData: instantReadout(t, product, rt, 1, record),
	}})
	require.NoError(t, err)
	values, err := device.FetchAll(t.Context())
	require.NoError(t, err)
	return values
}

func TestPrintRegister(t *testing.T) {
	solar := fetchTestValues(t, testSolarCharger, veconst.BleSolarCharger, solarChargerRecord)
	inverter := fetchTestValues(t, testInverter, veconst.BleInverter, inverterRecord)

	tests := []struct {
		name  string
		value registerapi.RegisterValue
		text  string
		json  string
	}{
		{
			"number", solar.NumberValues["ChargerVoltage"],
			"/dev/ttyUSB0 ChargerVoltage=13.500000V",
			`{"Device":"/dev/ttyUSB0","Name":"ChargerVoltage","Value":13.5,"Unit":"V"}`,
		},
		{
			"not available", solar.NumberValues["ChargerCurrent"],
			"/dev/ttyUSB0 ChargerCurrent=NaNA",
			`{"Device":"/dev/ttyUSB0","Name":"ChargerCurrent","Value":null,"Unit":"A"}`,
		},
		{
			"text", solar.TextValues["Name"],
			"/dev/ttyUSB0 Name=MPPT",
			`{"Device":"/dev/ttyUSB0","Name":"Name","Value":"MPPT"}`,
		},
		{
			"enum", solar.EnumValues["State"],
			"/dev/ttyUSB0 State=5:Float Charging",
			`{"Device":"/dev/ttyUSB0","Name":"State","Value":"Float Charging"}`,
		},
		{
			"field list", inverter.FieldListValues["AlarmReason"],
			"/dev/ttyUSB0 AlarmReason=" + inverter.FieldListValues["AlarmReason"].CommaString(),
			`{"Device":"/dev/ttyUSB0","Name":"AlarmReason","Value":"` + inverter.FieldListValues["AlarmReason"].CommaString() + `"}`,
		},
	}
	assert.Contains(t, inverter.FieldListValues["AlarmReason"].CommaString(), ", ")

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var text, json output
			printRegister(&text, false, true, "/dev/ttyUSB0", tt.value)
			printRegister(&json, true, true, "/dev/ttyUSB0", tt.value)
			assert.Equal(t, []string{tt.text}, text.lines())
			assert.Equal(t, []string{tt.json}, json.lines())
		})
	}
}

func TestProductName(t *testing.T) {
	assert.Equal(t, "SmartSolar MPPT 100|30", productName(testSolarCharger))
	assert.Equal(t, "unknown (0xFFFF)", productName(0xffff))
}

func TestPrintCable(t *testing.T) {
	var text, json output
	for _, o := range []struct {
		w       *output
		jsonOut bool
	}{{&text, false}, {&json, true}} {
		printCable(o.w, o.jsonOut, "/dev/ttyUSB0", "BMV 702", "3.08", nil)
		printCable(o.w, o.jsonOut, "/dev/ttyUSB1", "", "", errors.New("no answer"))
	}
	assert.Equal(t, []string{
		"/dev/ttyUSB0: product=BMV 702, firmware=3.08",
		"/dev/ttyUSB1: error=no answer",
	}, text.lines())
	assert.Equal(t, []string{
		`{"Device":"/dev/ttyUSB0","Product":"BMV 702","Firmware":"3.08"}`,
		`{"Device":"/dev/ttyUSB1","Error":"no answer"}`,
	}, json.lines())
}
