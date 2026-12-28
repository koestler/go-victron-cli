package cmd

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"
)

// rootCmd represents the base command when called without any subcommands
var rootCmd = &cobra.Command{
	Use:   "go-victron-cli",
	Short: "Simple CLI for the go-victron library",
	Long: `This is a simple command line interface to connect to Victron devices over VE.Direct or via BLE.
It is mainly intended to be used for debugging and testing purposes.`,
	PersistentPreRun: func(cmd *cobra.Command, _ []string) {
		// the arguments are valid at this point: do not print the usage on runtime errors
		cmd.SilenceUsage = true
	},
}

// exitCodeError is used for all errors, including invalid arguments.
const exitCodeError = 2

// Execute runs the command given on the command line. Its context is cancelled by SIGINT / SIGTERM.
// The process exits with exitCodeError if the command returns an error, which cobra prints to stderr.
func Execute() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	// restore the default behaviour after the first signal, so a second one kills a hanging process
	context.AfterFunc(ctx, stop)

	err := rootCmd.ExecuteContext(ctx)
	stop()
	if err != nil {
		os.Exit(exitCodeError)
	}
}

func init() {
	rootCmd.PersistentFlags().BoolP("verbose", "v", false, "Enable debug log output.")
	rootCmd.PersistentFlags().BoolP("json", "j", false,
		"Print one json object per line to stdout; all other messages go to stderr.")
}
