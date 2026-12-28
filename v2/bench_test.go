//go:build goexperiment.jsonv2

package json_test

import (
	"bytes"
	"encoding/json/jsontext"
	stdjson2 "encoding/json/v2"
	"testing"
	"time"

	"github.com/neilotoole/jsoncolor"
	"github.com/neilotoole/jsoncolor/internal/colorwriter"
	jsoncolor2 "github.com/neilotoole/jsoncolor/v2"
)

// BenchmarkColorMarshal compares the colored bytes of a value from:
//
//   - stdlib: plain encoding/json/v2, for reference,
//   - writer: stdlib through the internal color writer, which colors by token,
//   - v2: Marshal with WithColors, which also colors by Go type,
//   - v1: jsoncolor v1's encoder, which also colors by Go type.
func BenchmarkColorMarshal(b *testing.B) {
	type row struct {
		ID      int       `json:"id"`
		Service string    `json:"service"`
		Healthy bool      `json:"healthy"`
		Latency float64   `json:"latencyMs"`
		Tags    []string  `json:"tags"`
		At      time.Time `json:"at"`
		Digest  []byte    `json:"digest"`
	}
	start := time.Date(2026, time.December, 12, 18, 30, 0, 0, time.UTC)
	rows := make([]row, 1024)
	for i := range rows {
		rows[i] = row{i + 1, "payments", true, 12.5 + float64(i)/8, []string{"west", "prod"},
			start.Add(time.Duration(i) * time.Second), []byte{byte(i), 1, 2, 3}}
	}
	palette := jsoncolor.DefaultColors()
	colorOpt := jsoncolor2.WithColors(jsoncolor2.DefaultColors())
	for _, format := range []struct {
		name   string
		indent string
	}{{"compact", ""}, {"indented", "  "}} {
		var opts []jsoncolor2.Options
		if format.indent != "" {
			opts = append(opts, jsontext.WithIndent(format.indent))
		}
		coloredOpts := append([]jsoncolor2.Options{colorOpt}, opts...)
		for _, impl := range []struct {
			name    string
			marshal func() ([]byte, error)
		}{
			{"stdlib", func() ([]byte, error) { return stdjson2.Marshal(rows, opts...) }},
			{"writer", func() ([]byte, error) {
				var out bytes.Buffer
				err := stdjson2.MarshalWrite(colorwriter.New(&out, palette), rows, opts...)
				return out.Bytes(), err
			}},
			{"v2", func() ([]byte, error) { return jsoncolor2.Marshal(rows, coloredOpts...) }},
			{"v1", func() ([]byte, error) {
				var out bytes.Buffer
				enc := jsoncolor.NewEncoder(&out)
				enc.SetColors(palette)
				enc.SetIndent("", format.indent)
				err := enc.Encode(rows)
				return out.Bytes(), err
			}},
		} {
			b.Run("format="+format.name+"/impl="+impl.name, func(b *testing.B) {
				for b.Loop() {
					if _, err := impl.marshal(); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
