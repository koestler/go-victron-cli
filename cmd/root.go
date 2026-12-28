package cmd

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"
)

// newRootCmd returns the base command including all subcommands.
func newRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "go-victron-cli",
		Short: "Simple CLI for the go-victron library",
		Long: `This is a simple command line interface to connect to Victron devices over VE.Direct or via BLE.
It is mainly intended to be used for debugging and testing purposes.`,
		PersistentPreRun: func(cmd *cobra.Command, _ []string) {
			// the arguments are valid at this point: do not print the usage on runtime errors
			cmd.SilenceUsage = true
		},
	}

	cmd.PersistentFlags().BoolP("verbose", "v", false, "Enable debug log output.")
	cmd.PersistentFlags().BoolP("json", "j", false,
		"Print one json object per line to stdout; all other messages go to stderr.")

	cmd.AddCommand(newVebleCmd())
	cmd.AddCommand(newVedirectCmd())
	return cmd
}

// exitCodeError is used for all errors, including invalid arguments.
const exitCodeError = 2

// Execute runs the command given on the command line. Its context is cancelled by SIGINT / SIGTERM.
// The process exits with exitCodeError if the command returns an error, which cobra prints to stderr.
func Execute() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	// restore the default behaviour after the first signal, so a second one kills a hanging process
	context.AfterFunc(ctx, stop)

	err := newRootCmd().ExecuteContext(ctx)
	stop()
	if err != nil {
		os.Exit(exitCodeError)
	}
}

// ctxError returns why ctx ended, or nil if it was a regular abort by the user.
func ctxError(ctx context.Context) error {
	if err := context.Cause(ctx); !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}
