//go:build goexperiment.jsonv2

// Command v2-colormarshaler prints one value three ways, using Go's
// encoding/json/v2 alongside jsoncolor/v2: plain, colored by Go type, and
// colored by token.
package main

import (
	"bufio"
	"encoding/json/jsontext"
	jv2 "encoding/json/v2"
	"io"
	"log"
	"net/netip"
	"os"
	"time"

	json "github.com/neilotoole/jsoncolor/v2"
)

// Event encodes itself with stdlib's json/v2. Under a ColorMarshaler, its
// time still takes the Time color.
type Event struct{ At time.Time }

func (e Event) MarshalJSONTo(enc *jsontext.Encoder) error {
	return jv2.MarshalEncode(enc, map[string]time.Time{"at": e.At})
}

func main() {
	stamp := time.Date(2026, time.December, 12, 18, 30, 0, 0, time.UTC)
	value := struct {
		Time   time.Time  `json:"time"`
		Text   string     `json:"text"`
		Digest []byte     `json:"digest"`
		Addr   netip.Addr `json:"addr"`
		Event  Event      `json:"event"`
	}{
		Time:   stamp,
		Text:   stamp.Format(time.RFC3339Nano),
		Digest: []byte("jsoncolor"),
		Addr:   netip.MustParseAddr("192.0.2.1"),
		Event:  Event{At: stamp},
	}

	palette := json.DefaultColors()
	palette.Time = json.Color("\x1b[35m")          // Magenta.
	palette.String = json.Color("\x1b[32m")        // Green.
	palette.Bytes = json.Color("\x1b[36m")         // Cyan.
	palette.TextMarshaler = json.Color("\x1b[33m") // Yellow.
	m := json.NewColorMarshaler(palette)

	// Options built with stdlib work with both packages.
	layout := jv2.JoinOptions(jsontext.WithIndent("  "), jv2.Deterministic(true))

	// The colors come from the Go types, so a buffered writer keeps them.
	out := bufio.NewWriter(os.Stdout)
	for _, write := range []func(io.Writer) error{
		// Plain JSON from stdlib.
		func(w io.Writer) error { return jv2.MarshalWrite(w, value, layout) },
		// Colored by Go type: time, text, digest, and addr differ.
		func(w io.Writer) error { return m.MarshalWrite(w, value, layout) },
		// Stdlib through a color writer: colored by token, so every string
		// is green.
		func(w io.Writer) error {
			return jv2.MarshalWrite(json.NewColorWriter(w, palette), value, layout)
		},
	} {
		if err := write(out); err != nil {
			log.Fatal(err)
		}
		if err := out.WriteByte('\n'); err != nil {
			log.Fatal(err)
		}
	}
	if err := out.Flush(); err != nil {
		log.Fatal(err)
	}
}
