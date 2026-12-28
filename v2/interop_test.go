package json_test

import (
	"bytes"
	"encoding/json/jsontext"
	stdjson2 "encoding/json/v2"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/neilotoole/jsoncolor/colors"
	jsoncolor2 "github.com/neilotoole/jsoncolor/v2"
)

// Interface values that must be interchangeable between the packages.
var (
	_ stdjson2.MarshalerTo                                    = eventTo{}
	_ jsoncolor2.MarshalerTo                                  = eventTo{}
	_ func(any, ...stdjson2.Options) ([]byte, error)          = jsoncolor2.Marshal
	_ func(io.Writer, any, ...stdjson2.Options) error         = jsoncolor2.MarshalWrite
	_ func(*jsontext.Encoder, any, ...stdjson2.Options) error = jsoncolor2.MarshalEncode
	_ *stdjson2.Marshalers                                    = jsoncolor2.MarshalFunc(func(string) ([]byte, error) { return nil, nil })
)

// eventTo encodes itself with stdlib's MarshalEncode on the encoder it is given.
type eventTo struct{ At time.Time }

func (e eventTo) MarshalJSONTo(enc *jsontext.Encoder) error {
	return stdjson2.MarshalEncode(enc, map[string]time.Time{"at": e.At})
}

// legacyJSON returns opaque bytes from stdlib's Marshal.
type legacyJSON struct{ At time.Time }

func (l legacyJSON) MarshalJSON() ([]byte, error) {
	return stdjson2.Marshal(map[string]time.Time{"at": l.At})
}

// TestStdlibInterop uses Go's encoding/json/v2 alongside jsoncolor/v2.
func TestStdlibInterop(t *testing.T) {
	stamp := time.Unix(0, 0).UTC()
	const quoted = `"1970-01-01T00:00:00Z"`
	palette := &jsoncolor2.Palette{Time: colors.Raw(timeColor, colors.Reset), String: colors.Raw(stringColor, colors.Reset)}
	value := struct {
		At   time.Time `json:"at"`
		Text string    `json:"text"`
	}{stamp, stamp.Format(time.RFC3339)}
	colored := `{"at":` + paint(timeColor, quoted) + `,"text":` + paint(stringColor, quoted) + `}`

	t.Run("stdlib options in a colored call", func(t *testing.T) {
		layout := stdjson2.JoinOptions(stdjson2.Deterministic(true), jsontext.WithIndent("  "))
		checkColors(t, value, palette, "{\n  \"at\": "+paint(timeColor, quoted)+
			",\n  \"text\": "+paint(stringColor, quoted)+"\n}", layout)
	})
	t.Run("jsoncolor options in a stdlib call", func(t *testing.T) {
		opts := jsoncolor2.JoinOptions(jsoncolor2.Deterministic(true), jsoncolor2.StringifyNumbers(true))
		got, err := stdjson2.Marshal(map[string]int{"n": 1}, opts)
		if err != nil || string(got) != `{"n":"1"}` {
			t.Errorf("stdjson2.Marshal = %q, %v", got, err)
		}
		if v, ok := stdjson2.GetOption(opts, stdjson2.StringifyNumbers); !v || !ok {
			t.Errorf("stdjson2.GetOption = %v, %v", v, ok)
		}
	})
	t.Run("stdlib marshalers in a colored call", func(t *testing.T) {
		upper := stdjson2.MarshalFunc(func(string) ([]byte, error) { return []byte(`"UP"`), nil })
		want := `{"at":` + paint(timeColor, quoted) + `,"text":` + paint(stringColor, `"UP"`) + `}`
		checkColors(t, value, palette, want, stdjson2.WithMarshalers(upper))
	})
	t.Run("method calling stdjson2.MarshalEncode keeps type colors", func(t *testing.T) {
		checkColors(t, eventTo{stamp}, palette, `{"at":`+paint(timeColor, quoted)+`}`)
	})
	t.Run("method returning stdjson2.Marshal bytes gets token colors", func(t *testing.T) {
		checkColors(t, legacyJSON{stamp}, palette, `{"at":`+paint(stringColor, quoted)+`}`)
	})
	t.Run("jsontext.Value from stdjson2 gets token colors", func(t *testing.T) {
		raw := jsontext.Value(`{"at":` + quoted + `}`)
		checkColors(t, raw, palette, `{"at":`+paint(stringColor, quoted)+`}`)
	})
	t.Run("caller-owned encoders write plain JSON", func(t *testing.T) {
		var buf bytes.Buffer
		if err := jsoncolor2.MarshalEncode(jsontext.NewEncoder(&buf), value, jsoncolor2.WithPalette(palette)); err != nil {
			t.Fatal(err)
		}
		if want := `{"at":` + quoted + `,"text":` + quoted + "}\n"; buf.String() != want {
			t.Errorf("got %q, want %q", buf.String(), want)
		}
	})
	t.Run("errors are stdlib's", func(t *testing.T) {
		_, err := jsoncolor2.Marshal(make(chan int), jsoncolor2.WithPalette(palette))
		var se *stdjson2.SemanticError
		if !errors.As(err, &se) {
			t.Errorf("error %v (%T) is not a *stdjson2.SemanticError", err, err)
		}
	})
	t.Run("plain output decodes with stdlib, colored does not", func(t *testing.T) {
		plain, err := jsoncolor2.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		var out struct {
			At time.Time `json:"at"`
		}
		if err := stdjson2.Unmarshal(plain, &out); err != nil || !out.At.Equal(stamp) {
			t.Errorf("stdjson2.Unmarshal(plain) = %v, at %v", err, out.At)
		}
		if err := stdjson2.Unmarshal([]byte(colored), &out); err == nil {
			t.Error("stdjson2.Unmarshal(colored) succeeded, want a syntax error")
		}
	})
}

func TestDecodersIgnoreDirectPalette(t *testing.T) {
	const input = `"3"`
	opts := []jsoncolor2.Options{stdjson2.StringifyNumbers(true), jsoncolor2.WithPalette(jsoncolor2.DefaultPalette())}
	for _, tc := range []struct {
		name   string
		decode func(*int) error
	}{
		{"Unmarshal", func(out *int) error { return jsoncolor2.Unmarshal([]byte(input), out, opts...) }},
		{"UnmarshalRead", func(out *int) error { return jsoncolor2.UnmarshalRead(bytes.NewBufferString(input), out, opts...) }},
		{"UnmarshalDecode", func(out *int) error {
			return jsoncolor2.UnmarshalDecode(jsontext.NewDecoder(bytes.NewBufferString(input)), out, opts...)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out int
			if err := tc.decode(&out); err != nil || out != 3 {
				t.Errorf("decode = %d, %v, want 3, nil", out, err)
			}
		})
	}
}
