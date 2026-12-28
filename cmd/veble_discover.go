package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/koestler/go-victron/veble"
	"github.com/koestler/go-victron/veconst"
	"github.com/koestler/go-victron/velog"
	"github.com/spf13/cobra"
)

// newVebleDiscoverCmd returns the command to list the devices in range.
func newVebleDiscoverCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "discover",
		Short: "List all Victron devices in range.",
		Long: `Listen for bluetooth advertisements and list the Victron devices and their models until ctrl+c is pressed.
No encryption key is needed, since the model is part of the unencrypted header.
Each device is printed once, and again when its name or model becomes known later. Use --duplicates to print every
received advertisement including its raw data.
With --json, the raw data is always included.`,
		Args: cobra.NoArgs,
		RunE: runVebleDiscover,
	}

	cmd.Flags().BoolP("duplicates", "d", false, "Print every received advertisement including its raw data.")
	cmd.Flags().BoolP("non-victron", "n", false, "Also list non-Victron devices.")
	return cmd
}

func runVebleDiscover(cmd *cobra.Command, _ []string) error {
	duplicates, _ := cmd.Flags().GetBool("duplicates")
	nonVictron, _ := cmd.Flags().GetBool("non-victron")
	jsonOut, _ := cmd.Flags().GetBool("json")

	opts := scanOptions{noDedup: duplicates}
	var advertisements <-chan veble.DedupAdvertisement
	if nonVictron {
		// the mux drops the data of non-Victron devices, so it is bypassed;
		// the handler is called concurrently by go-ble; funnel everything into a single channel
		ch := make(chan veble.DedupAdvertisement, 1024)
		advertisements = ch
		opts.handler = func(a veble.Advertisement) {
			select {
			case ch <- veble.DedupAdvertisement{Advertisement: a}:
			default: // drop when the output cannot keep up instead of blocking go-ble
			}
		}
	}
	ctx, mux, stop, err := startScan(cmd, opts)
	if err != nil {
		return err
	}
	defer stop()

	if nonVictron {
		_, _ = fmt.Fprintln(os.Stderr, "Scanning for all bluetooth devices. Press ctrl+c to abort...")
	} else {
		unmatched, unsubscribe := mux.Unmatched()
		defer unsubscribe()
		advertisements = unmatched
		_, _ = fmt.Fprintln(os.Stderr, "Scanning for Victron devices. Press ctrl+c to abort...")
	}

	return discoverDevices(ctx, advertisements, os.Stdout, duplicates, jsonOut, getLogger(cmd))
}

// discoverDevices prints the devices sending the advertisements to w until ctx is done.
// Each device is printed once and again when its name or model becomes known, or on every advertisement if duplicates is set.
func discoverDevices(
	ctx context.Context,
	advertisements <-chan veble.DedupAdvertisement,
	w io.Writer,
	duplicates, jsonOut bool,
	logger velog.Logger,
) error {
	known := make(map[string]discoveredDevice)
	for {
		select {
		case <-ctx.Done():
			return ctxError(ctx)
		case a, ok := <-advertisements:
			if !ok {
				return ctxError(ctx)
			}

			d := newDiscoveredDevice(a.Advertisement, logger)
			if !duplicates {
				last, seen := known[a.Address]
				d.complete(last)
				known[a.Address] = d
				if seen && (last.Name != "" || d.Name == "") && (last.Model != "" || d.Model == "") {
					continue
				}
			}

			if jsonOut {
				printJSON(w, d)
			} else {
				d.printText(w, duplicates)
			}
		}
	}
}

// discoveredDevice is printed by veble discover.
type discoveredDevice struct {
	Time             time.Time
	Address          string
	Name             string
	Model            string `json:",omitempty"`
	RecordType       string `json:",omitempty"`
	RSSI             int
	ManufacturerData []byte
}

// newDiscoveredDevice leaves Model and RecordType empty if the advertisement is not a Victron instant readout frame.
func newDiscoveredDevice(a veble.Advertisement, logger velog.Logger) discoveredDevice {
	d := discoveredDevice{
		Time:             time.Now(),
		Address:          a.Address,
		Name:             a.Name,
		RSSI:             a.RSSI,
		ManufacturerData: a.ManufacturerData,
	}
	ef, err := a.Decode(logger)
	if err != nil {
		logger.Printf("no model in advertisement from %s: %s", a.Address, err)
		return d
	}
	d.Model = productName(ef.Product)
	d.RecordType = recordTypeName(ef.RecordType)
	return d
}

// complete fills in what is missing in d but known from an earlier advertisement of the same device.
func (d *discoveredDevice) complete(last discoveredDevice) {
	if d.Name == "" {
		d.Name = last.Name
	}
	if d.Model == "" {
		d.Model, d.RecordType = last.Model, last.RecordType
	}
}

func (d *discoveredDevice) printText(w io.Writer, withData bool) {
	format := "address=%s, name=%s"
	args := []any{d.Address, d.Name}
	if d.Model != "" {
		format += ", model=%s, recordType=%s"
		args = append(args, d.Model, d.RecordType)
	}
	format += ", RSSI=%d"
	args = append(args, d.RSSI)
	if withData {
		format += ", data=%x"
		args = append(args, d.ManufacturerData)
	}
	printNowF(w, format, args...)
}

func recordTypeName(rt veconst.BleRecordType) string {
	if !rt.Valid() {
		return fmt.Sprintf("unknown (0x%02X)", uint8(rt))
	}
	return rt.String()
}
