//go:build goexperiment.jsonv2

// Command v2-colormarshaler shows plain and colored output using the same
// layout with stdlib's stdjson2.Marshal and jsoncolor's Marshal.
package main

import (
	"encoding/json/jsontext"
	stdjson2 "encoding/json/v2"
	"fmt"
	"log"
	"net/netip"
	"os"
	"time"

	jsoncolor2 "github.com/neilotoole/jsoncolor/v2"
)

func main() {
	stamp := time.Date(2026, time.December, 12, 18, 30, 0, 0, time.UTC)
	value := struct {
		Time   time.Time  `json:"time"`
		Text   string     `json:"text"`
		Digest []byte     `json:"digest"`
		Addr   netip.Addr `json:"addr"`
	}{stamp, stamp.Format(time.RFC3339Nano), []byte("jsoncolor"), netip.MustParseAddr("192.0.2.1")}

	palette := jsoncolor2.DefaultColors()
	palette.Time = jsoncolor2.Color("\x1b[35m")          // Magenta.
	palette.String = jsoncolor2.Color("\x1b[32m")        // Green.
	palette.Bytes = jsoncolor2.Color("\x1b[36m")         // Cyan.
	palette.TextMarshaler = jsoncolor2.Color("\x1b[33m") // Yellow.
	opts := stdjson2.JoinOptions(jsontext.WithIndent("  "), stdjson2.Deterministic(true))

	// Stdlib writes plain JSON with the shared layout.
	plain, err := stdjson2.Marshal(value, opts)
	if err != nil {
		log.Fatal(err)
	}
	if _, err := fmt.Fprintln(os.Stdout, string(plain)); err != nil {
		log.Fatal(err)
	}

	// jsoncolor's Marshal sees the Go values, so it colors by type, as
	// jsoncolor v1 does: time, text, digest, and addr each differ.
	typed, err := jsoncolor2.Marshal(value, opts, jsoncolor2.WithColors(palette))
	if err != nil {
		log.Fatal(err)
	}
	if _, err := fmt.Fprintln(os.Stdout, string(typed)); err != nil {
		log.Fatal(err)
	}
}
