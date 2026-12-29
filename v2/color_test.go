package json_test

import (
	"bufio"
	"bytes"
	stdjson "encoding/json"
	"encoding/json/jsontext"
	stdjson2 "encoding/json/v2"
	"errors"
	"io"
	"net/netip"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neilotoole/jsoncolor"
	"github.com/neilotoole/jsoncolor/colors"
	"github.com/neilotoole/jsoncolor/internal/colorwriter"
	jsoncolor2 "github.com/neilotoole/jsoncolor/v2"
)

const (
	stringColor = "\x1b[32m"
	timeColor   = "\x1b[35m"
	bytesColor  = "\x1b[36m"
	textColor   = "\x1b[33m"
	keyColor    = "\x1b[34m"
	nullColor   = "\x1b[2m"
	resetColor  = "\x1b[0m"
)

var ansi = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func paint(color, text string) string {
	if color == "" {
		return text
	}
	return color + text + resetColor
}

// typed is a value whose strings look alike in JSON but differ in Go type.
type typed struct {
	Time  time.Time            `json:"time"`
	Text  string               `json:"text"`
	Bytes []byte               `json:"bytes"`
	Addr  netip.Addr           `json:"addr"`
	Ptr   *time.Time           `json:"ptr"`
	Nil   *time.Time           `json:"nil"`
	Any   []any                `json:"any"`
	Map   map[string]time.Time `json:"map"`
}

type namedBytes []byte

func newTyped() typed {
	stamp := time.Unix(1, 123456789).UTC()
	return typed{
		Time:  stamp,
		Text:  stamp.Format(time.RFC3339Nano),
		Bytes: []byte("hi"),
		Addr:  netip.MustParseAddr("10.0.0.1"),
		Ptr:   &stamp,
		Any:   []any{stamp, []byte("hi"), "aGk="},
		Map:   map[string]time.Time{"t": stamp},
	}
}

func TestWithPaletteTypeColors(t *testing.T) {
	const (
		stamp = `"1970-01-01T00:00:01.123456789Z"`
		hi    = `"aGk="`
		addr  = `"10.0.0.1"`
	)
	for _, tc := range []struct {
		name                string
		palette             jsoncolor2.Palette
		wantTime, wantBytes string
		wantText            string
	}{
		{
			name:      "distinct colors",
			palette:   jsoncolor2.Palette{Time: colors.Raw(timeColor, colors.Reset), Bytes: colors.Raw(bytesColor, colors.Reset), TextMarshaler: colors.Raw(textColor, colors.Reset)},
			wantTime:  timeColor,
			wantBytes: bytesColor,
			wantText:  textColor,
		},
		{
			// As in v1: unset Time and Bytes leave values plain, and an
			// unset TextMarshaler falls back to String.
			name:     "unset type colors",
			wantText: stringColor,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := tc.palette
			p.String = colors.Raw(stringColor, colors.Reset)
			p.Null = colors.Raw(nullColor, colors.Reset)
			want := `{"time":` + paint(tc.wantTime, stamp) +
				`,"text":` + paint(stringColor, stamp) +
				`,"bytes":` + paint(tc.wantBytes, hi) +
				`,"addr":` + paint(tc.wantText, addr) +
				`,"ptr":` + paint(tc.wantTime, stamp) +
				`,"nil":` + paint(nullColor, "null") +
				`,"any":[` + paint(tc.wantTime, stamp) + `,` + paint(tc.wantBytes, hi) + `,` + paint(stringColor, hi) + `]` +
				`,"map":{"t":` + paint(tc.wantTime, stamp) + `}}`
			checkColors(t, newTyped(), &p, want)
		})
	}
}

// quoted has numbers that a field's string option quotes. Their color
// follows the Go type, as in v1.
type quoted struct {
	Int     int            `json:"int,string"`
	Ptr     *int           `json:"ptr,string"`
	Float   float64        `json:"float,string"`
	Number  stdjson.Number `json:"number,string"`
	NilPtr  *int           `json:"nil_ptr,string"`
	Text    string         `json:"text"`
	Numbers []int          `json:"numbers"`
}

type namedInt int

func newQuoted() quoted {
	n := 7
	return quoted{Int: 42, Ptr: &n, Float: 1.5, Number: "12", Text: "42", Numbers: []int{1}}
}

// TestWithPaletteMatchesV1 compares the output with jsoncolor v1's
// encoder, given the same palette value and the same Go value.
func TestWithPaletteMatchesV1(t *testing.T) {
	defaults := jsoncolor.DefaultPalette()
	defaults.Time = colors.Raw(timeColor, colors.Reset)
	defaults.Bytes = colors.Raw(bytesColor, colors.Reset)
	defaults.TextMarshaler = colors.Raw(textColor, colors.Reset)
	typedValue := newTyped()
	typedValue.Nil = nil

	values := []struct {
		name  string
		value any
		opts  []jsoncolor2.Options
	}{
		{"typed", typedValue, nil},
		{"quoted", newQuoted(), nil},
		// v2 rejects the string option on a bool and has no default
		// encoding for a time.Duration; v1's options accept both.
		{"quoted bool and duration", struct {
			OK   bool          `json:"ok,string"`
			Wait time.Duration `json:"wait,string"`
		}{true, time.Second}, []jsoncolor2.Options{stdjson.DefaultOptionsV1()}},
		{"after an empty object", stdjson.RawMessage(`[{},"a",1,true,null,{"k":{}},"b"]`), nil},
	}
	for _, v := range values {
		for name, palette := range map[string]*jsoncolor.Palette{
			"defaults":  defaults,
			"marked":    markedPalette(),
			"sgr":       {Key: colors.SGR(34, 1), String: colors.SGR(32), Time: colors.SGR(35), Punc: colors.SGR(2), Number: colors.SGR(36)},
			"no suffix": {String: colors.Raw("<s", ""), Time: colors.Raw("<t", ""), Comma: colors.Raw("<c", "")},
		} {
			for _, indent := range []string{"", "  "} {
				t.Run(v.name+"/"+name+"/indent="+strings.Repeat("_", len(indent)), func(t *testing.T) {
					var v1 bytes.Buffer
					enc := jsoncolor.NewEncoder(&v1)
					enc.SetPalette(palette)
					enc.SetIndent("", indent)
					if err := enc.Encode(v.value); err != nil {
						t.Fatal(err)
					}
					opts := slices.Clone(v.opts)
					if indent != "" {
						opts = append(opts, jsontext.WithIndent(indent))
					}
					got, err := jsoncolor2.Marshal(v.value, append(opts, jsoncolor2.WithPalette(palette))...)
					if err != nil {
						t.Fatal(err)
					}
					if want := bytes.TrimSuffix(v1.Bytes(), []byte("\n")); !bytes.Equal(got, want) {
						t.Errorf("v2 = %q\nv1 = %q", got, want)
					}
				})
			}
		}
	}
}

// markedPalette returns a palette in which each field's color is marked with
// the field's name: <Name before a token and Name> after it.
func markedPalette() *jsoncolor2.Palette {
	palette := new(jsoncolor2.Palette)
	v := reflect.ValueOf(palette).Elem()
	for i := range v.NumField() {
		if !v.Type().Field(i).IsExported() {
			continue // the embedded json/v2 Options
		}
		name := v.Type().Field(i).Name
		v.Field(i).Set(reflect.ValueOf(colors.Raw("<"+name, name+">")))
	}
	return palette
}

func TestWithPaletteKeepsKeyColor(t *testing.T) {
	stamp := time.Unix(0, 0).UTC()
	palette := &jsoncolor2.Palette{Time: colors.Raw(timeColor, colors.Reset), TextMarshaler: colors.Raw(textColor, colors.Reset), Key: colors.Raw(keyColor, colors.Reset)}
	const quoted = `"1970-01-01T00:00:00Z"`
	t.Run("time", func(t *testing.T) {
		want := `{` + paint(keyColor, quoted) + `:` + paint(timeColor, quoted) + `}`
		checkColors(t, map[time.Time]time.Time{stamp: stamp}, palette, want, jsoncolor2.Deterministic(true))
	})
	t.Run("text", func(t *testing.T) {
		addr := netip.MustParseAddr("::1")
		want := `{` + paint(keyColor, `"::1"`) + `:` + paint(textColor, `"::1"`) + `}`
		checkColors(t, map[netip.Addr]netip.Addr{addr: addr}, palette, want)
	})
}

// bothMethods has JSON and text methods. Stdlib uses the JSON method, so the
// value is not colored as text.
type bothMethods struct{}

func (bothMethods) MarshalJSON() ([]byte, error) { return []byte(`"json"`), nil }
func (bothMethods) MarshalText() ([]byte, error) { return []byte("text"), nil }

// textBytes is a byte slice with a text method, which stdlib prefers to base64.
type textBytes []byte

func (b textBytes) MarshalText() ([]byte, error) { return []byte(strings.ToUpper(string(b))), nil }

func TestWithPaletteFollowsStdlibMethodChoice(t *testing.T) {
	palette := &jsoncolor2.Palette{String: colors.Raw(stringColor, colors.Reset), Bytes: colors.Raw(bytesColor, colors.Reset), TextMarshaler: colors.Raw(textColor, colors.Reset)}
	checkColors(t, bothMethods{}, palette, paint(stringColor, `"json"`))
	checkColors(t, textBytes("ab"), palette, paint(textColor, `"AB"`))
}

func TestWithPaletteHonorsCallerMarshaler(t *testing.T) {
	stamp := time.Unix(0, 0).UTC()
	palette := &jsoncolor2.Palette{Time: colors.Raw(timeColor, colors.Reset), String: colors.Raw(stringColor, colors.Reset)}
	marshaler := jsoncolor2.MarshalFunc(func(value time.Time) ([]byte, error) {
		return value.MarshalJSON()
	})
	const quoted = `"1970-01-01T00:00:00Z"`
	checkColors(t, stamp, palette, paint(stringColor, quoted), jsoncolor2.WithMarshalers(marshaler))
}

// timeThroughMethod encodes its time on the encoder it is given.
type timeThroughMethod struct{ stamp time.Time }

func (value timeThroughMethod) MarshalJSONTo(enc *jsontext.Encoder) error {
	return stdjson2.MarshalEncode(enc, map[string]time.Time{"at": value.stamp})
}

// timeThroughOtherEncoder encodes its time on an encoder of its own, whose
// output is opaque JSON.
type timeThroughOtherEncoder struct{ stamp time.Time }

func (value timeThroughOtherEncoder) MarshalJSONTo(enc *jsontext.Encoder) error {
	var buf bytes.Buffer
	other := jsontext.NewEncoder(&buf, enc.Options())
	if err := stdjson2.MarshalEncode(other, value.stamp); err != nil {
		return err
	}
	return enc.WriteValue(bytes.TrimSuffix(buf.Bytes(), []byte("\n")))
}

func TestWithPaletteUserMethods(t *testing.T) {
	stamp := time.Unix(0, 0).UTC()
	palette := &jsoncolor2.Palette{Time: colors.Raw(timeColor, colors.Reset), String: colors.Raw(stringColor, colors.Reset)}
	const quoted = `"1970-01-01T00:00:00Z"`
	t.Run("same encoder", func(t *testing.T) {
		checkColors(t, timeThroughMethod{stamp}, palette, `{"at":`+paint(timeColor, quoted)+`}`)
	})
	t.Run("other encoder", func(t *testing.T) {
		checkColors(t, timeThroughOtherEncoder{stamp}, palette, paint(stringColor, quoted))
	})
}

type enableFormatTags struct{ jsoncolor2.Options }

func (enableFormatTags) ExperimentalSupportFormatTag() bool { return true }

func TestWithPaletteIgnoresOmittedFormat(t *testing.T) {
	stamp := time.Unix(0, 0).UTC()
	palette := &jsoncolor2.Palette{Time: colors.Raw(timeColor, colors.Reset), String: colors.Raw(stringColor, colors.Reset)}
	const quoted = `"1970-01-01T00:00:00Z"`
	colored := paint(stringColor, quoted)
	text := stamp.Format(time.RFC3339Nano)
	t.Run("sibling", func(t *testing.T) {
		value := struct {
			Lost time.Time `json:"lost,omitempty,format:'.999'"`
			Text string    `json:"text"`
		}{Lost: stamp, Text: text}
		checkColors(t, value, palette, `{"text":`+colored+`}`, enableFormatTags{})
	})
}

func TestWithPalettePlain(t *testing.T) {
	value := newTyped()
	want, err := stdjson2.Marshal(value, jsontext.WithIndent("  "))
	if err != nil {
		t.Fatal(err)
	}
	for name, colors := range map[string][]jsoncolor2.Options{
		"omitted palette": nil,
		"nil option":      {nil},
		"nil palette":     {jsoncolor2.WithPalette(nil)},
		"empty palette":   {jsoncolor2.WithPalette(&jsoncolor2.Palette{})},
		"cleared palette": {jsoncolor2.WithPalette(jsoncolor2.DefaultPalette()), jsoncolor2.WithPalette(nil)},
	} {
		t.Run(name, func(t *testing.T) {
			opts := append([]jsoncolor2.Options{jsontext.WithIndent("  ")}, colors...)
			got, err := jsoncolor2.Marshal(value, opts...)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Errorf("Marshal = %q, want %q", got, want)
			}
			var buf bytes.Buffer
			if err := jsoncolor2.MarshalWrite(&buf, value, opts...); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(buf.Bytes(), want) {
				t.Errorf("MarshalWrite = %q, want %q", buf.Bytes(), want)
			}
		})
	}
}

func TestWithPaletteRetainsPalette(t *testing.T) {
	palette := &jsoncolor2.Palette{String: colors.Raw(stringColor, colors.Reset)}
	opt := jsoncolor2.WithPalette(palette)
	palette.String = colors.Raw(timeColor, colors.Reset)
	got, err := jsoncolor2.Marshal("x", opt)
	if err != nil {
		t.Fatal(err)
	}
	if want := paint(timeColor, `"x"`); string(got) != want {
		t.Errorf("Marshal = %q, want %q", got, want)
	}
}

type failing struct{}

func (failing) MarshalJSON() ([]byte, error) { return nil, errors.New("boom") }

func TestWithPaletteReturnsEncodingError(t *testing.T) {
	var buf bytes.Buffer
	err := jsoncolor2.MarshalWrite(&buf, []any{"a", 1, failing{}}, jsoncolor2.WithPalette(jsoncolor2.DefaultPalette()))
	if err == nil {
		t.Fatal("MarshalWrite succeeded, want an error")
	}
}

// TestColorWriterColorsByToken shows that the writer, which sees only JSON
// text, gives a time the String color, and otherwise agrees with the
// marshaler.
func TestColorWriterColorsByToken(t *testing.T) {
	palette := &jsoncolor2.Palette{Time: colors.Raw(timeColor, colors.Reset), String: colors.Raw(stringColor, colors.Reset), Key: colors.Raw(keyColor, colors.Reset)}
	stamp := time.Unix(0, 0).UTC()
	value := map[string]any{"at": stamp, "n": "x"}
	opts := jsoncolor2.JoinOptions(jsontext.WithIndent("  "), jsoncolor2.Deterministic(true))

	var viaWriter bytes.Buffer
	if err := stdjson2.MarshalWrite(colorwriter.New(&viaWriter, &jsoncolor.Palette{
		String: colors.Raw(stringColor, colors.Reset), Key: colors.Raw(keyColor, colors.Reset),
	}), value, opts); err != nil {
		t.Fatal(err)
	}
	const quoted = `"1970-01-01T00:00:00Z"`
	if !strings.Contains(viaWriter.String(), paint(stringColor, quoted)) {
		t.Errorf("writer output %q lacks a String-colored time", viaWriter.String())
	}
	viaMarshaler, err := jsoncolor2.Marshal(value, opts, jsoncolor2.WithPalette(palette))
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Replace(viaWriter.String(), paint(stringColor, quoted), paint(timeColor, quoted), 1); string(viaMarshaler) != want {
		t.Errorf("marshaler = %q, want %q", viaMarshaler, want)
	}
}

// checkColors checks Marshal, and MarshalWrite to a direct and a wrapped
// destination, against want, and that the text is stdlib's.
func checkColors(t *testing.T, value any, palette *jsoncolor2.Palette, want string, opts ...jsoncolor2.Options) {
	t.Helper()
	colorOpts := append([]jsoncolor2.Options{jsoncolor2.WithPalette(palette)}, opts...)
	got, err := jsoncolor2.Marshal(value, colorOpts...)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("Marshal = %q\n want %q", got, want)
	}

	var direct, wrapped bytes.Buffer
	if err := jsoncolor2.MarshalWrite(&direct, value, colorOpts...); err != nil {
		t.Fatal(err)
	}
	bw := bufio.NewWriterSize(io.MultiWriter(&wrapped), 16)
	if err := jsoncolor2.MarshalWrite(bw, value, colorOpts...); err != nil {
		t.Fatal(err)
	}
	if err := bw.Flush(); err != nil {
		t.Fatal(err)
	}
	for name, buf := range map[string]*bytes.Buffer{"direct": &direct, "wrapped": &wrapped} {
		if buf.String() != want {
			t.Errorf("MarshalWrite %s = %q\n want %q", name, buf.String(), want)
		}
	}

	plain, err := stdjson2.Marshal(value, opts...)
	if err != nil {
		t.Fatal(err)
	}
	if stripped := ansi.ReplaceAll(got, nil); !bytes.Equal(stripped, plain) {
		t.Errorf("text = %q, want stdlib text %q", stripped, plain)
	}
}

// ptrText has a pointer-receiver text method. On Go 1.27, json/v2 calls it
// for a field, a map value, and an interface element alike. The test derives
// its expected colors from stdlib's output, so it follows stdlib if that
// changes.
type ptrText string

func (p *ptrText) MarshalText() ([]byte, error) { return []byte("T:" + string(*p)), nil }

func TestWithPaletteTextFollowsAddressability(t *testing.T) {
	palette := &jsoncolor2.Palette{String: colors.Raw(stringColor, colors.Reset), TextMarshaler: colors.Raw(textColor, colors.Reset)}
	type holder struct {
		Field ptrText            `json:"field"`
		Map   map[string]ptrText `json:"map"`
		Any   []any              `json:"any"`
	}
	value := holder{Field: "a", Map: map[string]ptrText{"k": "b"}, Any: []any{ptrText("c")}}
	for name, v := range map[string]any{"value": value, "pointer": &value} {
		t.Run(name, func(t *testing.T) {
			plain, err := stdjson2.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			// A string takes the text color exactly where stdlib called the
			// text method, which prefixes its output with T:.
			strs := regexp.MustCompile(`:"[^"]*"|\["[^"]*"`)
			want := strs.ReplaceAllStringFunc(string(plain), func(s string) string {
				color := stringColor
				if strings.HasPrefix(s[1:], `"T:`) {
					color = textColor
				}
				return s[:1] + paint(color, s[1:])
			})
			checkColors(t, v, palette, want)
		})
	}
}

// TestWithPalettePreviewLimits checks the values that the preview, which
// recovers type colors from specific Go types, gives the String color. The
// shared engine is to give them their type colors (design gate 9).
func TestWithPalettePreviewLimits(t *testing.T) {
	const numberColor = "\x1b[36m"
	palette := &jsoncolor2.Palette{
		String: colors.Raw(stringColor, colors.Reset), Bytes: colors.Raw(bytesColor, colors.Reset),
		Number: colors.Raw(numberColor, colors.Reset), Bool: colors.Raw(timeColor, colors.Reset),
	}
	t.Run("byte array", func(t *testing.T) {
		checkColors(t, [3]byte{1, 2, 3}, palette, paint(stringColor, `"AQID"`))
	})
	t.Run("named byte slice", func(t *testing.T) {
		checkColors(t, namedBytes("yo"), palette, paint(stringColor, `"eW8="`))
	})
	t.Run("named number in a string field", func(t *testing.T) {
		checkColors(t, struct {
			N namedInt `json:"n,string"`
		}{3}, palette, `{"n":`+paint(stringColor, `"3"`)+`}`)
	})
	t.Run("named bool in a string field", func(t *testing.T) {
		type namedBool bool
		checkColors(t, struct {
			B namedBool `json:"b,string"`
		}{true}, palette, `{"b":`+paint(stringColor, `"true"`)+`}`, stdjson.DefaultOptionsV1())
	})
}
