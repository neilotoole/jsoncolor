package json_test

import (
	stdjson "encoding/json"
	"encoding/json/jsontext"
	stdjson2 "encoding/json/v2"
	"errors"
	"io"
	"testing"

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
}

type emptyText struct{}

func (emptyText) MarshalText() ([]byte, error) { return nil, nil }

// TestWithPaletteOmittedEmptyValue checks that the type color of a value
// that omitempty drops doesn't pass to the member an embedded fallback
// writes in its place, with the same name at the same offset.
func TestWithPaletteOmittedEmptyValue(t *testing.T) {
	palette := &jsoncolor2.Palette{String: colors.Raw(stringColor, colors.Reset), Bytes: colors.Raw(bytesColor, colors.Reset), TextMarshaler: colors.Raw(textColor, colors.Reset)}
	fallback := jsontext.Value(`{"x":""}`)
	want := `{"x":` + paint(stringColor, `""`) + `}`
	checkColors(t, struct {
		X        emptyText      `json:"x,omitempty"`
		Fallback jsontext.Value `json:",embed"`
	}{Fallback: fallback}, palette, want)
	checkColors(t, struct {
		X        []byte         `json:"x,omitempty"`
		Fallback jsontext.Value `json:",embed"`
	}{Fallback: fallback}, palette, want)
}

// pointerText has a text method on its pointer only.
type pointerText string

func (*pointerText) MarshalText() ([]byte, error) { return []byte("TEXT"), nil }

// TestWithPaletteLegacyPointerText checks that under the legacy semantics,
// a value whose pointer method stdlib doesn't call keeps the String color.
func TestWithPaletteLegacyPointerText(t *testing.T) {
	palette := &jsoncolor2.Palette{String: colors.Raw(stringColor, colors.Reset), TextMarshaler: colors.Raw(textColor, colors.Reset)}
	legacy := stdjson.CallMethodsWithLegacySemantics(true)
	t.Run("unaddressable", func(t *testing.T) {
		checkColors(t, map[string]pointerText{"a": "plain"}, palette, `{"a":`+paint(stringColor, `"plain"`)+`}`, legacy)
		checkColors(t, []any{pointerText("c")}, palette, `[`+paint(stringColor, `"c"`)+`]`, legacy)
	})
	t.Run("addressable", func(t *testing.T) {
		value := &struct{ A pointerText }{"x"}
		checkColors(t, value, palette, `{"A":`+paint(textColor, `"TEXT"`)+`}`, legacy)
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
