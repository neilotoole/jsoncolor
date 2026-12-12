//go:build goexperiment.jsonv2

// Command v2-colormarshaler prints a value whose strings look alike in JSON
// but differ in Go type, so each takes its own color.
package main

import (
	"bufio"
	"encoding/json/jsontext"
	"log"
	"net/netip"
	"os"
	"time"

	json "github.com/neilotoole/jsoncolor/v2"
)

func main() {
	stamp := time.Date(2026, time.December, 12, 18, 30, 0, 0, time.UTC)
	value := struct {
		Time   time.Time  `json:"time"`
		Text   string     `json:"text"`
		Digest []byte     `json:"digest"`
		Addr   netip.Addr `json:"addr"`
	}{
		Time:   stamp,
		Text:   stamp.Format(time.RFC3339Nano),
		Digest: []byte("jsoncolor"),
		Addr:   netip.MustParseAddr("192.0.2.1"),
	}

	palette := json.DefaultColors()
	palette.Time = json.Color("\x1b[35m")          // Magenta.
	palette.String = json.Color("\x1b[32m")        // Green.
	palette.Bytes = json.Color("\x1b[36m")         // Cyan.
	palette.TextMarshaler = json.Color("\x1b[33m") // Yellow.
	m := json.NewColorMarshaler(palette)

	// The colors come from the Go types, so a buffered writer keeps them.
	out := bufio.NewWriter(os.Stdout)
	if err := m.MarshalWrite(out, value, jsontext.WithIndent("  ")); err != nil {
		log.Fatal(err)
	}
	if err := out.WriteByte('\n'); err != nil {
		log.Fatal(err)
	}
	if err := out.Flush(); err != nil {
		log.Fatal(err)
	}
}
