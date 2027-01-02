package cmd

import (
	"fmt"
	"os"
	"time"

	"github.com/koestler/go-victron/registerapi"
	"github.com/koestler/go-victron/veproduct"
	"github.com/spf13/cobra"
)

// newVedirectFetchallCmd returns the command to fetch all registers once.
func newVedirectFetchallCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "fetchall DEVICE",
		Short: "Fetch all registers of a VE.Direct device once.",
		Long: `Connect to the VE.Direct device at the given serial device (exactly one), e.g. /dev/ttyUSB0, and identify its product.
Then fetch all registers known for this product once and print one value per line.`,
		Args: cobra.ExactArgs(1),
		RunE: runVedirectFetchall,
	}

	addRegisterFlag(cmd)
	addIoLogFlag(cmd)
	return cmd
}

// newVedirectStreamCmd returns the command to poll all registers continuously.
func newVedirectStreamCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "stream DEVICE",
		Short: "Continuously show the registers of a VE.Direct device.",
		Long: `Connect to the VE.Direct device at the given serial device (exactly one), e.g. /dev/ttyUSB0, and identify its product.
Then poll all registers known for this product and print one value per line until ctrl+c is pressed or the device is lost.
Registers that never change, such as the serial number, are only read once at the start.`,
		Args: cobra.ExactArgs(1),
		RunE: runVedirectStream,
	}

	addRegisterFlag(cmd)
	addIoLogFlag(cmd)
	cmd.Flags().Duration("poll-interval", registerapi.DefaultPollInterval,
		"Time between the starts of two poll cycles. A cycle that takes longer is followed immediately by the next one.")
	return cmd
}

// vedirectRegisterConfig returns the config shared by fetchall and stream.
func vedirectRegisterConfig(cmd *cobra.Command, name string) registerapi.VedirectConfig {
	registers, _ := cmd.Flags().GetStringSlice("register")

	cfg := registerapi.DefaultVedirectConfig()
	cfg.RegisterFilter = registerFilter(registers)
	cfg.OnRecoverableError = func(err error) { printNowF(os.Stderr, "%s: error: %s", name, err) }
	return cfg
}

func runVedirectFetchall(cmd *cobra.Command, args []string) error {
	jsonOut, _ := cmd.Flags().GetBool("json")
	name := args[0]

	time0 := time.Now()
	device, stop, err := openVedirectDevice(cmd, vedirectRegisterConfig(cmd, name), name)
	if err != nil {
		return err
	}
	defer stop()

	time1 := time.Now()
	values, err := device.FetchAll(cmd.Context())
	if err != nil {
		return fmt.Errorf("cannot fetch registers of %s: %w", name, err)
	}
	time2 := time.Now()

	list := values.GetList()
	for _, v := range list {
		printRegister(os.Stdout, jsonOut, false, name, v)
	}
	_, _ = fmt.Fprintf(os.Stderr, "fetched %d registers, initialization took: %s, fetching took: %s\n",
		len(list), time1.Sub(time0), time2.Sub(time1))
	return nil
}

func runVedirectStream(cmd *cobra.Command, args []string) error {
	jsonOut, _ := cmd.Flags().GetBool("json")
	name := args[0]

	start := time.Now()
	cfg := vedirectRegisterConfig(cmd, name)
	cfg.PollInterval, _ = cmd.Flags().GetDuration("poll-interval")
	cfg.OnConnect = func(p veproduct.Product) {
		printNowF(os.Stderr, "%s: connected to %s, took: %s", name, p, time.Since(start))
	}

	device, stop, err := openVedirectDevice(cmd, cfg, name)
	if err != nil {
		return err
	}
	defer stop()

	err = device.Stream(cmd.Context(), registerPrinter(os.Stdout, jsonOut, false, name))
	if cmd.Context().Err() != nil {
		return ctxError(cmd.Context())
	}
	return fmt.Errorf("stream of %s ended: %w", name, err)
}
