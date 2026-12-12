//go:build goexperiment.jsonv2

package json_test

import (
	"bytes"
	"encoding/json/jsontext"
	jv2 "encoding/json/v2"
	"errors"
	"io"
	"testing"
	"time"

	json "github.com/neilotoole/jsoncolor/v2"
)

// Interface values that must be interchangeable between the packages.
var (
	_ jv2.MarshalerTo                                    = eventTo{}
	_ json.MarshalerTo                                   = eventTo{}
	_ func(any, ...jv2.Options) ([]byte, error)          = json.NewColorMarshaler(nil).Marshal
	_ func(any, ...jv2.Options) ([]byte, error)          = json.Marshal
	_ func(io.Writer, any, ...jv2.Options) error         = json.NewColorMarshaler(nil).MarshalWrite
	_ func(*jsontext.Encoder, any, ...jv2.Options) error = json.MarshalEncode
	_ *jv2.Marshalers                                    = json.MarshalFunc(func(string) ([]byte, error) { return nil, nil })
)

// eventTo encodes itself with stdlib's MarshalEncode on the encoder it is given.
type eventTo struct{ At time.Time }

func (e eventTo) MarshalJSONTo(enc *jsontext.Encoder) error {
	return jv2.MarshalEncode(enc, map[string]time.Time{"at": e.At})
}

// legacyJSON returns opaque bytes from stdlib's Marshal.
type legacyJSON struct{ At time.Time }

func (l legacyJSON) MarshalJSON() ([]byte, error) {
	return jv2.Marshal(map[string]time.Time{"at": l.At})
}

// TestStdlibInterop uses Go's encoding/json/v2 alongside jsoncolor/v2.
func TestStdlibInterop(t *testing.T) {
	stamp := time.Unix(0, 0).UTC()
	const quoted = `"1970-01-01T00:00:00Z"`
	palette := &json.Colors{Time: json.Color(timeColor), String: json.Color(stringColor)}
	m := json.NewColorMarshaler(palette)
	value := struct {
		At   time.Time `json:"at"`
		Text string    `json:"text"`
	}{stamp, stamp.Format(time.RFC3339)}
	colored := `{"at":` + paint(timeColor, quoted) + `,"text":` + paint(stringColor, quoted) + `}`

	t.Run("stdlib options in a colored call", func(t *testing.T) {
		layout := jv2.JoinOptions(jv2.Deterministic(true), jsontext.WithIndent("  "))
		checkColors(t, value, palette, "{\n  \"at\": "+paint(timeColor, quoted)+
			",\n  \"text\": "+paint(stringColor, quoted)+"\n}", layout)
	})
	t.Run("jsoncolor options in a stdlib call", func(t *testing.T) {
		opts := json.JoinOptions(json.Deterministic(true), json.StringifyNumbers(true))
		got, err := jv2.Marshal(map[string]int{"n": 1}, opts)
		if err != nil || string(got) != `{"n":"1"}` {
			t.Errorf("jv2.Marshal = %q, %v", got, err)
		}
		if v, ok := jv2.GetOption(opts, jv2.StringifyNumbers); !v || !ok {
			t.Errorf("jv2.GetOption = %v, %v", v, ok)
		}
	})
	t.Run("stdlib marshalers in a colored call", func(t *testing.T) {
		upper := jv2.MarshalFunc(func(string) ([]byte, error) { return []byte(`"UP"`), nil })
		want := `{"at":` + paint(timeColor, quoted) + `,"text":` + paint(stringColor, `"UP"`) + `}`
		checkColors(t, value, palette, want, jv2.WithMarshalers(upper))
	})
	t.Run("method calling jv2.MarshalEncode keeps type colors", func(t *testing.T) {
		checkColors(t, eventTo{stamp}, palette, `{"at":`+paint(timeColor, quoted)+`}`)
	})
	t.Run("method returning jv2.Marshal bytes gets token colors", func(t *testing.T) {
		checkColors(t, legacyJSON{stamp}, palette, `{"at":`+paint(stringColor, quoted)+`}`)
	})
	t.Run("jsontext.Value from jv2 gets token colors", func(t *testing.T) {
		raw := jsontext.Value(`{"at":` + quoted + `}`)
		checkColors(t, raw, palette, `{"at":`+paint(stringColor, quoted)+`}`)
	})
	t.Run("jv2.MarshalWrite through the color writer gets token colors", func(t *testing.T) {
		var buf bytes.Buffer
		if err := jv2.MarshalWrite(json.NewColorWriter(&buf, palette), value); err != nil {
			t.Fatal(err)
		}
		if want := `{"at":` + paint(stringColor, quoted) + `,"text":` + paint(stringColor, quoted) + `}`; buf.String() != want {
			t.Errorf("got %q, want %q", buf.String(), want)
		}
	})
	t.Run("errors are stdlib's", func(t *testing.T) {
		_, err := m.Marshal(make(chan int))
		var se *jv2.SemanticError
		if !errors.As(err, &se) {
			t.Errorf("error %v (%T) is not a *jv2.SemanticError", err, err)
		}
	})
	t.Run("plain output decodes with stdlib, colored does not", func(t *testing.T) {
		plain, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		var out struct {
			At time.Time `json:"at"`
		}
		if err := jv2.Unmarshal(plain, &out); err != nil || !out.At.Equal(stamp) {
			t.Errorf("jv2.Unmarshal(plain) = %v, at %v", err, out.At)
		}
		if err := jv2.Unmarshal([]byte(colored), &out); err == nil {
			t.Error("jv2.Unmarshal(colored) succeeded, want a syntax error")
		}
	})
}
