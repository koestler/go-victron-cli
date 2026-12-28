package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/koestler/go-victron-cli/pkg/veserial"
	"github.com/koestler/go-victron/vedirect"
	"github.com/koestler/go-victron/veproduct"
	"github.com/spf13/cobra"
)

// newVedirectDiscoverCmd returns the command to list the VE.Direct to USB cables.
func newVedirectDiscoverCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "discover",
		Short: "List all VE.Direct to USB cables.",
		Long: `List the serial devices of all connected VE.Direct to USB cables, one per line.
Each cable is opened to report the product and firmware version of the connected VE.Direct device.
On Linux, the stable /dev/serial/by-id path is printed if available. Only supported on Linux and macOS.`,
		Args: cobra.NoArgs,
		RunE: runVedirectDiscover,
	}
}

func runVedirectDiscover(cmd *cobra.Command, _ []string) error {
	jsonOut, _ := cmd.Flags().GetBool("json")
	cfg := vedirectConfig(cmd)

	devices, err := veserial.List()
	if err != nil {
		return fmt.Errorf("cannot discover devices: %w", err)
	}
	if len(devices) == 0 {
		return errors.New("no devices found")
	}
	for _, d := range devices {
		product, firmware, err := identify(cmd.Context(), cfg, d)
		if cmd.Context().Err() != nil {
			return nil
		}
		printCable(os.Stdout, jsonOut, d, product, firmware, err)
	}
	return nil
}

// cableJSON is printed by vedirect discover --json.
type cableJSON struct {
	Device   string
	Product  string `json:",omitempty"`
	Firmware string `json:",omitempty"`
	Error    string `json:",omitempty"`
}

// printCable writes a single text or json line to w. product and firmware are ignored if err is set.
func printCable(w io.Writer, jsonOut bool, device, product, firmware string, err error) {
	switch {
	case jsonOut && err != nil:
		printJSON(w, cableJSON{Device: device, Error: err.Error()})
	case jsonOut:
		printJSON(w, cableJSON{Device: device, Product: product, Firmware: firmware})
	case err != nil:
		_, _ = fmt.Fprintf(w, "%s: error=%s\n", device, err)
	default:
		_, _ = fmt.Fprintf(w, "%s: product=%s, firmware=%s\n", device, product, firmware)
	}
}

// identify opens the serial device and asks the connected VE.Direct device for its product and firmware version.
func identify(ctx context.Context, cfg vedirect.Config, device string) (product, firmware string, err error) {
	port, err := openPort(device)
	if err != nil {
		return "", "", fmt.Errorf("error opening port: %w", err)
	}
	defer port.Close() //nolint:errcheck

	vd, err := vedirect.NewVedirect(port, cfg)
	if err != nil {
		return "", "", fmt.Errorf("error creating device: %w", err)
	}

	version, err := vd.FirmwareVersion(ctx)
	if err != nil {
		return "", "", fmt.Errorf("cannot get firmware version: %w", err)
	}

	deviceId, err := vd.GetDeviceId(ctx)
	if err != nil {
		return "", "", fmt.Errorf("cannot get device id: %w", err)
	}

	p := veproduct.Product(deviceId)
	if !p.Exists() {
		return fmt.Sprintf("unknown (0x%X)", deviceId), version.String(), nil
	}
	return p.String(), version.String(), nil
}
