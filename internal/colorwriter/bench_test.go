//go:build goexperiment.jsonv2

package colorwriter_test

import (
	"bufio"
	"bytes"
	"encoding/json/jsontext"
	stdjson "encoding/json/v2"
	"io"
	"os"
	"testing"

	"github.com/neilotoole/jsoncolor"
	"github.com/neilotoole/jsoncolor/internal/colorwriter"
	json "github.com/neilotoole/jsoncolor/internal/v2"
)

func BenchmarkColorWrite(b *testing.B) {
	benchmarkColorCases(b, func(b *testing.B, value any, opts stdjson.Options, plainSize int) {
		palette := jsoncolor.DefaultColors()
		withColors := json.JoinOptions(opts, json.WithColors(palette))
		writeA := func(w io.Writer) func() error {
			out := colorwriter.New(w, palette)
			return func() error { return stdjson.MarshalWrite(out, value, opts) }
		}
		for _, impl := range []struct {
			name  string
			setup func(io.Writer) func() error
		}{
			{"A", writeA},
			{"A-buffered", func(w io.Writer) func() error {
				buf := bufio.NewWriterSize(w, 4096)
				write := writeA(buf)
				return func() error {
					if err := write(); err != nil {
						return err
					}
					return buf.Flush()
				}
			}},
			{"D", func(w io.Writer) func() error {
				return func() error { return json.MarshalWrite(w, value, withColors) }
			}},
		} {
			for _, sink := range []string{"discard", "devnull"} {
				b.Run("sink="+sink+"/impl="+impl.name, func(b *testing.B) {
					var counts writeCounts
					if err := impl.setup(&counts)(); err != nil {
						b.Fatal(err)
					}

					dst := io.Discard
					if sink == "devnull" {
						file, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
						if err != nil {
							b.Fatal(err)
						}
						defer file.Close()
						dst = file
					}
					write := impl.setup(dst)
					b.SetBytes(int64(plainSize))
					for b.Loop() {
						if err := write(); err != nil {
							b.Fatal(err)
						}
					}
					b.ReportMetric(float64(counts.writes), "writes/op")
					b.ReportMetric(float64(counts.bytes), "output-B/op")
				})
			}
		}
	})
}

func BenchmarkColorBytes(b *testing.B) {
	benchmarkColorCases(b, func(b *testing.B, value any, opts stdjson.Options, plainSize int) {
		palette := jsoncolor.DefaultColors()
		withColors := json.JoinOptions(opts, json.WithColors(palette))
		for _, impl := range []struct {
			name    string
			marshal func() ([]byte, error)
		}{
			{"A", func() ([]byte, error) {
				var out bytes.Buffer
				err := stdjson.MarshalWrite(colorwriter.New(&out, palette), value, opts)
				return out.Bytes(), err
			}},
			{"D", func() ([]byte, error) { return json.Marshal(value, withColors) }},
		} {
			b.Run("impl="+impl.name, func(b *testing.B) {
				out, err := impl.marshal()
				if err != nil {
					b.Fatal(err)
				}
				b.SetBytes(int64(plainSize))
				for b.Loop() {
					if _, err := impl.marshal(); err != nil {
						b.Fatal(err)
					}
				}
				b.ReportMetric(float64(len(out)), "output-B/op")
			})
		}
	})
}

func benchmarkColorCases(b *testing.B, run func(*testing.B, any, stdjson.Options, int)) {
	type row struct {
		ID      int      `json:"id"`
		Service string   `json:"service"`
		Healthy bool     `json:"healthy"`
		Latency float64  `json:"latencyMs"`
		Tags    []string `json:"tags"`
		Message string   `json:"message"`
	}
	report := row{1, "payments", true, 12.5, []string{"west", "prod"}, `loaded "café"`}
	rows := make([]row, 1024)
	for i := range rows {
		rows[i] = report
		rows[i].ID = i + 1
		rows[i].Latency += float64(i) / 8
	}
	for _, payload := range []struct {
		name  string
		value any
	}{{"report", report}, {"rows-1024", rows}} {
		for _, format := range []struct {
			name   string
			indent stdjson.Options
		}{{"compact", nil}, {"indented", jsontext.WithIndent("  ")}} {
			b.Run("payload="+payload.name+"/format="+format.name, func(b *testing.B) {
				opts := stdjson.JoinOptions(stdjson.Deterministic(true), format.indent)
				plain, err := stdjson.Marshal(payload.value, opts)
				if err != nil {
					b.Fatal(err)
				}
				run(b, payload.value, opts, len(plain))
			})
		}
	}
}

type writeCounts struct{ writes, bytes int }

func (w *writeCounts) Write(p []byte) (int, error) {
	w.writes++
	w.bytes += len(p)
	return len(p), nil
}
