package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/koestler/go-victron-cli/pkg/goble"
	"github.com/koestler/go-victron/veble"
	"github.com/koestler/go-victron/veblemux"
	"github.com/koestler/go-victron/veconst"
	"github.com/koestler/go-victron/velog"
	"github.com/spf13/cobra"
)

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

	var handler func(veble.Advertisement)
	var advertisements <-chan veble.DedupAdvertisement
	if nonVictron {
		// the mux drops the data of non-Victron devices, so it is bypassed;
		// the handler is called concurrently by go-ble; funnel everything into a single channel
		ch := make(chan veble.DedupAdvertisement, 1024)
		advertisements = ch
		handler = func(a veble.Advertisement) {
			select {
			case ch <- veble.DedupAdvertisement{Advertisement: a}:
			default: // drop when the output cannot keep up instead of blocking go-ble
			}
		}
	}
	ctx, mux, stop, err := startDiscoverScan(cmd, duplicates, handler)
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

// startDiscoverScan is like startScan but optionally disables the deduplication of the mux
// and, if handler is not nil, feeds the raw advertisements of all devices to it instead of the mux.
func startDiscoverScan(
	cmd *cobra.Command,
	noDedup bool,
	handler func(veble.Advertisement),
) (ctx context.Context, mux *veblemux.Mux, stop func(), err error) {
	debugLogger := getLogger(cmd)

	muxConfig := veblemux.DefaultConfig()
	muxConfig.DebugLogger = debugLogger
	if noDedup {
		muxConfig.DeduplicationTimeout = 0
	}
	mux, err = veblemux.New(muxConfig)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("cannot create mux: %w", err)
	}

	if handler == nil {
		handler = mux.Handle
	}
	adapter, err := goble.NewDefaultAdapter(handler, debugLogger)
	if err != nil {
		mux.Close()
		return nil, nil, nil, fmt.Errorf("cannot create adapter: %w", err)
	}

	ctx, cancel := context.WithCancelCause(cmd.Context())
	go func() {
		select {
		case <-adapter.Done():
			if err := adapter.Err(); err != nil {
				cancel(fmt.Errorf("scanning failed: %w", err))
			} else {
				cancel(errScanStopped)
			}
		case <-ctx.Done():
		}
	}()

	return ctx, mux, func() {
		cancel(nil)
		adapter.Close()
		mux.Close()
	}, nil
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
	d.Model = ef.Product.String()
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
