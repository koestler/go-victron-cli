package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"

	"github.com/koestler/go-victron-cli/pkg/addrkey"
	"github.com/koestler/go-victron/registerapi"
	"github.com/koestler/go-victron/veproduct"
	"github.com/spf13/cobra"
)

// newVebleFetchallCmd returns the command to fetch all registers once.
func newVebleFetchallCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "fetchall ADDRESS=KEY",
		Short: "Fetch all registers of a Victron device once.",
		Long: `Wait for a packet of the given Victron device (exactly one) that can be decoded and print its registers, one value per line.
` + addressKeyHelp,
		Args: cobra.ExactArgs(1),
		RunE: runVebleFetchall,
	}

	addRegisterFlag(cmd)
	addTimeoutFlag(cmd)
	return cmd
}

// newVebleStreamCmd returns the command to show the registers of the given devices continuously.
func newVebleStreamCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "stream ADDRESS=KEY [ADDRESS=KEY...]",
		Short: "Continuously show the registers of Victron devices.",
		Long: `Print the registers of every received packet of one or more Victron devices, one value per line, until ctrl+c is pressed.
The stream of a device ends when no packet that can be decoded is received in time; the other devices continue.
` + addressKeyHelp,
		Args: cobra.MinimumNArgs(1),
		RunE: runVebleStream,
	}

	addRegisterFlag(cmd)
	addTimeoutFlag(cmd)
	return cmd
}

func addTimeoutFlag(cmd *cobra.Command) {
	cmd.Flags().Duration("timeout", registerapi.DefaultAdvertisementTimeout,
		"Longest time to wait for a packet that can be decoded.")
}

// vebleRegisterConfig returns the config shared by fetchall and stream. Recoverable errors are written to errW.
func vebleRegisterConfig(cmd *cobra.Command, p addrkey.Pair, errW io.Writer) registerapi.BleConfig {
	registers, _ := cmd.Flags().GetStringSlice("register")

	cfg := registerapi.DefaultBleConfig()
	cfg.Address = p.Address
	cfg.EncryptionKey = p.Key
	cfg.AdvertisementTimeout, _ = cmd.Flags().GetDuration("timeout")
	cfg.DebugLogger = getLogger(cmd)
	cfg.RegisterFilter = registerFilter(registers)
	cfg.OnRecoverableError = func(err error) { printNowF(errW, "%s: error: %s", p.Address, err) }
	return cfg
}

func runVebleFetchall(cmd *cobra.Command, args []string) error {
	jsonOut, _ := cmd.Flags().GetBool("json")

	pairs, err := parsePairs(args)
	if err != nil {
		return err
	}
	cfg := vebleRegisterConfig(cmd, pairs[0], os.Stderr)

	ctx, mux, stop, err := startScan(cmd, scanOptions{})
	if err != nil {
		return err
	}
	defer stop()

	_, _ = fmt.Fprintln(os.Stderr, "Waiting for a packet. Press ctrl+c to abort...")
	return fetchBleRegisters(ctx, mux, cfg, os.Stdout, jsonOut)
}

// fetchBleRegisters writes the registers of the next packet that can be decoded to w.
func fetchBleRegisters(
	ctx context.Context,
	mux registerapi.BleMux,
	cfg registerapi.BleConfig,
	w io.Writer,
	jsonOut bool,
) error {
	device, err := registerapi.NewBle(cfg, mux)
	if err != nil {
		return fmt.Errorf("cannot create device %s: %w", cfg.Address, err)
	}

	values, err := device.FetchAll(ctx)
	if err != nil {
		return fmt.Errorf("cannot fetch registers of %s: %w", cfg.Address, err)
	}
	for _, v := range values.GetList() {
		printRegister(w, jsonOut, false, cfg.Address, v)
	}
	return nil
}

func runVebleStream(cmd *cobra.Command, args []string) error {
	jsonOut, _ := cmd.Flags().GetBool("json")

	pairs, err := parsePairs(args)
	if err != nil {
		return err
	}
	cfgs := make([]registerapi.BleConfig, 0, len(pairs))
	for _, p := range pairs {
		cfg := vebleRegisterConfig(cmd, p, os.Stderr)
		cfg.OnConnect = func(pr veproduct.Product) {
			printNowF(os.Stderr, "%s: connected to %s", p.Address, productName(pr))
		}
		cfgs = append(cfgs, cfg)
	}

	ctx, mux, stop, err := startScan(cmd, scanOptions{})
	if err != nil {
		return err
	}
	defer stop()

	_, _ = fmt.Fprintln(os.Stderr, "Showing received registers. Press ctrl+c to abort...")
	return streamBleRegisters(ctx, mux, cfgs, os.Stdout, os.Stderr, jsonOut)
}

// streamBleRegisters writes the registers of all devices to w until ctx is done or the streams of all devices have ended.
// The error that ends the stream of a single device is written to errW.
func streamBleRegisters(
	ctx context.Context,
	mux registerapi.BleMux,
	cfgs []registerapi.BleConfig,
	w, errW io.Writer,
	jsonOut bool,
) error {
	devices := make([]*registerapi.BleDevice, 0, len(cfgs))
	for _, cfg := range cfgs {
		device, err := registerapi.NewBle(cfg, mux)
		if err != nil {
			return fmt.Errorf("cannot create device %s: %w", cfg.Address, err)
		}
		devices = append(devices, device)
	}

	var wg sync.WaitGroup
	for i, device := range devices {
		address := cfgs[i].Address
		wg.Go(func() {
			err := device.Stream(ctx, registerPrinter(w, jsonOut, len(cfgs) > 1, address))
			if ctx.Err() == nil {
				printNowF(errW, "%s: stream ended: %s", address, err)
			}
		})
	}
	wg.Wait()

	if ctx.Err() != nil {
		return ctxError(ctx)
	}
	return errors.New("the streams of all devices have ended")
}
