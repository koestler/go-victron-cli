package cmd

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/koestler/go-victron-cli/pkg/addrkey"
	"github.com/koestler/go-victron/veble"
	"github.com/koestler/go-victron/velog"
	"github.com/stretchr/testify/assert"
)

func TestStreamPackets(t *testing.T) {
	tests := []struct {
		name       string
		key        []byte
		jsonOut    bool
		wantOut    []string
		wantErrOut []string
	}{
		{"text", testKey, false, []string{
			"address=aa, RSSI=-70, name=MPPT, receivedPrevious=1, recordType=Solar charger",
			"DeviceState    = Float Charging",
			"ChargerError   = No error",
			"BatteryVoltage = 13.50 V",
			"BatteryCurrent = NaN A",
			"YieldToday     = 120 Wh",
			"PvPower        = 42 W",
			"LoadCurrent    = 0.0 A",
			"",
		}, nil},
		{"json", testKey, true, []string{
			`{"Address":"aa","Name":"MPPT","RSSI":-70,"ManufacturerData":"DATA","PrevReceivedCount":1,` +
				`"RecordType":"Solar charger","Record":{"DeviceState":"Float Charging","ChargerError":"No error",` +
				`"BatteryVoltage":13.5,"BatteryCurrent":null,"YieldToday":120,"PvPower":42,"LoadCurrent":0}}`,
		}, nil},
		{"wrong key", wrongKey, false, nil, []string{
			"aa: error: error decrypting frame: encryption key does not match the key used by the sender: frame=0x01",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				mux := newTestMux(t)
				defer mux.Close()
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()

				var out, errOut output
				done := make(chan struct{})
				go func() {
					defer close(done)
					streamPackets(ctx, mux, addrkey.Pair{Address: "aa", Key: tt.key}, &out, &errOut, tt.jsonOut, velog.NoOpLogger{})
				}()
				synctest.Wait()

				// ignored silently since it is not an instant readout frame
				mux.Handle(veble.Advertisement{Address: "aa", ManufacturerData: otherVictronData})
				// a silent device does not end anything
				time.Sleep(time.Hour)
				mux.Handle(solarAdvertisement(t, "aa", 1))
				mux.Handle(solarAdvertisement(t, "aa", 1)) // dropped by the deduplication
				synctest.Wait()
				cancel()
				<-done

				got := out.lines()
				if tt.jsonOut && len(got) == 1 {
					got[0] = dataMatcher.ReplaceAllString(got[0], `"ManufacturerData":"DATA"`)
				}
				assert.Equal(t, tt.wantOut, got)
				assert.Equal(t, tt.wantErrOut, errOut.lines())
			})
		})
	}
}
