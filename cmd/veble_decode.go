package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/koestler/go-victron-cli/pkg/addrkey"
	"github.com/koestler/go-victron/veble"
	"github.com/koestler/go-victron/veblemux"
	"github.com/koestler/go-victron/veblerecord"
	"github.com/koestler/go-victron/veconst"
	"github.com/koestler/go-victron/velog"
	"github.com/spf13/cobra"
)

// newVebleDecodeCmd returns the command to decode the packets of the given devices.
// It showcases how to use the library without registerapi.
func newVebleDecodeCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "decode ADDRESS=KEY [ADDRESS=KEY...]",
		Short: "Decode the packets of Victron devices.",
		Long: `Decrypt and decode all packets of one or more Victron devices until ctrl+c is pressed. Each packet is printed as a whole;
use "veble stream" to print each register separately.
` + addressKeyHelp + `
Identical packets that the device sends several times in a row are only printed once (deduplication).
receivedPrevious=N tells how often the previous packet was received.
Values that are not available are printed as NaN, or null in json.`,
		Args: cobra.MinimumNArgs(1),
		RunE: runVebleDecode,
	}
}

func runVebleDecode(cmd *cobra.Command, args []string) error {
	jsonOut, _ := cmd.Flags().GetBool("json")

	pairs, err := parsePairs(args)
	if err != nil {
		return err
	}
	ctx, mux, stop, err := startScan(cmd, scanOptions{})
	if err != nil {
		return err
	}
	defer stop()

	_, _ = fmt.Fprintln(os.Stderr, "Showing received packets. Press ctrl+c to abort...")

	var wg sync.WaitGroup
	for _, p := range pairs {
		wg.Go(func() { streamPackets(ctx, mux, p, os.Stdout, os.Stderr, jsonOut, getLogger(cmd)) })
	}
	wg.Wait()
	return ctxError(ctx)
}

// packetJSON is printed by veble decode --json.
type packetJSON struct {
	Time time.Time
	veble.DedupAdvertisement
	RecordType veconst.BleRecordType
	Record     any
}

// streamPackets prints every advertisement of the device with its decoded record until ctx is done.
func streamPackets(
	ctx context.Context,
	mux *veblemux.Mux,
	p addrkey.Pair,
	w, errW io.Writer,
	jsonOut bool,
	logger velog.Logger,
) {
	ch, unsubscribe := mux.Subscribe(p.Address)
	defer unsubscribe()

	for {
		select {
		case <-ctx.Done():
			return
		case a, ok := <-ch:
			if !ok {
				return
			}

			recordType, record, err := decodeRecord(a.Advertisement, p.Key, logger)
			if err != nil {
				// Victron devices also advertise other manufacturer data than instant readout frames
				if errors.Is(err, veble.ErrInvalidPrefix) {
					logger.Printf("ignoring advertisement from %s: %s", p.Address, err)
					continue
				}
				printNowF(errW, "%s: error: %s", p.Address, err)
				continue
			}

			if jsonOut {
				printJSON(w, packetJSON{Time: time.Now(), DedupAdvertisement: a, RecordType: recordType, Record: record})
				continue
			}
			printNowF(w, "address=%s, RSSI=%d, name=%s, receivedPrevious=%d, recordType=%s\n%v",
				a.Address, a.RSSI, a.Name, a.PrevReceivedCount, recordType, record)
		}
	}
}

func decodeRecord(a veble.Advertisement, key []byte, logger velog.Logger) (veconst.BleRecordType, any, error) {
	ef, err := a.Decode(logger)
	if err != nil {
		return 0, nil, fmt.Errorf("error decoding frame: %w", err)
	}

	df, err := veble.DecryptFrame(ef, key, logger)
	if err != nil {
		return 0, nil, fmt.Errorf("error decrypting frame: %w", err)
	}

	record, err := veblerecord.Decode(df.RecordType, df.DecryptedBytes)
	if err != nil {
		return 0, nil, fmt.Errorf("error decoding record: %w", err)
	}
	return df.RecordType, record, nil
}
