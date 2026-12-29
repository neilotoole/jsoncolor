package json_test

import (
	"bytes"
	stdjson "encoding/json"
	"encoding/json/jsontext"
	stdjson2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"slices"
	"strings"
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

	// The legacy semantics use base64 for them. The preview gives them the
	// String color, here unset (see TestWithPalettePreviewLimits).
	legacy := stdjson.FormatBytesWithLegacySemantics(true)
	checkColors(t, []namedByte{1, 2}, palette, `"AQI="`, legacy)
	checkColors(t, [2]namedByte{1, 2}, palette, `"AQI="`, legacy)
}

type emptyText struct{}

func (emptyText) MarshalText() ([]byte, error) { return nil, nil }

// TestWithPaletteOmittedEmptyValue checks that the type color of a value
// that omitempty drops doesn't pass to the member written next at the same
// offset, whose name has the same length.
func TestWithPaletteOmittedEmptyValue(t *testing.T) {
	palette := &jsoncolor2.Palette{String: colors.Raw(stringColor, colors.Reset), Bytes: colors.Raw(bytesColor, colors.Reset), TextMarshaler: colors.Raw(textColor, colors.Reset)}
	want := `{"y":` + paint(stringColor, `""`) + `}`
	checkColors(t, struct {
		X emptyText `json:"x,omitempty"`
		Y string    `json:"y"`
	}{}, palette, want)
	checkColors(t, struct {
		X []byte `json:"x,omitempty"`
		Y string `json:"y"`
	}{}, palette, want)
	type inner struct {
		T emptyText `json:"t,omitempty"`
		U string    `json:"u"`
	}
	checkColors(t, []inner{{}}, palette, `[{"u":`+paint(stringColor, `""`)+`}]`)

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

// TestWithPaletteOmitsEmptyTaggedField checks that an empty omitempty field
// with the string or format option is omitted, as stdlib omits it without
// marshaling it. A marshal function that matches every type would make
// stdlib marshal it, which fails or writes a quoted empty string. (A []byte
// is the known exception of design section 3.)
func TestWithPaletteOmitsEmptyTaggedField(t *testing.T) {
	palette := jsoncolor2.DefaultPalette()
	for _, opts := range [][]jsoncolor2.Options{
		nil,
		{stdjson.StringifyWithLegacySemantics(true)},
		{enableFormatTags{}},
	} {
		for _, value := range []any{
			struct {
				X string `json:"x,omitempty,string"`
			}{},
			struct {
				X any `json:"x,omitempty,string"`
			}{},
			struct {
				X map[string]int `json:"x,omitempty,format:foo"`
			}{},
			[]any{struct {
				X [0]int `json:"x,omitempty,string"`
			}{}},
		} {
			// Without the format opt-in, stdlib rejects a struct with
			// a format option.
			want, wantErr := stdjson2.Marshal(value, opts...)
			got, err := jsoncolor2.Marshal(value, append(opts, palette)...)
			if fmt.Sprint(err) != fmt.Sprint(wantErr) || !bytes.Equal(ansi.ReplaceAll(got, nil), want) {
				t.Errorf("%T: Marshal = %q, %v, want %q, %v", value, got, err, want, wantErr)
			}
		}
	}

	// An embedded fallback can write a member with the omitted field's name.
	value := struct {
		X     string            `json:"x,omitempty,string"`
		Extra map[string]string `json:",embed"`
	}{Extra: map[string]string{"x": ""}}
	checkColors(t, value, palette, `{`+palette.Key.Prefix()+`"x"`+palette.Key.Suffix()+`:`+palette.String.Prefix()+`""`+palette.String.Suffix()+`}`)
}

// errorAfterNull writes null, then fails.
type errorAfterNull struct{}

func (errorAfterNull) MarshalJSONTo(enc *jsontext.Encoder) error {
	if err := enc.WriteToken(jsontext.Null); err != nil {
		return err
	}
	return errors.New("boom")
}

// TestWithPaletteErrorMatchesStdlib checks that an error from a colored
// call reports the offset that stdlib's Marshal reports.
func TestWithPaletteErrorMatchesStdlib(t *testing.T) {
	for _, value := range []any{errorAfterNull{}, []any{1, errorAfterNull{}}} {
		_, want := stdjson2.Marshal(value)
		for _, palette := range []*jsoncolor2.Palette{jsoncolor2.DefaultPalette(), {Number: colors.SGR(36)}} {
			if _, err := jsoncolor2.Marshal(value, palette); err == nil || err.Error() != want.Error() {
				t.Errorf("Marshal error = %v, want %v", err, want)
			}
		}
	}
}

// TestWithPaletteFormatOptIn checks that the format opt-in leaves the type
// colors of values without a format alone.
func TestWithPaletteFormatOptIn(t *testing.T) {
	stamp := time.Unix(0, 0).UTC()
	palette := &jsoncolor2.Palette{
		String: colors.Raw(stringColor, colors.Reset), Time: colors.Raw(timeColor, colors.Reset),
		Bytes: colors.Raw(bytesColor, colors.Reset), TextMarshaler: colors.Raw(textColor, colors.Reset),
	}
	checkColors(t, []byte("x"), palette, paint(bytesColor, `"eA=="`), enableFormatTags{})
	checkColors(t, stamp, palette, paint(timeColor, `"1970-01-01T00:00:00Z"`), enableFormatTags{})
	value := struct {
		Formatted time.Time `json:"f,format:'2006'"`
		Plain     time.Time `json:"p"`
		Bytes     []byte    `json:"b,format:base64"`
		Hex       []byte    `json:"h,format:hex"`
	}{stamp, stamp, []byte("x"), []byte("x")}
	want := `{"f":` + paint(stringColor, `"1970"`) + `,"p":` + paint(timeColor, `"1970-01-01T00:00:00Z"`) +
		`,"b":` + paint(bytesColor, `"eA=="`) + `,"h":` + paint(stringColor, `"78"`) + `}`
	checkColors(t, value, palette, want, enableFormatTags{})
}

// TestWithPaletteStringifyNumbers checks that numbers that the
// StringifyNumbers option quotes keep the Number color.
func TestWithPaletteStringifyNumbers(t *testing.T) {
	const numberColor = "\x1b[36m"
	palette := &jsoncolor2.Palette{String: colors.Raw(stringColor, colors.Reset), Number: colors.Raw(numberColor, colors.Reset)}
	value := map[string]any{"a": 1, "b": []any{2.5, "3"}}
	want := `{"a":` + paint(numberColor, `"1"`) + `,"b":[` + paint(numberColor, `"2.5"`) + `,` + paint(stringColor, `"3"`) + `]}`
	checkColors(t, value, palette, want, jsoncolor2.StringifyNumbers(true), jsoncolor2.Deterministic(true))

	// A field's string option, in a struct inside an interface, and not for
	// a member of an embedded fallback with the same name.
	type inner struct {
		N int               `json:"n,omitzero,string"`
		M map[string]string `json:",embed"`
	}
	want = `[{"n":` + paint(numberColor, `"5"`) + `},{"n":` + paint(stringColor, `"6"`) + `}]`
	checkColors(t, []any{inner{N: 5}, inner{M: map[string]string{"n": "6"}}}, palette, want)
}

// TestWithPaletteQuotedDuration checks that a time.Duration written as a
// quoted number gets the Number color, and one written as text String.
func TestWithPaletteQuotedDuration(t *testing.T) {
	const numberColor = "\x1b[36m"
	palette := &jsoncolor2.Palette{String: colors.Raw(stringColor, colors.Reset), Number: colors.Raw(numberColor, colors.Reset)}
	checkColors(t, time.Second, palette, paint(numberColor, `"1000000000"`),
		stdjson.FormatDurationAsNano(true), jsoncolor2.StringifyNumbers(true))
	checkColors(t, struct {
		D time.Duration `json:"d,format:units"`
	}{time.Second}, palette, `{"d":`+paint(stringColor, `"1s"`)+`}`, enableFormatTags{}, jsoncolor2.StringifyNumbers(true))
}

// TestWithPaletteCallerSeesValues checks that a caller's marshal function
// for any sees the values that stdlib gives it, and none of jsoncolor's own.
func TestWithPaletteCallerSeesValues(t *testing.T) {
	var seen []string
	record := jsoncolor2.WithMarshalers(jsoncolor2.MarshalToFunc(func(_ *jsontext.Encoder, v any) error {
		seen = append(seen, fmt.Sprintf("%T", v))
		return errors.ErrUnsupported
	}))
	value := struct {
		T time.Time `json:"t"`
		B []byte    `json:"b"`
	}{time.Unix(0, 0), []byte("x")}
	if _, err := stdjson2.Marshal(value, record); err != nil {
		t.Fatal(err)
	}
	want := seen
	seen = nil
	if _, err := jsoncolor2.Marshal(value, record, jsoncolor2.DefaultPalette()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(seen, want) {
		t.Errorf("caller saw %q, want %q", seen, want)
	}
}

// TestWithPaletteBytesOnly checks that a palette whose only type color is
// Bytes colors a byte slice.
func TestWithPaletteBytesOnly(t *testing.T) {
	palette := &jsoncolor2.Palette{String: colors.Raw(stringColor, colors.Reset), Time: colors.Raw(stringColor, colors.Reset), Bytes: colors.Raw(bytesColor, colors.Reset)}
	checkColors(t, []byte("x"), palette, paint(bytesColor, `"eA=="`))
}

// TestWithPaletteNestedCaller checks that a number that a field's string
// option quotes, in a value that a caller's marshal function encodes, gets
// the Number color, though the value's own type has no such field.
func TestWithPaletteNestedCaller(t *testing.T) {
	const numberColor = "\x1b[36m"
	palette := &jsoncolor2.Palette{String: colors.Raw(stringColor, colors.Reset), Number: colors.Raw(numberColor, colors.Reset)}
	nested := jsoncolor2.WithMarshalers(jsoncolor2.MarshalToFunc(func(enc *jsontext.Encoder, _ int) error {
		return jsoncolor2.MarshalEncode(enc, struct {
			X int32 `json:"x,string"`
		}{1})
	}))
	checkColors(t, 1, palette, `{"x":`+paint(numberColor, `"1"`)+`}`, nested)
}

// TestWithPaletteDroppedTextOverBudget checks that once the paths recorded
// are over budget, a string after a dropped text value keeps its own color,
// even with a name of the same length. A value that needs a path and can't
// have one gets its token color, never another value's.
func TestWithPaletteDroppedTextOverBudget(t *testing.T) {
	type iface struct {
		IPv4 netip.Addr `json:"ipv4,omitempty"`
		IPv6 netip.Addr `json:"ipv6,omitempty"`
		Addr netip.Addr `json:"addr,omitempty"`
		Name string     `json:"name"`
	}
	palette := &jsoncolor2.Palette{String: colors.Raw(stringColor, colors.Reset), TextMarshaler: colors.Raw(textColor, colors.Reset)}
	for _, n := range []int{40, 100, 1000} {
		in := make([]iface, n)
		for i := range in {
			in[i].Name = "eth0"
		}
		value := map[string]any{"network": map[string]any{"interfaces": in}}
		got, err := jsoncolor2.Marshal(value, palette)
		if err != nil {
			t.Fatal(err)
		}
		if names := strings.Count(string(got), paint(stringColor, `"eth0"`)); names != n {
			t.Errorf("n=%d: %d names in String color, want %d", n, names, n)
		}
	}
}
