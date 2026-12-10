package cmd

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"os"
	"os/signal"
	"syscall"

	"github.com/koestler/go-victron-cli/internal/vebleapi"
	"github.com/koestler/go-victron/veblerecord"
	"github.com/koestler/go-victron/veconst"
	"github.com/koestler/go-victron/velog"
	"github.com/spf13/cobra"
)

// vebleCmd defines the command to access BLE devices
var vebleCmd = &cobra.Command{
	Use:   "veble",
	Short: "Interact with Victron devices over bluetooth.",
	Long: `Can list Victron received devices and decrypt messages given the mac and decryption key.
On Linux, the hci0 device is accessed directly using a raw HCI socket. This requires root or the
CAP_NET_RAW and CAP_NET_ADMIN capabilities and takes exclusive control of the adapter (bluetoothd loses access while running).`,
}

func init() {
	decodeCmd.Flags().BoolP("print-registers", "r", false, "Print registers instead of json.")

	vebleCmd.AddCommand(scanCmd)
	vebleCmd.AddCommand(decodeCmd)
	rootCmd.AddCommand(vebleCmd)
}

var scanCmd = &cobra.Command{
	Use:   "scan",
	Short: "Scan for Victron devices.",
	Long:  "Scan for Victron devices and list them using the default bluetooth adapter.",
	Run:   runScan,
}

var decodeCmd = &cobra.Command{
	Use:   "decode",
	Short: "Decode all message from a specific Victron devices.",
	Long: `Decrypt and decode all messages from a specific Victron devices given their MAC address and encryption key.
Supply arguments in the form MAC=KEY as shown in the Victron Energy App. E.g. e675a31ea872=713f401f0b05beb18ec0937768162e4e
Instead of the MAC address, the advertised device name can be used.`,
	Args: cobra.MinimumNArgs(1),
	Run:  runDecode,
}

func getLogger(cmd *cobra.Command) velog.Logger {
	if verbose, err := cmd.Flags().GetBool("verbose"); err == nil && verbose {
		return velog.DefaultLogger{
			Prefix: "ble: ",
		}
	}

	return velog.NoOppLogger{}
}

func runScan(cmd *cobra.Command, _ []string) {
	debugLogger := getLogger(cmd)

	a, err := vebleapi.NewDefaultAdapter(veconst.BleManufacturerId, debugLogger)
	if err != nil {
		fmt.Println("error creating adapter:", err)
		os.Exit(2)
	}
	defer a.Close()

	seen := make(map[string]struct{})
	defaultListener := a.RegisterDefaultListener()
	defer defaultListener.End()
	go func() {
		for p := range defaultListener.Drain() {
			// print each device once; again if its name becomes known later
			k := p.Address() + "/" + p.Name()
			if _, ok := seen[k]; ok {
				continue
			}
			seen[k] = struct{}{}
			fmt.Printf("discovered : address=%s, RSSI=%d, name=%s\n", p.Address(), p.RSSI(), p.Name())
		}
	}()

	fmt.Println("Scanning for Victron devices. Press ctrl+c to abort...")
	waitForSignalOrAdapter(a)
}

// waitForSignalOrAdapter blocks until SIGINT / SIGTERM is received or the adapter stops scanning.
func waitForSignalOrAdapter(a *vebleapi.Adapter) {
	done := make(chan os.Signal, 1)
	signal.Notify(done, syscall.SIGINT, syscall.SIGTERM)
	select {
	case <-done:
	case <-a.Done():
		if err := a.Err(); err != nil {
			fmt.Println("error while scanning:", err)
		}
	}
}

func runDecode(cmd *cobra.Command, args []string) {
	debugLogger := getLogger(cmd)
	printRegister := false
	if v, err := cmd.Flags().GetBool("print-registers"); err == nil && v {
		printRegister = true
	}

	a, err := vebleapi.NewDefaultAdapter(veconst.BleManufacturerId, debugLogger)
	if err != nil {
		fmt.Println("error creating adapter:", err)
		os.Exit(2)
	}
	defer a.Close()

	seen := make(map[string]struct{})
	defaultListener := a.RegisterDefaultListener()
	defer defaultListener.End()
	go func() {
		for p := range defaultListener.Drain() {
			if _, ok := seen[p.Address()]; ok {
				continue
			}
			seen[p.Address()] = struct{}{}
			fmt.Printf("discovered unconfigured device: address=%s, RSSI=%d, name=%s\n", p.Address(), p.RSSI(), p.Name())
		}
	}()

	ctx, cancel := context.WithCancel(cmd.Context())

	for _, arg := range args {
		p, err := parseMacKeyPair(arg)
		if err != nil {
			fmt.Println("error parsing mac key pair:", err)
			os.Exit(2)
		}

		api := vebleapi.NewApi(a, p.name, p.key, debugLogger)

		go api.StreamRegisters(ctx, func(rssi int, registers veblerecord.Registers) {
			fmt.Printf("%s sent with RSSI=%d:\n", p.name, rssi)

			if printRegister {
				for _, r := range registers.NumberRegisters() {
					fmt.Printf("- %s\n", r)
				}
				for _, r := range registers.EnumRegisters() {
					fmt.Printf("- %s\n", r)
				}
				for _, r := range registers.FieldListRegisters() {
					fmt.Printf("- %s\n", r)
				}
			} else {
				j, err := json.Marshal(registers,
					jsontext.WithIndent("  "),
					json.WithMarshalers(nonFiniteAsNull),
				)
				if err != nil {
					fmt.Println("error encoding record:", err)
					return
				}
				fmt.Println(string(j))
			}
		}, func(err error) {
			fmt.Println("error:", err)
		})
	}

	fmt.Println("Showing received packets. Press ctrl+c to abort...")
	waitForSignalOrAdapter(a)
	cancel()
}

// nonFiniteAsNull encodes NaN and ±Inf as JSON null, since JSON cannot represent them.
var nonFiniteAsNull = json.JoinMarshalers(
	json.MarshalToFunc(func(enc *jsontext.Encoder, f float64) error {
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return enc.WriteToken(jsontext.Null)
		}
		return errors.ErrUnsupported
	}),
	json.MarshalToFunc(func(enc *jsontext.Encoder, f float32) error {
		if math.IsNaN(float64(f)) || math.IsInf(float64(f), 0) {
			return enc.WriteToken(jsontext.Null)
		}
		return errors.ErrUnsupported
	}),
)
