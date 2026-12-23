package cmd

import (
	"bytes"
	"math"
	"testing"
	"time"

	"github.com/koestler/go-victron/veble"
	"github.com/koestler/go-victron/veblerecord"
	"github.com/koestler/go-victron/veconst"
	"github.com/stretchr/testify/assert"
)

func TestPrintJSON(t *testing.T) {
	var buf bytes.Buffer
	printJSON(&buf, packetJSON{
		Time: time.Date(2026, 12, 23, 14, 0, 0, 0, time.UTC),
		DedupAdvertisement: veble.DedupAdvertisement{
			Advertisement:     veble.Advertisement{Address: "e6:75:a3:1e:a8:72", Name: "MPPT", RSSI: -70, ManufacturerData: []byte{0xe1, 0x02}},
			PrevReceivedCount: 2,
		},
		RecordType: veconst.BleSolarCharger,
		Record: veblerecord.SolarCharger{
			DeviceState:    veconst.SolarChargerStateFloatCharging,
			BatteryVoltage: 13.5,
			BatteryCurrent: math.NaN(),
		},
	})

	assert.Equal(t, `{"Time":"2026-12-23T14:00:00Z","Address":"e6:75:a3:1e:a8:72","Name":"MPPT","RSSI":-70,`+
		`"ManufacturerData":"4QI=","PrevReceivedCount":2,"RecordType":"Solar charger","Record":{`+
		`"DeviceState":"Float Charging","ChargerError":"No error","BatteryVoltage":13.5,"BatteryCurrent":null,`+
		`"YieldToday":0,"PvPower":0,"LoadCurrent":0}}`+"\n", buf.String())
}
