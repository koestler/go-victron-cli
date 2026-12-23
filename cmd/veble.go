package cmd

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/koestler/go-victron-cli/internal/vebleapi"
	"github.com/koestler/go-victron/registerapi"
	"github.com/koestler/go-victron/veble"
	"github.com/koestler/go-victron/veblemux"
	"github.com/koestler/go-victron/veblerecord"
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
CAP_NET_RAW and CAP_NET_ADMIN capabilities and takes exclusive control of the adapter (bluetoothd loses access while running).
On macOS, CoreBluetooth is used, which differs from Linux in two ways: the real MAC addresses are not exposed (devices are
identified by a UUID instead), and the OS deduplicates / filters advertisements, so fewer duplicates are received and
sometimes even a packet is missed.`,
}

func init() {
	scanCmd.Flags().BoolP("all", "a", false, "Disable the deduplication: print every received Victron advertisement.")
	scanCmd.Flags().BoolP("non-victron", "n", false, "Also print the advertisements of non-Victron devices. Implies --all.")
	scanCmd.Flags().BoolP("once", "o", false, "Print each device only once and hide the data.")

	decodeCmd.Flags().BoolP("print-registers", "r", false, "Print registers instead of json.")

	vebleCmd.AddCommand(scanCmd)
	vebleCmd.AddCommand(decodeCmd)
	rootCmd.AddCommand(vebleCmd)
}

var scanCmd = &cobra.Command{
	Use:   "scan",
	Short: "Scan for Victron devices.",
	Long: `Scan for Victron devices and list them using the default bluetooth adapter.
By default, every advertisement is printed with its data, but identical packets that the device sends several
times in a row are only printed once (deduplication). receivedPrevious=N tells how often the previous packet was received.
--all disables the deduplication, --non-victron also prints the advertisements of non-Victron devices (implies --all)
and --once prints each device only once without its data.`,
	Run: runScan,
}

var decodeCmd = &cobra.Command{
	Use:   "decode MAC=KEY...",
	Short: "Decode all message from a specific Victron devices.",
	Long: `Decrypt and decode all messages from a specific Victron devices given their address and encryption key.
Supply arguments in the form MAC=KEY as shown in the Victron Energy App. E.g. e675a31ea872=713f401f0b05beb18ec0937768162e4e
On macOS, CoreBluetooth hides MAC addresses; use the device UUID shown by "veble scan" (with or without dashes) instead of the MAC.
By default, the decoded records are printed as json. Use --print-registers to print the registers instead.`,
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

// scanOptions modifies how startScan feeds the advertisements.
type scanOptions struct {
	noDedup bool                      // disable the deduplication of the mux
	handler func(veble.Advertisement) // if not nil, receives the raw advertisements of all devices instead of the mux
}

// startScan creates a mux fed by a new bluetooth adapter. The returned stop func releases both.
// ctx is cancelled with the scan error if scanning stops by itself.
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
		return nil, nil, nil, fmt.Errorf("error creating mux: %w", err)
	}

	handler := mux.Handle
	if opts.handler != nil {
		handler = opts.handler
	}
	adapter, err := vebleapi.NewDefaultAdapter(handler, debugLogger)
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

// printNowF writes a line to w that starts with the current time followed by the formatted message.
func printNowF(w io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(w, "%s "+format+"\n", append([]any{time.Now().Format(time.RFC3339Nano)}, args...)...)
}

// printAdvertisement writes a line describing the advertisement to w.
func printAdvertisement(w io.Writer, a veble.DedupAdvertisement, withData, withReceived bool) {
	format := "address=%s, RSSI=%d, name=%s"
	args := []any{a.Address, a.RSSI, a.Name}
	if withData {
		format += ", data=%x"
		args = append(args, a.ManufacturerData)
	}
	if withReceived {
		format += ", receivedPrevious=%d"
		args = append(args, a.PrevReceivedCount)
	}
	printNowF(w, format, args...)
}

func runScan(cmd *cobra.Command, _ []string) {
	all, _ := cmd.Flags().GetBool("all")
	nonVictron, _ := cmd.Flags().GetBool("non-victron")
	once, _ := cmd.Flags().GetBool("once")
	all = all || nonVictron

	// with once, print each device once; again if its name becomes known later
	seen := make(map[string]struct{})
	var seenMu sync.Mutex
	printScanned := func(a veble.DedupAdvertisement) {
		if once {
			seenMu.Lock()
			k := a.Address + "/" + a.Name
			_, ok := seen[k]
			seen[k] = struct{}{}
			seenMu.Unlock()
			if ok {
				return
			}
			printAdvertisement(os.Stdout, a, false, false)
			return
		}
		printAdvertisement(os.Stdout, a, true, !all)
	}

	opts := scanOptions{noDedup: all}
	if nonVictron {
		opts.handler = func(a veble.Advertisement) { printScanned(veble.DedupAdvertisement{Advertisement: a}) }
	}
	ctx, mux, stop, err := startScan(cmd, opts)
	if err != nil {
		fmt.Println(err)
		os.Exit(2)
	}
	defer stop()

	if nonVictron {
		fmt.Println("Scanning for all bluetooth devices. Press ctrl+c to abort...")
		<-ctx.Done()
		printCtxError(ctx)
		return
	}

	unmatched, unsubscribe := mux.Unmatched()
	defer unsubscribe()

	fmt.Println("Scanning for Victron devices. Press ctrl+c to abort...")

	for {
		select {
		case <-ctx.Done():
			printCtxError(ctx)
			return
		case a, ok := <-unmatched:
			if !ok {
				return
			}
			printScanned(a)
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
	printRegisters, _ := cmd.Flags().GetBool("print-registers")
	pairs := make([]macKeyPair, 0, len(args))
	for _, arg := range args {
		p, err := parseMacKeyPair(arg)
		if err != nil {
			fmt.Println("error parsing mac key pair:", err)
			os.Exit(2)
		}
		pairs = append(pairs, p)
	}

	ctx, mux, stop, err := startScan(cmd, scanOptions{})
	if err != nil {
		fmt.Println(err)
		os.Exit(2)
	}
	defer stop()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	run := make([]func() error, 0, len(pairs))
	for _, p := range pairs {
		if !printRegisters {
			run = append(run, func() error { return streamJson(ctx, mux, p, getLogger(cmd)) })
			continue
		}

		cfg := registerapi.DefaultBleConfig()
		cfg.Address = p.address
		cfg.EncryptionKey = p.key
		cfg.DebugLogger = getLogger(cmd)
		cfg.OnConnect = func(pr veproduct.Product) { printNowF(os.Stderr, "%s: connected to %s", p.address, pr) }
		cfg.OnRecoverableError = func(err error) { printNowF(os.Stderr, "%s: error: %s", p.address, err) }

		device, err := registerapi.NewBle(cfg, mux)
		if err != nil {
			fmt.Printf("error creating device %s: %s\n", p.address, err)
			os.Exit(2)
		}
		run = append(run, func() error { return streamDevice(ctx, device, p.address) })
	}

	_, _ = fmt.Fprintln(os.Stderr, "Showing received packets. Press ctrl+c to abort...")

	var wg sync.WaitGroup
	for _, f := range run {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := f(); err != nil {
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
			printNowF(os.Stderr, "unconfigured device: address=%s, RSSI=%d, name=%s", a.Address, a.RSSI, a.Name)
		}
	}
}

// streamDevice prints all values of the device until ctx is done, restarting after a lost device or changed product.
// It returns permanent errors.
func streamDevice(ctx context.Context, device *registerapi.BleDevice, address string) error {
	h := registerapi.DefaultValueHandler()
	h.Number = func(v registerapi.NumberRegisterValue) { printNowF(os.Stdout, "%s %s", address, v) }
	h.Text = func(v registerapi.TextRegisterValue) { printNowF(os.Stdout, "%s %s", address, v) }
	h.Enum = func(v registerapi.EnumRegisterValue) { printNowF(os.Stdout, "%s %s", address, v) }
	h.FieldList = func(v registerapi.FieldListValue) { printNowF(os.Stdout, "%s %s", address, v) }

	for {
		err := device.Stream(ctx, h)
		switch {
		case ctx.Err() != nil:
			return nil
		case errors.Is(err, registerapi.ErrDeviceLost), errors.Is(err, registerapi.ErrProductChanged):
			printNowF(os.Stderr, "%s: %s, retrying", address, err)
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

// streamJson prints every advertisement of the device as a json encoded record until ctx is done.
// It decodes the advertisements itself since registerapi delivers single registers instead of records.
func streamJson(ctx context.Context, mux *veblemux.Mux, p macKeyPair, logger velog.Logger) error {
	ch, unsubscribe := mux.Subscribe(p.address)
	defer unsubscribe()

	for {
		select {
		case <-ctx.Done():
			return nil
		case a, ok := <-ch:
			if !ok {
				return nil
			}

			record, err := decodeRecord(a.Advertisement, p.key, logger)
			if err != nil {
				// Victron devices also advertise other manufacturer data than instant readout frames
				if errors.Is(err, veble.ErrInvalidPrefix) {
					logger.Printf("ignoring advertisement from %s: %s", p.address, err)
					continue
				}
				printNowF(os.Stderr, "%s: error: %s", p.address, err)
				continue
			}

			j, err := json.Marshal(record,
				jsontext.WithIndent("  "),
				json.WithMarshalers(nonFiniteAsNull),
			)
			if err != nil {
				printNowF(os.Stderr, "%s: error encoding record: %s", p.address, err)
				continue
			}
			printAdvertisement(os.Stderr, a, true, true)
			fmt.Println(string(j))
		}
	}
}

func decodeRecord(a veble.Advertisement, key []byte, logger velog.Logger) (any, error) {
	ef, err := a.Decode(logger)
	if err != nil {
		return nil, fmt.Errorf("error decoding frame: %w", err)
	}

	df, err := veble.DecryptFrame(ef, key, logger)
	if err != nil {
		return nil, fmt.Errorf("error decrypting frame: %w", err)
	}

	record, err := veblerecord.Decode(df.RecordType, df.DecryptedBytes)
	if err != nil {
		return nil, fmt.Errorf("error decoding record: %w", err)
	}
	return record, nil
}

// nonFiniteAsNull encodes NaN and ±Inf as JSON null, since JSON cannot represent them.
var nonFiniteAsNull = json.JoinMarshalers(
	json.MarshalToFunc(func(enc *jsontext.Encoder, f float64) error {
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return enc.WriteToken(jsontext.Null)
		}
		return errors.ErrUnsupported
	}),
	json.MarshalToFunc(func(enc *jsontext.Encoder, f float32) error {
		if math.IsNaN(float64(f)) || math.IsInf(float64(f), 0) {
			return enc.WriteToken(jsontext.Null)
		}
		return errors.ErrUnsupported
	}),
)
