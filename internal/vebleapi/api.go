package vebleapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"github.com/koestler/go-victron/veble"
	"github.com/koestler/go-victron/veblerecord"
	"github.com/koestler/go-victron/velog"
)

// Api decrypts and decodes the advertisements of a single Victron device.
type Api struct {
	adapter       *Adapter
	nameOrAddress string
	encryptionKey []byte
	logger        velog.Logger
}

// NewApi creates an Api for the device with the given local name or address and its 16-byte encryption key.
func NewApi(adapter *Adapter, nameOrAddress string, encryptionKey []byte, logger velog.Logger) *Api {
	return &Api{
		adapter:       adapter,
		nameOrAddress: nameOrAddress,
		encryptionKey: encryptionKey,
		logger:        logger,
	}
}

// StreamRegisters calls h for every new advertisement received from the device until ctx is done
// or the adapter is closed. Identical consecutive advertisements are skipped.
// Errors while decoding a single advertisement are passed to onError (if not nil) and do not stop the stream.
func (a *Api) StreamRegisters(
	ctx context.Context,
	h func(rssi int, registers veblerecord.Registers),
	onError func(err error),
) {
	listener := a.adapter.RegisterListener(a.nameOrAddress)
	defer listener.End()

	var lastMD []byte
	for {
		select {
		case <-ctx.Done():
			return
		case p, ok := <-listener.Drain():
			if !ok {
				return
			}

			md := p.ManufacturerData()
			if bytes.Equal(lastMD, md) {
				continue
			}
			lastMD = md

			registers, err := a.decode(md)
			if err != nil {
				// Victron devices also advertise other manufacturer data than instant readout frames
				if errors.Is(err, veble.ErrInvalidPrefix) {
					a.logger.Printf("ignoring advertisement from %s: %s", p.Address(), err)
					continue
				}
				if onError != nil {
					onError(fmt.Errorf("%s (%s): %w", a.nameOrAddress, p.Address(), err))
				}
				continue
			}

			h(p.RSSI(), registers)
		}
	}
}

func (a *Api) decode(md []byte) (veblerecord.Registers, error) {
	ef, err := veble.DecodeFrame(md, a.logger)
	if err != nil {
		return nil, fmt.Errorf("error decoding frame: %w", err)
	}

	df, err := veble.DecryptFrame(ef, a.encryptionKey, a.logger)
	if err != nil {
		return nil, fmt.Errorf("error decrypting frame: %w", err)
	}

	registers, err := veblerecord.Decode(df.RecordType, df.DecryptedBytes)
	if err != nil {
		return nil, fmt.Errorf("error decoding registers: %w", err)
	}
	return registers, nil
}
