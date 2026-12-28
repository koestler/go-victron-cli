package cmd

import (
	"slices"

	"github.com/koestler/go-victron/veregister"
	"github.com/spf13/cobra"
)

func addRegisterFlag(cmd *cobra.Command) {
	cmd.Flags().StringSliceP("register", "r", nil,
		"Only show the register with this exact name. Can be repeated or comma separated. (default all registers)")
}

// registerFilter returns a filter that accepts the registers with the given names, or all registers if there are none.
func registerFilter(names []string) func(veregister.Register) bool {
	return func(r veregister.Register) bool {
		return len(names) == 0 || slices.Contains(names, r.Name())
	}
}
