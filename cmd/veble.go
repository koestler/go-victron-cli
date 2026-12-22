package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/koestler/go-victron-cli/internal/vebleapi"
	"github.com/koestler/go-victron/registerapi"
	"github.com/koestler/go-victron/veble"
	"github.com/koestler/go-victron/veblemux"
	"github.com/koestler/go-victron/velog"
	"github.com/koestler/go-victron/veproduct"
	"github.com/spf13/cobra"
)

// streamRetryDelay is the pause before a lost device is streamed again.
const streamRetryDelay = time.Second

// vebleCmd defines the command to access BLE devices
var vebleCmd = &cobra.Command{
	Use:   "veble",
	Short: "Interact with Victron devices over bluetooth.",
	Long: `Can list Victron received devices and decrypt messages given the mac and decryption key.
On Linux, the hci0 device is accessed directly using a raw HCI socket. This requires root or the
CAP_NET_RAW and CAP_NET_ADMIN capabilities and takes exclusive control of the adapter (bluetoothd loses access while running).`,
}

func init() {
	vebleCmd.AddCommand(scanCmd)
	vebleCmd.AddCommand(decodeCmd)
	rootCmd.AddCommand(vebleCmd)
}

var scanCmd = &cobra.Command{
	Use:   "scan",
	Short: "Scan for Victron devices.",
	Long:  "Scan for Victron devices and list them using the default bluetooth adapter.",
	Run:   runScan,
}

var decodeCmd = &cobra.Command{
	Use:   "decode",
	Short: "Decode all message from a specific Victron devices.",
	Long: `Decrypt and decode all messages from a specific Victron devices given their MAC address and encryption key.
Supply arguments in the form MAC=KEY as shown in the Victron Energy App. E.g. e675a31ea872=713f401f0b05beb18ec0937768162e4e`,
	Args: cobra.MinimumNArgs(1),
	Run:  runDecode,
}

func getLogger(cmd *cobra.Command) velog.Logger {
	if verbose, err := cmd.Flags().GetBool("verbose"); err == nil && verbose {
		return velog.DefaultLogger{
			Prefix: "ble: ",
		}
	}

	return velog.NoOpLogger{}
}

// startScan creates a mux fed by a new bluetooth adapter. The returned stop func releases both.
// ctx is cancelled with the scan error if scanning stops by itself.
func startScan(
	cmd *cobra.Command,
) (ctx context.Context, mux *veblemux.Mux, stop func(), err error) {
	debugLogger := getLogger(cmd)

	muxConfig := veblemux.DefaultConfig()
	muxConfig.DebugLogger = debugLogger
	mux, err = veblemux.New(muxConfig)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("error creating mux: %w", err)
	}

	adapter, err := vebleapi.NewDefaultAdapter(mux.Handle, debugLogger)
	if err != nil {
		mux.Close()
		return nil, nil, nil, fmt.Errorf("error creating adapter: %w", err)
	}

	ctx, cancel := signal.NotifyContext(cmd.Context(), syscall.SIGINT, syscall.SIGTERM)
	ctx, cancelCause := context.WithCancelCause(ctx)
	go func() {
		select {
		case <-adapter.Done():
			if err := adapter.Err(); err != nil {
				cancelCause(fmt.Errorf("error while scanning: %w", err))
			} else {
				cancelCause(nil)
			}
		case <-ctx.Done():
		}
	}()

	return ctx, mux, func() {
		cancelCause(nil)
		cancel()
		adapter.Close()
		mux.Close()
	}, nil
}

func runScan(cmd *cobra.Command, _ []string) {
	ctx, mux, stop, err := startScan(cmd)
	if err != nil {
		fmt.Println(err)
		os.Exit(2)
	}
	defer stop()

	unmatched, unsubscribe := mux.Unmatched()
	defer unsubscribe()

	fmt.Println("Scanning for Victron devices. Press ctrl+c to abort...")

	seen := make(map[string]struct{})
	for {
		select {
		case <-ctx.Done():
			printCtxError(ctx)
			return
		case a, ok := <-unmatched:
			if !ok {
				return
			}
			// print each device once; again if its name becomes known later
			k := a.Address + "/" + a.Name
			if _, ok := seen[k]; ok {
				continue
			}
			seen[k] = struct{}{}
			fmt.Printf("discovered : address=%s, RSSI=%d, name=%s\n", a.Address, a.RSSI, a.Name)
		}
	}
}

// printCtxError prints why ctx ended unless it was a regular abort by the user.
func printCtxError(ctx context.Context) {
	if err := context.Cause(ctx); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Println(err)
	}
}

func runDecode(cmd *cobra.Command, args []string) {
	pairs := make([]macKeyPair, 0, len(args))
	for _, arg := range args {
		p, err := parseMacKeyPair(arg)
		if err != nil {
			fmt.Println("error parsing mac key pair:", err)
			os.Exit(2)
		}
		pairs = append(pairs, p)
	}

	ctx, mux, stop, err := startScan(cmd)
	if err != nil {
		fmt.Println(err)
		os.Exit(2)
	}
	defer stop()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	devices := make([]*registerapi.BleDevice, 0, len(pairs))
	for _, p := range pairs {
		cfg := registerapi.DefaultBleConfig()
		cfg.Address = p.address
		cfg.EncryptionKey = p.key
		cfg.DebugLogger = getLogger(cmd)
		cfg.OnConnect = func(pr veproduct.Product) { fmt.Printf("%s: connected to %s\n", p.address, pr) }
		cfg.OnRecoverableError = func(err error) { fmt.Printf("%s: error: %s\n", p.address, err) }

		device, err := registerapi.NewBle(cfg, mux)
		if err != nil {
			fmt.Printf("error creating device %s: %s\n", p.address, err)
			os.Exit(2)
		}
		devices = append(devices, device)
	}

	fmt.Println("Showing received packets. Press ctrl+c to abort...")

	var wg sync.WaitGroup
	for i, device := range devices {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := streamDevice(ctx, device, pairs[i].address); err != nil {
				cancel(err)
			}
		}()
	}

	// show devices without configuration
	unmatched, unsubscribe := mux.Unmatched()
	defer unsubscribe()
	go printUnconfigured(ctx, unmatched)

	wg.Wait()
	printCtxError(ctx)
}

func printUnconfigured(ctx context.Context, unmatched <-chan veble.DedupAdvertisement) {
	seen := make(map[string]struct{})
	for {
		select {
		case <-ctx.Done():
			return
		case a, ok := <-unmatched:
			if !ok {
				return
			}
			if _, ok := seen[a.Address]; ok {
				continue
			}
			seen[a.Address] = struct{}{}
			fmt.Printf("discovered unconfigured device: address=%s, RSSI=%d, name=%s\n", a.Address, a.RSSI, a.Name)
		}
	}
}

// streamDevice prints all values of the device until ctx is done, restarting after a lost device or changed product.
// It returns permanent errors.
func streamDevice(ctx context.Context, device *registerapi.BleDevice, address string) error {
	h := registerapi.DefaultValueHandler()
	h.Number = func(v registerapi.NumberRegisterValue) { fmt.Printf("%s: %s\n", address, v) }
	h.Text = func(v registerapi.TextRegisterValue) { fmt.Printf("%s: %s\n", address, v) }
	h.Enum = func(v registerapi.EnumRegisterValue) { fmt.Printf("%s: %s\n", address, v) }
	h.FieldList = func(v registerapi.FieldListValue) { fmt.Printf("%s: %s\n", address, v) }

	for {
		err := device.Stream(ctx, h)
		switch {
		case ctx.Err() != nil:
			return nil
		case errors.Is(err, registerapi.ErrDeviceLost), errors.Is(err, registerapi.ErrProductChanged):
			fmt.Printf("%s: %s, retrying\n", address, err)
		default:
			return fmt.Errorf("%s: %w", address, err)
		}

		select {
		case <-ctx.Done():
			return nil
		case <-time.After(streamRetryDelay):
		}
	}
}
