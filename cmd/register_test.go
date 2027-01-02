package cmd

import (
	"testing"

	"github.com/koestler/go-victron/veconst"
	"github.com/koestler/go-victron/veregister"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRegisterFilter(t *testing.T) {
	all, err := veregister.GetBleRegisterListByRecordType(veconst.BleSolarCharger)
	require.NoError(t, err)

	var allNames []string
	for _, r := range all.GetRegisters() {
		allNames = append(allNames, r.Name())
	}

	tests := []struct {
		name string
		args []string
		want []string
	}{
		{"none", nil, allNames},
		{"one", []string{"-r", "PanelPower"}, []string{"PanelPower"}},
		{"comma separated", []string{"-r", "PanelPower,State"}, []string{"PanelPower", "State"}},
		{"repeated", []string{"-r", "PanelPower", "--register", "State"}, []string{"PanelPower", "State"}},
		{"unknown is ignored", []string{"-r", "PanelPower,Nope"}, []string{"PanelPower"}},
		{"only unknown", []string{"-r", "Nope"}, []string{}},
		{"exact match", []string{"-r", "panelpower,Panel"}, []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := &cobra.Command{}
			addRegisterFlag(cmd)
			require.NoError(t, cmd.ParseFlags(tt.args))
			names, err := cmd.Flags().GetStringSlice("register")
			require.NoError(t, err)

			filter := registerFilter(names)
			var got []string
			for _, r := range all.GetRegisters() {
				if filter(r) {
					got = append(got, r.Name())
				}
			}
			assert.ElementsMatch(t, tt.want, got)
		})
	}
}
