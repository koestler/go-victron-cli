package cmd

import (
	"context"
	"errors"
	"fmt"

	"github.com/koestler/go-victron-cli/pkg/addrkey"
	"github.com/koestler/go-victron-cli/pkg/goble"
	"github.com/koestler/go-victron/veble"
	"github.com/koestler/go-victron/veblemux"
	"github.com/koestler/go-victron/velog"
	"github.com/spf13/cobra"
)

// newVebleCmd returns the command to access BLE devices.
func newVebleCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "veble",
		Short: "Interact with Victron devices over bluetooth.",
		Long: `Can list the received Victron devices and decrypt their messages given the address and encryption key.
On Linux, the hci0 device is accessed directly using a raw HCI socket. This requires root or the
CAP_NET_RAW and CAP_NET_ADMIN capabilities and takes exclusive control of the adapter (bluetoothd loses access while running).
On macOS, CoreBluetooth is used, which differs from Linux in two ways: the real MAC addresses are not exposed (devices are
identified by a UUID instead), and the OS deduplicates / filters advertisements, so fewer duplicates are received and
sometimes even a packet is missed.`,
		// makes unknown subcommands an error; without Run, cobra shows the help and exits with 0
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}

	cmd.AddCommand(newVebleDiscoverCmd())
	cmd.AddCommand(newVebleFetchallCmd())
	cmd.AddCommand(newVebleStreamCmd())
	cmd.AddCommand(newVebleDecodeCmd())
	return cmd
}

func getLogger(cmd *cobra.Command) velog.Logger {
	if verbose, err := cmd.Flags().GetBool("verbose"); err == nil && verbose {
		return velog.DefaultLogger{
			Prefix: "ble: ",
		}
	}

	return velog.NoOpLogger{}
}

// scanOptions modifies how startScan feeds the advertisements.
type scanOptions struct {
	noDedup bool                      // disable the deduplication of the mux
	handler func(veble.Advertisement) // if not nil, receives the raw advertisements of all devices instead of the mux
}

// errScanStopped is the cause if scanning ended without an error although nobody stopped it.
var errScanStopped = errors.New("scanning stopped unexpectedly")

// startScan creates a mux fed by a new bluetooth adapter. The returned stop func releases both.
// ctx is cancelled with the scan error as cause if scanning stops by itself.
func startScan(
	cmd *cobra.Command,
	opts scanOptions,
) (ctx context.Context, mux *veblemux.Mux, stop func(), err error) {
	debugLogger := getLogger(cmd)

	muxConfig := veblemux.DefaultConfig()
	muxConfig.DebugLogger = debugLogger
	if opts.noDedup {
		muxConfig.DeduplicationTimeout = 0
	}
	mux, err = veblemux.New(muxConfig)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("cannot create mux: %w", err)
	}

	handler := mux.Handle
	if opts.handler != nil {
		handler = opts.handler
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

// addressKeyHelp describes the arguments shared by all commands that decrypt packets.
const addressKeyHelp = `Supply arguments in the form ADDRESS=KEY as shown in the Victron Energy App. E.g. e675a31ea872=713f401f0b05beb18ec0937768162e4e
On macOS, CoreBluetooth hides MAC addresses; use the device UUID shown by "veble discover" (with or without dashes) instead.`

// parsePairs parses arguments in the form ADDRESS=KEY.
func parsePairs(args []string) ([]addrkey.Pair, error) {
	pairs := make([]addrkey.Pair, 0, len(args))
	for _, arg := range args {
		p, err := addrkey.ParsePair(arg)
		if err != nil {
			return nil, fmt.Errorf("cannot parse argument %q: %w", arg, err)
		}
		pairs = append(pairs, p)
	}
	return pairs, nil
}
