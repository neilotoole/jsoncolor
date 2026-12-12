//go:build goexperiment.jsonv2

package main

import (
	"encoding/json/jsontext"
	"io"
	"log"
	"os"
	"time"

	json "github.com/neilotoole/jsoncolor/v2"
)

func main() {
	stamp := time.Date(2026, time.December, 12, 18, 30, 0, 0, time.UTC)
	value := struct {
		Time time.Time `json:"time"`
		Text string    `json:"text"`
	}{Time: stamp, Text: stamp.Format(time.RFC3339Nano)}

	palette := json.DefaultColors()
	palette.Time = json.Color("\x1b[35m")   // Magenta.
	palette.String = json.Color("\x1b[32m") // Green.
	out := json.NewColorWriter(os.Stdout, palette)

	if err := json.MarshalWrite(out, value, jsontext.WithIndent("  ")); err != nil {
		log.Fatal(err)
	}
	if _, err := io.WriteString(out, "\n"); err != nil {
		log.Fatal(err)
	}
}
