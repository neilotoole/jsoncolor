//go:build goexperiment.jsonv2

package json_test

import (
	"bytes"
	"encoding/json/jsontext"
	stdjson "encoding/json/v2"
	"regexp"
	"testing"
	"time"

	json "github.com/neilotoole/jsoncolor/v2"
)

const (
	stringColor = "\x1b[32m"
	timeColor   = "\x1b[35m"
	keyColor    = "\x1b[34m"
	nullColor   = "\x1b[2m"
	resetColor  = "\x1b[0m"
)

func TestTimeColors(t *testing.T) {
	stamp := time.Unix(1, 123456789).UTC()
	var absent *time.Time
	value := struct {
		Time   time.Time `json:"time"`
		Text   string    `json:"text"`
		Nested struct {
			Values []any `json:"values"`
		} `json:"nested"`
	}{Time: stamp, Text: stamp.Format(time.RFC3339Nano)}
	value.Nested.Values = []any{&stamp, absent, value.Text}

	const quoted = `"1970-01-01T00:00:01.123456789Z"`
	for _, tc := range []struct {
		name     string
		color    json.Color
		wantTime string
	}{
		{"distinct time color", json.Color(timeColor), timeColor + quoted + resetColor},
		{"unset time color", nil, quoted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			palette := &json.Colors{Time: tc.color, String: json.Color(stringColor), Null: json.Color(nullColor)}
			wantString := stringColor + quoted + resetColor
			want := `{"time":` + tc.wantTime + `,"text":` + wantString +
				`,"nested":{"values":[` + tc.wantTime + `,` + nullColor + `null` + resetColor + `,` + wantString + `]}}`
			checkTimeColors(t, value, palette, want)
		})
	}
}

func TestTimeColorsKeepMapKeyColor(t *testing.T) {
	stamp := time.Unix(0, 0).UTC()
	palette := &json.Colors{Time: json.Color(timeColor), Key: json.Color(keyColor)}
	const quoted = `"1970-01-01T00:00:00Z"`
	want := `{` + keyColor + quoted + resetColor + `:` + timeColor + quoted + resetColor + `}`
	checkTimeColors(t, map[time.Time]time.Time{stamp: stamp}, palette, want, json.Deterministic(true))
}

func TestTimeColorsHonorCallerMarshaler(t *testing.T) {
	stamp := time.Unix(0, 0).UTC()
	palette := &json.Colors{Time: json.Color(timeColor), String: json.Color(stringColor)}
	marshaler := json.MarshalFunc(func(value time.Time) ([]byte, error) {
		return value.MarshalJSON()
	})
	const quoted = `"1970-01-01T00:00:00Z"`
	checkTimeColors(t, stamp, palette, stringColor+quoted+resetColor, json.WithMarshalers(marshaler))
}

type timeThroughOtherEncoder struct{ stamp time.Time }

func (value timeThroughOtherEncoder) MarshalJSONTo(enc *jsontext.Encoder) error {
	var buf bytes.Buffer
	other := jsontext.NewEncoder(&buf, enc.Options())
	if err := stdjson.MarshalEncode(other, value.stamp); err != nil {
		return err
	}
	return enc.WriteValue(bytes.TrimSuffix(buf.Bytes(), []byte("\n")))
}

func TestTimeColorsIgnoreOtherEncoder(t *testing.T) {
	stamp := time.Unix(0, 0).UTC()
	palette := &json.Colors{Time: json.Color(timeColor), String: json.Color(stringColor)}
	const quoted = `"1970-01-01T00:00:00Z"`
	checkTimeColors(t, timeThroughOtherEncoder{stamp}, palette, stringColor+quoted+resetColor)
}

type enableFormatTags struct{ json.Options }

func (enableFormatTags) ExperimentalSupportFormatTag() bool { return true }

func TestTimeColorsIgnoreOmittedFormat(t *testing.T) {
	stamp := time.Unix(0, 0).UTC()
	palette := &json.Colors{Time: json.Color(timeColor), String: json.Color(stringColor)}
	const quoted = `"1970-01-01T00:00:00Z"`
	colored := stringColor + quoted + resetColor
	text := stamp.Format(time.RFC3339Nano)
	t.Run("sibling", func(t *testing.T) {
		value := struct {
			Lost time.Time `json:"lost,omitempty,format:'.999'"`
			Text string    `json:"text"`
		}{Lost: stamp, Text: text}
		checkTimeColors(t, value, palette, `{"text":`+colored+`}`, enableFormatTags{})
	})
	t.Run("embedded fallback with the same name", func(t *testing.T) {
		value := struct {
			Lost  time.Time         `json:"lost,omitempty,format:'.999'"`
			Extra map[string]string `json:",embed"`
		}{Lost: stamp, Extra: map[string]string{"lost": text}}
		checkTimeColors(t, value, palette, `{"lost":`+colored+`}`, enableFormatTags{})
	})
}

func checkTimeColors(t *testing.T, value any, palette *json.Colors, want string, opts ...json.Options) {
	t.Helper()
	var buf bytes.Buffer
	if err := json.MarshalWrite(json.NewColorWriter(&buf, palette), value, opts...); err != nil {
		t.Fatal(err)
	}
	if got := buf.String(); got != want {
		t.Errorf("colored output = %q, want %q", got, want)
	}
	plain, err := stdjson.Marshal(value, opts...)
	if err != nil {
		t.Fatal(err)
	}
	ansi := regexp.MustCompile(`\x1b\[[0-9;]*m`)
	if got := ansi.ReplaceAll(buf.Bytes(), nil); !bytes.Equal(got, plain) {
		t.Errorf("plain output = %q, want stdlib output %q", got, plain)
	}
}
