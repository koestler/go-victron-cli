package cmd

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/koestler/go-victron/registerapi"
	"github.com/koestler/go-victron/veblerecord"
	"github.com/koestler/go-victron/veproduct"
)

// printNowF writes a line to w that starts with the current time followed by the formatted message.
// The line is written using a single Write call, so lines printed concurrently do not interleave.
func printNowF(w io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(w, "%s "+format+"\n", append([]any{time.Now().Format(time.RFC3339Nano)}, args...)...)
}

// printJSON writes v as a single json line to w using a single Write call.
func printJSON(w io.Writer, v any) {
	b, err := json.Marshal(v, veblerecord.JSONOptions)
	if err != nil {
		printNowF(os.Stderr, "error encoding json: %s", err)
		return
	}
	_, _ = w.Write(append(b, '\n'))
}

// registerJSON is the json format of a register value, identical for both transports.
type registerJSON struct {
	Time   time.Time
	Device string // serial device or bluetooth address as given on the command line
	Name   string
	Value  any
	Unit   string `json:",omitempty"`
}

// printRegister writes a register value of the device as a single text or json line to w.
// The text line only contains the device if textDevice is set, which is needed when several devices share the output.
// The json line always contains it.
func printRegister(w io.Writer, jsonOut, textDevice bool, device string, v registerapi.RegisterValue) {
	if !jsonOut {
		if textDevice {
			printNowF(w, "%s %s", device, v)
		} else {
			printNowF(w, "%s", v)
		}
		return
	}

	j := registerJSON{Time: time.Now(), Device: device, Name: v.Name(), Value: v.GenericValue()}
	switch v := v.(type) {
	case registerapi.NumberRegisterValue:
		j.Unit = v.Unit()
	case registerapi.FieldListValue:
		j.Value = v.CommaString() // field lists do not implement a marshal function
	}
	printJSON(w, j)
}

// registerPrinter returns a handler that passes every received value to printRegister.
func registerPrinter(w io.Writer, jsonOut, textDevice bool, device string) registerapi.ValueHandler {
	h := registerapi.DefaultValueHandler()
	h.Number = func(v registerapi.NumberRegisterValue) { printRegister(w, jsonOut, textDevice, device, v) }
	h.Text = func(v registerapi.TextRegisterValue) { printRegister(w, jsonOut, textDevice, device, v) }
	h.Enum = func(v registerapi.EnumRegisterValue) { printRegister(w, jsonOut, textDevice, device, v) }
	h.FieldList = func(v registerapi.FieldListValue) { printRegister(w, jsonOut, textDevice, device, v) }
	return h
}

// productName returns the name of the product, or its id if it is unknown to the library.
func productName(p veproduct.Product) string {
	if !p.Exists() {
		return fmt.Sprintf("unknown (0x%X)", uint16(p))
	}
	return p.String()
}
