package cmd

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/koestler/go-victron-cli/pkg/addrkey"
	"github.com/koestler/go-victron-cli/pkg/goble"
	"github.com/koestler/go-victron/registerapi"
	"github.com/koestler/go-victron/veble"
	"github.com/koestler/go-victron/veblemux"
	"github.com/koestler/go-victron/veblerecord"
	"github.com/koestler/go-victron/veconst"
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
	vebleCmd.PersistentFlags().BoolP("json", "j", false,
		"Print one json object per line to stdout; all other messages go to stderr.")

	scanCmd.Flags().BoolP("all", "a", false, "Disable the deduplication: print every received Victron advertisement.")
	scanCmd.Flags().BoolP("non-victron", "n", false, "Also print the advertisements of non-Victron devices. Implies --all.")
	scanCmd.Flags().BoolP("once", "o", false, "Print each device only once and hide the data.")

	decodeCmd.Flags().BoolP("registers", "r", false, "Print each register value separately instead of one line per packet.")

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
and --once prints each device only once without its data.
With --json, each advertisement is printed as one json object per line to stdout and all other messages go to stderr.`,
	Run: runScan,
}

var decodeCmd = &cobra.Command{
	Use:   "decode MAC=KEY...",
	Short: "Decode all message from a specific Victron devices.",
	Long: `Decrypt and decode all messages from a specific Victron devices given their address and encryption key.
Supply arguments in the form MAC=KEY as shown in the Victron Energy App. E.g. e675a31ea872=713f401f0b05beb18ec0937768162e4e
On macOS, CoreBluetooth hides MAC addresses; use the device UUID shown by "veble scan" (with or without dashes) instead of the MAC.
Only the given devices are shown. By default, one line is printed per received packet. Use --registers to print each
register value separately instead.
With --json, each packet / register value is printed as one json object per line to stdout and all other messages go to stderr.
Values that are not available are printed as NaN, or null in json.`,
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
	adapter, err := goble.NewDefaultAdapter(handler, debugLogger)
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
// The line is written using a single Write call, so lines printed concurrently do not interleave.
func printNowF(w io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(w, "%s "+format+"\n", append([]any{time.Now().Format(time.RFC3339Nano)}, args...)...)
}

// printJSON writes v as a single json line to w using a single Write call.
func printJSON(w io.Writer, v any) {
	b, err := json.Marshal(v, veblerecord.JSONOptions)
	if err != nil {
		printNowF(os.Stderr, "error encoding json: %s", err)
		return
	}
	_, _ = w.Write(append(b, '\n'))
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

// advertisementJSON is printed by scan --json.
type advertisementJSON struct {
	Time time.Time
	veble.DedupAdvertisement
}

func runScan(cmd *cobra.Command, _ []string) {
	all, _ := cmd.Flags().GetBool("all")
	nonVictron, _ := cmd.Flags().GetBool("non-victron")
	once, _ := cmd.Flags().GetBool("once")
	jsonOut, _ := cmd.Flags().GetBool("json")
	all = all || nonVictron

	opts := scanOptions{noDedup: all}
	var advertisements <-chan veble.DedupAdvertisement
	if nonVictron {
		// the handler is called concurrently by go-ble; funnel everything into the loop below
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
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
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

	// with once, print each device once; again if its name becomes known later
	seen := make(map[string]struct{})
	for {
		select {
		case <-ctx.Done():
			printCtxError(ctx)
			return
		case a, ok := <-advertisements:
			if !ok {
				return
			}
			if once {
				k := a.Address + "/" + a.Name
				if _, ok := seen[k]; ok {
					continue
				}
				seen[k] = struct{}{}
			}
			switch {
			case jsonOut:
				printJSON(os.Stdout, advertisementJSON{Time: time.Now(), DedupAdvertisement: a})
			case once:
				printAdvertisement(os.Stdout, a, false, false)
			default:
				printAdvertisement(os.Stdout, a, true, !all)
			}
		}
	}
}

// printCtxError prints why ctx ended unless it was a regular abort by the user.
func printCtxError(ctx context.Context) {
	if err := context.Cause(ctx); err != nil && !errors.Is(err, context.Canceled) {
		_, _ = fmt.Fprintln(os.Stderr, err)
	}
}

func runDecode(cmd *cobra.Command, args []string) {
	registers, _ := cmd.Flags().GetBool("registers")
	jsonOut, _ := cmd.Flags().GetBool("json")
	logger := getLogger(cmd)

	pairs := make([]addrkey.Pair, 0, len(args))
	for _, arg := range args {
		p, err := addrkey.ParsePair(arg)
		if err != nil {
			_, _ = fmt.Fprintln(os.Stderr, "error parsing mac key pair:", err)
			os.Exit(2)
		}
		pairs = append(pairs, p)
	}

	ctx, mux, stop, err := startScan(cmd, scanOptions{})
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	defer stop()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	run := make([]func() error, 0, len(pairs))
	for _, p := range pairs {
		if !registers {
			run = append(run, func() error { streamPackets(ctx, mux, p, logger, jsonOut); return nil })
			continue
		}

		cfg := registerapi.DefaultBleConfig()
		cfg.Address = p.Address
		cfg.EncryptionKey = p.Key
		cfg.DebugLogger = logger
		cfg.OnConnect = func(pr veproduct.Product) { printNowF(os.Stderr, "%s: connected to %s", p.Address, pr) }
		cfg.OnRecoverableError = func(err error) { printNowF(os.Stderr, "%s: error: %s", p.Address, err) }

		device, err := registerapi.NewBle(cfg, mux)
		if err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "error creating device %s: %s\n", p.Address, err)
			os.Exit(2)
		}
		run = append(run, func() error { return streamRegisters(ctx, device, p.Address, jsonOut) })
	}

	_, _ = fmt.Fprintln(os.Stderr, "Showing received packets. Press ctrl+c to abort...")

	var wg sync.WaitGroup
	for _, f := range run {
		wg.Go(func() {
			if err := f(); err != nil {
				cancel(err)
			}
		})
	}
	wg.Wait()
	printCtxError(ctx)
}

// registerJSON is printed by decode --registers --json.
type registerJSON struct {
	Time    time.Time
	Address string
	Name    string
	Value   any
	Unit    string `json:",omitempty"`
}

// streamRegisters prints all register values of the device until ctx is done, restarting after a lost device or
// changed product. It returns permanent errors.
func streamRegisters(ctx context.Context, device *registerapi.BleDevice, address string, jsonOut bool) error {
	emit := func(v registerapi.RegisterValue, value any, unit string) {
		if jsonOut {
			printJSON(os.Stdout, registerJSON{Time: time.Now(), Address: address, Name: v.Name(), Value: value, Unit: unit})
			return
		}
		printNowF(os.Stdout, "%s %s", address, v)
	}
	h := registerapi.DefaultValueHandler()
	h.Number = func(v registerapi.NumberRegisterValue) { emit(v, v.Value(), v.Unit()) }
	h.Text = func(v registerapi.TextRegisterValue) { emit(v, v.Value(), "") }
	h.Enum = func(v registerapi.EnumRegisterValue) { emit(v, v.Value(), "") }
	h.FieldList = func(v registerapi.FieldListValue) { emit(v, v.CommaString(), "") }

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

// packetJSON is printed by decode --json.
type packetJSON struct {
	Time time.Time
	veble.DedupAdvertisement
	RecordType veconst.BleRecordType
	Record     any
}

// streamPackets prints every advertisement of the device with its decoded record until ctx is done.
// It decodes the advertisements itself since registerapi delivers single registers instead of records.
func streamPackets(ctx context.Context, mux *veblemux.Mux, p addrkey.Pair, logger velog.Logger, jsonOut bool) {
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
				printNowF(os.Stderr, "%s: error: %s", p.Address, err)
				continue
			}

			if jsonOut {
				printJSON(os.Stdout, packetJSON{Time: time.Now(), DedupAdvertisement: a, RecordType: recordType, Record: record})
				continue
			}
			printNowF(os.Stdout, "address=%s, RSSI=%d, name=%s, receivedPrevious=%d, recordType=%s\n%v",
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
