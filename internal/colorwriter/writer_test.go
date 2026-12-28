package colorwriter_test

import (
	"bufio"
	"bytes"
	"encoding/json/jsontext"
	stdjson2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/neilotoole/jsoncolor"
	"github.com/neilotoole/jsoncolor/colors"
	"github.com/neilotoole/jsoncolor/internal/colorwriter"
	jsoncolor2 "github.com/neilotoole/jsoncolor/v2"
)

func ExampleNew() {
	var out bytes.Buffer
	palette := &jsoncolor.Palette{Number: colors.Raw("\x1b[36m", colors.Reset)}
	cw := colorwriter.New(&out, palette)
	if err := stdjson2.MarshalWrite(cw, map[string]int{"count": 2}, jsontext.WithIndent("  ")); err != nil {
		panic(err)
	}
	fmt.Printf("%q\n", out.String())
	// Output:
	// "{\n  \"count\": \x1b[36m2\x1b[0m\n}"
}

func TestWriterAndOption(t *testing.T) {
	value := map[string]any{"time": time.Unix(0, 0).UTC(), "bytes": []byte{1, 2}, "count": 2}
	palette := &jsoncolor.Palette{
		Number: colors.Raw("\x1b[36m", colors.Reset), String: colors.Raw("\x1b[32m", colors.Reset),
		Time: colors.Raw("\x1b[35m", colors.Reset), Bytes: colors.Raw("\x1b[33m", colors.Reset),
	}
	opts := stdjson2.JoinOptions(jsontext.WithIndent("  "), stdjson2.Deterministic(true))

	// The writer sees only tokens, so time and bytes take the string color.
	var dst bytes.Buffer
	cw := colorwriter.New(&dst, palette)
	if err := stdjson2.MarshalWrite(cw, value, opts); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(dst.Bytes(), []byte("\x1b[32m\"AQI=\"\x1b[0m")) ||
		!bytes.Contains(dst.Bytes(), []byte("\x1b[32m\"1970-01-01T00:00:00Z\"\x1b[0m")) {
		t.Fatalf("time and bytes should use string color: %q", &dst)
	}

	// The option sees the Go values, so it colors time and bytes by type.
	typed, err := jsoncolor2.Marshal(value, opts, jsoncolor2.WithPalette(palette))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(typed, []byte("\x1b[33m\"AQI=\"\x1b[0m")) ||
		!bytes.Contains(typed, []byte("\x1b[35m\"1970-01-01T00:00:00Z\"\x1b[0m")) {
		t.Fatalf("time and bytes should use their type colors: %q", typed)
	}

	// With the type colors set to the string color, the two agree.
	tokens := *palette
	tokens.Time, tokens.Bytes = tokens.String, tokens.String
	option, err := jsoncolor2.Marshal(value, opts, jsoncolor2.WithPalette(&tokens))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(dst.Bytes(), option) {
		t.Fatalf("writer output %q, color option %q", &dst, option)
	}

	dst.Reset()
	buffered := bufio.NewWriterSize(cw, 16)
	if err := jsoncolor2.MarshalWrite(buffered, value, opts); err != nil {
		t.Fatal(err)
	}
	if err := buffered.Flush(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(styles(t, dst.Bytes()), styles(t, option)) {
		t.Fatalf("wrapped writer changed text or styles: %q, want %q", &dst, option)
	}
}

func TestWriterWithTokenEncoder(t *testing.T) {
	var out bytes.Buffer
	enc := jsontext.NewEncoder(colorwriter.New(&out, jsoncolor.DefaultPalette()))
	if err := enc.WriteToken(jsontext.BeginArray); err != nil {
		t.Fatal(err)
	}
	const count = 1024
	for i := range count {
		if err := jsoncolor2.MarshalEncode(enc, i); err != nil {
			t.Fatalf("element %d: %v", i, err)
		}
	}
	if !bytes.Contains(out.Bytes(), []byte("\x1b[36m0\x1b[0m")) {
		t.Fatal("expected colored array elements before writing the closing token")
	}
	if err := enc.WriteToken(jsontext.EndArray); err != nil {
		t.Fatal(err)
	}
	plain := ansi.ReplaceAll(out.Bytes(), nil)
	var decoded []int
	if err := stdjson2.Unmarshal(plain, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded) != count {
		t.Fatalf("decoded %d elements, want %d", len(decoded), count)
	}
	for i, value := range decoded {
		if value != i {
			t.Fatalf("element %d = %d", i, value)
		}
	}
}

func TestChunkBoundaries(t *testing.T) {
	plain := []byte(`{"clé":[1.25e-2,true,false,null,"é😀\"\\\u0123",{"k":"v"}]}` + "\n42\n")
	palette := jsoncolor.DefaultPalette()
	palette.Punc = colors.Raw("\x1b[31m", colors.Reset)
	palette.Colon = colors.Raw("\x1b[35m", colors.Reset)
	var full bytes.Buffer
	if _, err := colorwriter.New(&full, palette).Write(plain); err != nil {
		t.Fatal(err)
	}
	if got := ansi.ReplaceAll(full.Bytes(), nil); !bytes.Equal(got, plain) {
		t.Fatalf("stripped output = %q, want %q", got, plain)
	}
	want := styles(t, full.Bytes())
	for width := 1; width <= len(plain); width++ {
		var split bytes.Buffer
		cw := colorwriter.New(&split, palette)
		for chunk := range slices.Chunk(plain, width) {
			start := split.Len()
			if n, err := cw.Write(chunk); n != len(chunk) || err != nil {
				t.Fatalf("width %d: Write(%q) = %d, %v", width, chunk, n, err)
			}
			styles(t, split.Bytes()[start:])
		}
		if got := styles(t, split.Bytes()); !slices.Equal(got, want) {
			t.Fatalf("width %d changed text or styles: %q, want %q", width, &split, &full)
		}
	}
}

func TestResetAfterFailedValue(t *testing.T) {
	var out bytes.Buffer
	palette := jsoncolor.DefaultPalette()
	cw := colorwriter.New(&out, palette)
	bad := []any{strings.Repeat("a", 4096), make(chan int)}
	if err := stdjson2.MarshalWrite(cw, bad); err == nil || out.Len() == 0 {
		t.Fatalf("want an error after emitting a partial value, got %v, %d bytes", err, out.Len())
	}
	var optionOut bytes.Buffer
	if err := jsoncolor2.MarshalWrite(&optionOut, bad, jsoncolor2.WithPalette(palette)); err == nil || optionOut.Len() != 0 {
		t.Fatalf("want the color option to fail before writing, got %v, %d bytes", err, optionOut.Len())
	}

	out.Reset()
	cw.Reset()
	if err := stdjson2.MarshalWrite(cw, map[string]int{"count": 2}); err != nil {
		t.Fatal(err)
	}
	if got := ansi.ReplaceAll(out.Bytes(), nil); string(got) != `{"count":2}` {
		t.Fatalf("output after reset = %q", got)
	}
}

func TestWriterCountsPlainBytesOnShortWrite(t *testing.T) {
	palette := jsoncolor.DefaultPalette()
	dst := &shortWriter{remaining: len(palette.Number.Prefix()) + 1}
	cw := colorwriter.New(dst, palette)
	if n, err := cw.Write([]byte("23")); n != 1 || !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("Write = %d, %v, want 1, %v", n, err, io.ErrShortWrite)
	}
	if n, err := cw.Write([]byte("4")); n != 0 || !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("Write after failure = %d, %v, want 0, %v", n, err, io.ErrShortWrite)
	}
}

type shortWriter struct{ remaining int }

func (w *shortWriter) Write(p []byte) (int, error) {
	n := min(w.remaining, len(p))
	w.remaining -= n
	return n, nil
}

var ansi = regexp.MustCompile(`\x1b\[[0-9;]+m`)

type styledByte struct {
	value byte
	style string
}

func styles(t *testing.T, colored []byte) []styledByte {
	t.Helper()
	if !utf8.Valid(colored) {
		t.Fatalf("color interrupted a UTF-8 rune: %q", colored)
	}
	var out []styledByte
	var style string
	for len(colored) > 0 {
		if colored[0] == '\x1b' {
			match := ansi.FindIndex(colored)
			if match == nil || match[0] != 0 {
				t.Fatalf("invalid color code in %q", colored)
			}
			style = string(colored[:match[1]])
			if style == "\x1b[0m" {
				style = ""
			}
			colored = colored[match[1]:]
			continue
		}
		out = append(out, styledByte{colored[0], style})
		colored = colored[1:]
	}
	if style != "" {
		t.Fatalf("output ends with style %q", style)
	}
	return out
}
