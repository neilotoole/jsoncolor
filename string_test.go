package jsoncolor_test

import (
	"strings"
	"testing"

	"github.com/neilotoole/jsoncolor"
)

// BenchmarkEncodeString measures string encoding on its own: plain ASCII,
// multibyte text, escape-heavy text and invalid UTF-8, each with and without
// HTML escaping. With -benchtime=100ms its ten cases take about a second, so
// it suits quick before/after comparisons of the string encoder; see
// scripts/benchcmp.sh.
func BenchmarkEncodeString(b *testing.B) {
	inputs := []struct {
		name string
		s    string
	}{
		{"ascii_short", "hello"},
		{"ascii_long", strings.Repeat("the quick brown fox jumps over the lazy dog ", 24)},
		{"multibyte", strings.Repeat("日本語のテキスト, ünïcödé, emoji 😀 ", 16)},
		{"escapes", strings.Repeat("<a href=\"x\">\t\"quoted\" & \\back\\</a>\n", 16)},
		{"invalid_utf8", strings.Repeat("valid text \xff\xfe broken \xc3 bytes ", 16)},
	}
	flagSets := []struct {
		name  string
		flags jsoncolor.AppendFlags
	}{
		{"html", jsoncolor.EscapeHTML},
		{"nohtml", 0},
	}

	for _, in := range inputs {
		for _, fs := range flagSets {
			b.Run(in.name+"/"+fs.name, func(b *testing.B) {
				b.ReportAllocs()
				b.SetBytes(int64(len(in.s)))
				buf := make([]byte, 0, 4*len(in.s)+16)
				var v interface{} = in.s // box once, so only the encoder is measured
				var err error
				for b.Loop() {
					if buf, err = jsoncolor.Append(buf[:0], v, fs.flags, nil, nil); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
