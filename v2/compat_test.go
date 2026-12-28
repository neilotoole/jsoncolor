package json_test

import (
	"bytes"
	stdjson "encoding/json"
	"encoding/json/jsontext"
	stdjson2 "encoding/json/v2"
	"errors"
	"io"
	"slices"
	"testing"
	"time"

	"github.com/neilotoole/jsoncolor/colors"
	jsoncolor2 "github.com/neilotoole/jsoncolor/v2"
)

// namedByte is a byte type of its own, so stdlib writes a slice of it as an
// array of numbers, not as base64.
type namedByte byte

func TestWithPaletteNamedByteElements(t *testing.T) {
	palette := &jsoncolor2.Palette{Number: colors.Raw(timeColor, colors.Reset), Bytes: colors.Raw(bytesColor, colors.Reset)}
	want := "[" + paint(timeColor, "1") + "," + paint(timeColor, "2") + "]"
	checkColors(t, []namedByte{1, 2}, palette, want)
	checkColors(t, [2]namedByte{1, 2}, palette, want)

	// The legacy semantics use base64 for them.
	legacy := stdjson.FormatBytesWithLegacySemantics(true)
	checkColors(t, []namedByte{1, 2}, palette, paint(bytesColor, `"AQI="`), legacy)
	checkColors(t, [2]namedByte{1, 2}, palette, paint(bytesColor, `"AQI="`), legacy)
}

type emptyText struct{}

func (emptyText) MarshalText() ([]byte, error) { return nil, nil }

// TestWithPaletteOmittedEmptyValue checks that the type color of a value
// that omitempty drops doesn't pass to the member an embedded fallback map
// writes in its place, with the same name at the same offset.
func TestWithPaletteOmittedEmptyValue(t *testing.T) {
	palette := &jsoncolor2.Palette{String: colors.Raw(stringColor, colors.Reset), Bytes: colors.Raw(bytesColor, colors.Reset), TextMarshaler: colors.Raw(textColor, colors.Reset)}
	for _, text := range []string{"", "hello"} {
		fallback := map[string]string{"x": text}
		want := `{"x":` + paint(stringColor, `"`+text+`"`) + `}`
		checkColors(t, struct {
			X        emptyText         `json:"x,omitempty"`
			Fallback map[string]string `json:",embed"`
		}{Fallback: fallback}, palette, want)
		checkColors(t, struct {
			X        []byte            `json:"x,omitempty"`
			Fallback map[string]string `json:",embed"`
		}{Fallback: fallback}, palette, want)
	}

	// A caller's marshaler encodes the replacement.
	redact := jsoncolor2.WithMarshalers(jsoncolor2.MarshalToFunc(func(e *jsontext.Encoder, v int) error {
		return e.WriteToken(jsontext.String("redacted"))
	}))
	checkColors(t, struct {
		X        emptyText      `json:"x,omitempty"`
		Fallback map[string]int `json:",embed"`
	}{Fallback: map[string]int{"x": 1}}, palette, `{"x":`+paint(stringColor, `"redacted"`)+`}`, redact)

	// The dropped value's mark is nested, and the replacement's string is
	// written without a marshal call of its own.
	type inner struct {
		T emptyText `json:"t,omitempty"`
	}
	checkColors(t, struct {
		A        inner                     `json:"a,omitempty"`
		Fallback map[string]jsontext.Value `json:",embed"`
	}{Fallback: map[string]jsontext.Value{"a": jsontext.Value(`{"t":"x"}`)}}, palette, `{"a":{"t":`+paint(stringColor, `"x"`)+`}}`)

	// Empty values that aren't dropped keep their type colors, as in v1.
	checkColors(t, struct {
		B []byte    `json:"b"`
		T emptyText `json:"t"`
	}{B: []byte{}}, palette, `{"b":`+paint(bytesColor, `""`)+`,"t":`+paint(textColor, `""`)+`}`)
}

// pointerText has a text method on its pointer only.
type pointerText string

func (*pointerText) MarshalText() ([]byte, error) { return []byte("TEXT"), nil }

// TestWithPaletteLegacyPointerText checks that under the legacy semantics,
// a value with a text method on its pointer only keeps the String color,
// as stdlib may not call the method, and the observer doesn't call it to
// find out.
func TestWithPaletteLegacyPointerText(t *testing.T) {
	palette := &jsoncolor2.Palette{String: colors.Raw(stringColor, colors.Reset), TextMarshaler: colors.Raw(textColor, colors.Reset)}
	legacy := stdjson.CallMethodsWithLegacySemantics(true)
	t.Run("unaddressable", func(t *testing.T) {
		checkColors(t, map[string]pointerText{"a": "plain"}, palette, `{"a":`+paint(stringColor, `"plain"`)+`}`, legacy)
		checkColors(t, []any{pointerText("c")}, palette, `[`+paint(stringColor, `"c"`)+`]`, legacy)
	})
	t.Run("addressable", func(t *testing.T) {
		value := &struct{ A pointerText }{"x"}
		checkColors(t, value, palette, `{"A":`+paint(stringColor, `"TEXT"`)+`}`, legacy)
	})
	t.Run("default semantics", func(t *testing.T) {
		value := &struct{ A pointerText }{"x"}
		checkColors(t, value, palette, `{"A":`+paint(textColor, `"TEXT"`)+`}`)
	})
}

// TestPaletteValueOption checks that a Palette value, which the embedded
// Options also makes an option, is taken out like a *Palette.
func TestPaletteValueOption(t *testing.T) {
	got, err := jsoncolor2.Marshal(1, *colors.Default())
	if err != nil {
		t.Fatal(err)
	}
	if want := "\x1b[36m1\x1b[0m"; string(got) != want {
		t.Errorf("Marshal = %q, want %q", got, want)
	}
}

// TestPaletteAsJSONValue checks that the embedded Options doesn't stop
// encoding/json/v2 from decoding into a Palette.
func TestPaletteAsJSONValue(t *testing.T) {
	if err := stdjson2.Unmarshal([]byte("{}"), new(colors.Palette)); err != nil {
		t.Errorf("Unmarshal into Palette: %v", err)
	}
}

type failingWriter struct{ err error }

func (w failingWriter) Write([]byte) (int, error) { return 0, w.err }

type shortWriter struct{}

func (shortWriter) Write(p []byte) (int, error) { return len(p) - 1, nil }

// TestMarshalWriteErrorMatchesStdlib checks that a colored MarshalWrite
// returns a writer's error as stdlib does.
func TestMarshalWriteErrorMatchesStdlib(t *testing.T) {
	palette := jsoncolor2.WithPalette(jsoncolor2.DefaultPalette())
	w := failingWriter{io.ErrClosedPipe}
	want := stdjson2.MarshalWrite(w, 1)
	got := jsoncolor2.MarshalWrite(w, 1, palette)
	if got == nil || got.Error() != want.Error() || !errors.Is(got, io.ErrClosedPipe) {
		t.Errorf("MarshalWrite error = %v, want %v", got, want)
	}
	legacy := stdjson.ReportErrorsWithLegacySemantics(true)
	if got, want := jsoncolor2.MarshalWrite(w, 1, legacy, palette), stdjson2.MarshalWrite(w, 1, legacy); got != want {
		t.Errorf("MarshalWrite error with legacy errors = %#v, want %#v", got, want)
	}
	if err := jsoncolor2.MarshalWrite(shortWriter{}, 1, palette); err != stdjson2.MarshalWrite(shortWriter{}, 1) {
		t.Errorf("MarshalWrite to a short writer = %v, want stdlib's", err)
	}
}

// TestWithPaletteTokenColorsOnly checks that a palette with no color of a
// Go type leaves stdlib's encoding alone. Stdlib reads each map value after
// encoding the one before it, which a caller's marshaler can observe; a
// catch-all observer would make stdlib read them all first.
func TestWithPaletteTokenColorsOnly(t *testing.T) {
	m := map[string]int{"a": 1, "b": 2}
	mutate := jsoncolor2.WithMarshalers(jsoncolor2.MarshalToFunc(func(_ *jsontext.Encoder, v int) error {
		if v == 1 {
			m["b"] = 3
		}
		return errors.ErrUnsupported
	}))
	palette := &jsoncolor2.Palette{Number: colors.Raw(timeColor, colors.Reset)}
	want := `{"a":` + paint(timeColor, "1") + `,"b":` + paint(timeColor, "3") + `}`
	got, err := jsoncolor2.Marshal(m, jsoncolor2.Deterministic(true), mutate, jsoncolor2.WithPalette(palette))
	if err != nil || string(got) != want {
		t.Errorf("Marshal = %q, %v, want %q", got, err, want)
	}
	m["b"] = 2
	plain, _ := stdjson2.Marshal(m, jsoncolor2.Deterministic(true), mutate)
	if string(plain) != `{"a":1,"b":3}` {
		t.Fatalf("stdlib = %s; the test's premise no longer holds", plain)
	}
}

// An indent prefix survives the color pass, and MarshalWrite writes what
// Marshal returns.
func TestWithPaletteIndentPrefix(t *testing.T) {
	value := map[string]any{"list": []int{1, 2}, "name": "x", "time": time.Unix(0, 0).UTC()}
	opts := []jsoncolor2.Options{
		jsontext.WithIndentPrefix("\t "), jsontext.WithIndent("  "), stdjson2.Deterministic(true),
	}
	plain, err := stdjson2.Marshal(value, opts...)
	if err != nil {
		t.Fatal(err)
	}
	colored := append(slices.Clip(opts), jsoncolor2.WithPalette(jsoncolor2.DefaultPalette()))
	got, err := jsoncolor2.Marshal(value, colored...)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(got, plain) {
		t.Fatalf("output should be colored: %q", got)
	}
	if stripped := ansi.ReplaceAll(got, nil); !bytes.Equal(stripped, plain) {
		t.Fatalf("without colors got %q, want %q", stripped, plain)
	}
	var written bytes.Buffer
	if err := jsoncolor2.MarshalWrite(&written, value, colored...); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(written.Bytes(), got) {
		t.Fatalf("MarshalWrite wrote %q, Marshal returned %q", &written, got)
	}
}
