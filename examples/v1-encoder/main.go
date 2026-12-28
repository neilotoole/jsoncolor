// Command v1-encoder shows jsoncolor, the encoding/json API: it prints a
// value plain, then colored, with jsoncolor's Encoder. See examples/v2-marshal
// for the same value and palette with jsoncolor/v2: for this value, the two
// print the same output.
package main

import (
	"log"
	"net/netip"
	"os"
	"time"

	"github.com/neilotoole/jsoncolor"
	"github.com/neilotoole/jsoncolor/colors"
)

func main() {
	stamp := time.Date(2026, time.December, 12, 18, 30, 0, 0, time.UTC)
	value := struct {
		Time   time.Time  `json:"time"`
		Text   string     `json:"text"`
		Digest []byte     `json:"digest"`
		Addr   netip.Addr `json:"addr"`
	}{stamp, stamp.Format(time.RFC3339Nano), []byte("jsoncolor"), netip.MustParseAddr("192.0.2.1")}

	palette := jsoncolor.DefaultPalette()
	palette.Time = colors.SGR(35)          // Magenta.
	palette.String = colors.SGR(32)        // Green.
	palette.Bytes = colors.SGR(36)         // Cyan.
	palette.TextMarshaler = colors.SGR(33) // Yellow.

	// Without a palette, the Encoder writes plain JSON, as encoding/json does.
	plain := jsoncolor.NewEncoder(os.Stdout)
	plain.SetIndent("", "  ")
	if err := plain.Encode(value); err != nil {
		log.Fatal(err)
	}

	// With a palette, it colors by type: time, text, digest, and addr each
	// differ.
	colored := jsoncolor.NewEncoder(os.Stdout)
	colored.SetIndent("", "  ")
	colored.SetPalette(palette)
	if err := colored.Encode(value); err != nil {
		log.Fatal(err)
	}
}
