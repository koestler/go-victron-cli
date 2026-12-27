package cmd

import (
	"context"
	"fmt"
	"os"

	"github.com/koestler/go-victron-cli/pkg/veserial"
	"github.com/koestler/go-victron/registerapi"
	"github.com/koestler/go-victron/vedirect"
	"github.com/koestler/go-victron/veproduct"
	"github.com/spf13/cobra"
	"github.com/tarm/serial"

	"log"
	"time"
)

// vedirectCmd defines the command to access VE.Direct devices
var vedirectCmd = &cobra.Command{
	Use:   "vedirect",
	Short: "Connect to VE.Direct device.",
	Long: `Connect to VE.Direct device, sends a ping, gets the device id and uses it to get the product type.
Then it uses the register list to fetch all known registers and outputs its values.`,
	Run: runVedirect,
}

var discoverCmd = &cobra.Command{
	Use:   "discover",
	Short: "List all VE.Direct to USB cables.",
	Long: `List the serial devices of all connected VE.Direct to USB cables, one per line.
Each cable is opened to report the product and firmware version of the connected VE.Direct device.
On Linux, the stable /dev/serial/by-id path is printed if available. Only supported on Linux and macOS.`,
	Args: cobra.NoArgs,
	Run:  runDiscovery,
}

func init() {
	vedirectCmd.AddCommand(discoverCmd)
	rootCmd.AddCommand(vedirectCmd)
	vedirectCmd.Flags().StringP("device", "d", "", "Serial device to connect to. E.g. /dev/ttyUSB0")
	_ = vedirectCmd.MarkFlagRequired("device")

	vedirectCmd.Flags().StringP(
		"io-log", "i", "",
		"File to write an input/output log to. This is useful to create unit tests.",
	)
}

func openPort(name string) (*serial.Port, error) {
	return serial.OpenPort(&serial.Config{
		Name:        name,
		Baud:        vedirect.BaudRate,
		ReadTimeout: vedirect.ReadTimeout,
	})
}

func runDiscovery(cmd *cobra.Command, _ []string) {
	cfg := vedirect.DefaultConfig()
	if verbose, err := cmd.Flags().GetBool("verbose"); err == nil && verbose {
		cfg.DebugLogger = log.Default()
	}

	devices, err := veserial.List()
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "error discovering devices:", err)
		os.Exit(2)
	}
	if len(devices) == 0 {
		_, _ = fmt.Fprintln(os.Stderr, "error: no devices found")
		os.Exit(2)
	}
	for _, d := range devices {
		product, firmware, err := identify(cmd.Context(), cfg, d)
		if err != nil {
			fmt.Printf("device=%s, error=%s\n", d, err)
			continue
		}
		fmt.Printf("device=%s, product=%s, firmware=%s\n", d, product, firmware)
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

func runVedirect(cmd *cobra.Command, args []string) {
	cfg := registerapi.DefaultVedirectConfig()

	if verbose, err := cmd.Flags().GetBool("verbose"); err == nil && verbose {
		cfg.Vedirect.DebugLogger = log.Default()
	}

	if ioLog, err := cmd.Flags().GetString("io-log"); err == nil && ioLog != "" {
		fl, err := vedirect.NewFileLogger(ioLog)
		if err != nil {
			fmt.Printf("error creating io log file: %s\n", err)
			return
		}
		defer fl.Close() //nolint:errcheck
		cfg.Vedirect.IoLogger = fl
	}

	time0 := time.Now()
	serialDevice := cmd.Flag("device").Value.String()
	port, err := openPort(serialDevice)
	if err != nil {
		fmt.Printf("error opening port %s: %s\n", serialDevice, err)
		return
	}
	defer port.Close() //nolint:errcheck

	device, err := registerapi.NewVedirect(cfg, port)
	if err != nil {
		fmt.Printf("error creating device: %s\n", err)
		return
	}

	time1 := time.Now()

	values, err := device.FetchAll(cmd.Context())
	if err != nil {
		fmt.Printf("error fetching registers: %s\n", err)
		return
	}

	time2 := time.Now()

	list := values.GetList()

	fmt.Printf("fetched %d registers, initialization took: %s, fetching took: %s\n",
		len(list),
		time1.Sub(time0),
		time2.Sub(time1),
	)

	for _, l := range list {
		fmt.Println(l)
	}
}
