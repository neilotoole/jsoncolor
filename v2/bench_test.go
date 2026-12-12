//go:build goexperiment.jsonv2

package json_test

import (
	"bytes"
	"encoding/json/jsontext"
	stdjson "encoding/json/v2"
	"testing"
	"time"

	"github.com/neilotoole/jsoncolor"
	json "github.com/neilotoole/jsoncolor/v2"
)

// BenchmarkColorMarshal compares the colored bytes of a value from:
//
//   - stdlib: plain encoding/json/v2, for reference,
//   - writer: stdlib through a ColorWriter, which colors by token,
//   - marshaler: a ColorMarshaler, which also colors by Go type,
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
	for _, format := range []struct {
		name   string
		indent string
	}{{"compact", ""}, {"indented", "  "}} {
		var opts []json.Options
		if format.indent != "" {
			opts = append(opts, jsontext.WithIndent(format.indent))
		}
		m := json.NewColorMarshaler(palette)
		for _, impl := range []struct {
			name    string
			marshal func() ([]byte, error)
		}{
			{"stdlib", func() ([]byte, error) { return stdjson.Marshal(rows, opts...) }},
			{"writer", func() ([]byte, error) {
				var out bytes.Buffer
				err := stdjson.MarshalWrite(json.NewColorWriter(&out, palette), rows, opts...)
				return out.Bytes(), err
			}},
			{"marshaler", func() ([]byte, error) { return m.Marshal(rows, opts...) }},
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
