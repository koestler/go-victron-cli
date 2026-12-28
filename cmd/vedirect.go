package cmd

import (
	"fmt"
	"log"
	"os"

	"github.com/koestler/go-victron/registerapi"
	"github.com/koestler/go-victron/vedirect"
	"github.com/spf13/cobra"
	"github.com/tarm/serial"
)

// newVedirectCmd returns the command to access VE.Direct devices.
func newVedirectCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "vedirect",
		Short: "Interact with Victron devices over VE.Direct.",
		Long:  `Can list the connected VE.Direct to USB cables and read the registers of a Victron device connected to a serial port.`,
		// makes unknown subcommands an error; without Run, cobra shows the help and exits with 0
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}

	cmd.AddCommand(newVedirectDiscoverCmd())
	cmd.AddCommand(newVedirectFetchallCmd())
	cmd.AddCommand(newVedirectStreamCmd())
	return cmd
}

func openPort(name string) (*serial.Port, error) {
	return serial.OpenPort(&serial.Config{
		Name:        name,
		Baud:        vedirect.BaudRate,
		ReadTimeout: vedirect.ReadTimeout,
	})
}

func vedirectConfig(cmd *cobra.Command) vedirect.Config {
	cfg := vedirect.DefaultConfig()
	if verbose, err := cmd.Flags().GetBool("verbose"); err == nil && verbose {
		cfg.DebugLogger = log.Default()
	}
	return cfg
}

func addIoLogFlag(cmd *cobra.Command) {
	cmd.Flags().StringP("io-log", "i", "",
		"File to append an input/output log to. This is useful to create unit tests.")
}

// openVedirectDevice opens the serial device and, if requested, the io log. It does not communicate with the device yet.
// cfg.Vedirect is set according to the flags of cmd. The returned stop func closes the port and the io log.
func openVedirectDevice(
	cmd *cobra.Command,
	cfg registerapi.VedirectConfig,
	name string,
) (device *registerapi.VedirectDevice, stop func(), err error) {
	cfg.Vedirect = vedirectConfig(cmd)

	closeIoLog := func() {}
	if ioLog, _ := cmd.Flags().GetString("io-log"); ioLog != "" {
		fl, err := vedirect.NewFileLogger(ioLog)
		if err != nil {
			return nil, nil, err
		}
		cfg.Vedirect.IoLogger = fl
		closeIoLog = func() {
			if err := fl.Close(); err != nil {
				_, _ = fmt.Fprintf(os.Stderr, "cannot close io log: %s\n", err)
			}
		}
	}

	port, err := openPort(name)
	if err != nil {
		closeIoLog()
		return nil, nil, fmt.Errorf("cannot open port %s: %w", name, err)
	}
	stop = func() {
		_ = port.Close()
		closeIoLog()
	}

	device, err = registerapi.NewVedirect(cfg, port)
	if err != nil {
		stop()
		return nil, nil, fmt.Errorf("cannot create device: %w", err)
	}
	return device, stop, nil
}
