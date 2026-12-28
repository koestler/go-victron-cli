package cmd

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/koestler/go-victron-cli/pkg/addrkey"
	"github.com/koestler/go-victron/registerapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const wrongKeyError = "aa: error: decrypting frame failed: encryption key does not match the key used by the sender: frame=0x01"

// testBleConfig returns the config for the default flags, restricted to a single register.
func testBleConfig(t *testing.T, address string, key []byte, errW *output) registerapi.BleConfig {
	t.Helper()
	cmd := newVebleStreamCmd()
	require.NoError(t, cmd.ParseFlags([]string{"-r", "PanelPower"}))
	return vebleRegisterConfig(cmd, addrkey.Pair{Address: address, Key: key}, errW)
}

func TestFetchBleRegisters(t *testing.T) {
	tests := []struct {
		name       string
		key        []byte
		send       bool
		wantOut    []string
		wantErrOut []string
		timeout    bool
	}{
		{"success", testKey, true, []string{`{"Device":"aa","Name":"PanelPower","Value":42,"Unit":"W"}`}, nil, false},
		{"wrong key", wrongKey, true, nil, []string{wrongKeyError}, true},
		{"no packet", testKey, false, nil, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				mux := newTestMux(t)
				defer mux.Close()
				if tt.send {
					go func() {
						time.Sleep(time.Second)
						mux.Handle(solarAdvertisement(t, "aa", 1))
					}()
				}

				var out, errOut output
				start := time.Now()
				err := fetchBleRegisters(t.Context(), mux, testBleConfig(t, "aa", tt.key, &errOut), &out, true)
				if tt.timeout {
					require.ErrorIs(t, err, registerapi.ErrAdvertisementTimeout)
					// an undecodable packet does not extend the timeout
					assert.Equal(t, registerapi.DefaultAdvertisementTimeout, time.Since(start))
				} else {
					require.NoError(t, err)
				}
				assert.Equal(t, tt.wantOut, out.lines())
				assert.Equal(t, tt.wantErrOut, errOut.lines())
			})
		})
	}
}

func TestFetchBleRegistersAborted(t *testing.T) {
	mux := newTestMux(t)
	defer mux.Close()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := fetchBleRegisters(ctx, mux, testBleConfig(t, "aa", testKey, &output{}), &output{}, false)
	assert.ErrorIs(t, err, context.Canceled)
}

func TestStreamBleRegistersOneEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		mux := newTestMux(t)
		defer mux.Close()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		var out, errOut output
		cfgs := []registerapi.BleConfig{
			testBleConfig(t, "aa", testKey, &errOut),
			testBleConfig(t, "bb", testKey, &errOut),
		}
		done := make(chan error, 1)
		go func() { done <- streamBleRegisters(ctx, mux, cfgs, &out, &errOut, false) }()
		synctest.Wait()

		// bb is silent
		for iv := range uint16(4) {
			mux.Handle(solarAdvertisement(t, "aa", iv))
			time.Sleep(5 * time.Second)
		}
		assert.Equal(t, []string{"bb: stream ended: device lost: no advertisement received in time"}, errOut.lines())
		assert.Equal(t, []string{
			"aa PanelPower=42.000000W", "aa PanelPower=42.000000W", "aa PanelPower=42.000000W", "aa PanelPower=42.000000W",
		}, out.lines())

		cancel()
		assert.NoError(t, <-done)
	})
}

func TestStreamBleRegistersAllEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		mux := newTestMux(t)
		defer mux.Close()

		var out, errOut output
		cfgs := []registerapi.BleConfig{
			testBleConfig(t, "aa", wrongKey, &errOut),
			testBleConfig(t, "bb", testKey, &errOut),
		}
		done := make(chan error, 1)
		go func() { done <- streamBleRegisters(t.Context(), mux, cfgs, &out, &errOut, false) }()
		synctest.Wait()
		mux.Handle(solarAdvertisement(t, "aa", 1))

		assert.Error(t, <-done)
		assert.Empty(t, out.lines())
		assert.ElementsMatch(t, []string{
			wrongKeyError,
			"aa: stream ended: device lost: no advertisement received in time",
			"bb: stream ended: device lost: no advertisement received in time",
		}, errOut.lines())
	})
}
