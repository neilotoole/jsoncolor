//go:build goexperiment.jsonv2

package jsoncolor_test

import (
	"bytes"
	stdjson "encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// Types with json/v2's MarshalJSONTo, which encoding/json in Go 1.27 ranks
// above every other method for values, and never uses for map keys.
type (
	mTo       int
	mToErr    int
	mToPtr    int
	mToStrKey string
	mToIntKey int
	mToHTML   int
)

func (mTo) MarshalJSONTo(e *jsontext.Encoder) error { return e.WriteToken(jsontext.String("to")) }
func (mTo) MarshalJSON() ([]byte, error)            { return []byte(`"json"`), nil }
func (mTo) MarshalText() ([]byte, error)            { return []byte("text"), nil }

func (mToErr) MarshalJSONTo(*jsontext.Encoder) error { return errors.New("boom") }

func (*mToPtr) MarshalJSONTo(e *jsontext.Encoder) error {
	return e.WriteValue(jsontext.Value(`{"ptr" : [1, 2]}`))
}

func (mToStrKey) MarshalJSONTo(e *jsontext.Encoder) error { return e.WriteToken(jsontext.String("tk")) }

func (mToIntKey) MarshalJSONTo(e *jsontext.Encoder) error {
	return e.WriteToken(jsontext.String("tik"))
}

func (mToHTML) MarshalJSONTo(e *jsontext.Encoder) error { return e.WriteToken(jsontext.String("<&>")) }

// mToOpts writes the encoder options it sees, which encoding/json sets from
// its configuration.
type mToOpts int

func (mToOpts) MarshalJSONTo(e *jsontext.Encoder) error {
	html, _ := jsonv2.GetOption(e.Options(), jsontext.EscapeForHTML)
	multiline, _ := jsonv2.GetOption(e.Options(), jsontext.Multiline)
	return e.WriteToken(jsontext.String("html=" + strconv.FormatBool(html) + " multiline=" + strconv.FormatBool(multiline)))
}

// mToNil handles a nil receiver, which encoding/json calls when a field of
// type jsonv2.MarshalerTo holds a nil *mToNil.
type mToNil struct{}

func (k *mToNil) MarshalJSONTo(e *jsontext.Encoder) error {
	if k == nil {
		return e.WriteToken(jsontext.String("nil-method"))
	}
	return e.WriteToken(jsontext.String("non-nil"))
}

// uFromInt has only json/v2's UnmarshalJSONFrom, which parses a JSON
// string holding an integer.
type uFromInt int

func (u *uFromInt) UnmarshalJSONFrom(d *jsontext.Decoder) error {
	tok, err := d.ReadToken()
	if err != nil {
		return err
	}
	n, err := strconv.Atoi(tok.String())
	*u = uFromInt(n)
	return err
}

// TestMarshal_MarshalJSONToMatchesStdlib verifies MarshalJSONTo handling
// against encoding/json, via Marshal and via an Encoder without HTML
// escaping.
// mToObj writes an object holding an array, so that its output is indented.
type mToObj struct{}

func (mToObj) MarshalJSONTo(e *jsontext.Encoder) error {
	return e.WriteValue(jsontext.Value(`{"a":[1,"<b>"],"c":{}}`))
}

// mToValue writes itself as a JSON value.
type mToValue string

func (m mToValue) MarshalJSONTo(e *jsontext.Encoder) error { return e.WriteValue(jsontext.Value(m)) }

// mToDeep writes n nested arrays.
type mToDeep int

func (d mToDeep) MarshalJSONTo(e *jsontext.Encoder) error {
	for i := 0; i < int(d); i++ {
		if err := e.WriteToken(jsontext.BeginArray); err != nil {
			return err
		}
	}
	for i := 0; i < int(d); i++ {
		if err := e.WriteToken(jsontext.EndArray); err != nil {
			return err
		}
	}
	return nil
}

func TestMarshal_MarshalJSONToMatchesStdlib(t *testing.T) {
	cases := []struct {
		name string
		v    any
	}{
		{"precedence", mTo(1)},
		{"error", mToErr(1)},
		{"nil_pointer", struct{ P *mTo }{}},
		{"ptr_receiver_addressable", &struct{ P mToPtr }{}},
		{"ptr_receiver_unaddressable", struct{ P mToPtr }{}},
		{"slice", []mTo{1, 2}},
		{"interface_field", struct{ F any }{mTo(1)}},
		{"html", mToHTML(1)},
		{"key/string_kind_sorted_by_name", map[mToStrKey]int{"a": 1, "\xff": 2, "😀": 3}},
		{"key/int_kind_not_called", map[mToIntKey]int{1: 1}},
		{"options", mToOpts(1)},
		{"options_in_struct", struct{ A, B mToOpts }{}},
		{"interface_field/nil_pointer_calls_method", struct{ A jsonv2.MarshalerTo }{(*mToNil)(nil)}},
		{"interface_field/non_nil", struct{ A jsonv2.MarshalerTo }{&mToNil{}}},
		{"object", mToObj{}},
		{"object_in_struct", struct{ A, B mToObj }{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want, wantErr := stdjson.Marshal(tc.v)
			got, gotErr := jsoncolor.Marshal(tc.v)
			requireSameResult(t, want, wantErr, got, gotErr)

			var wantBuf, gotBuf bytes.Buffer
			wantEnc := stdjson.NewEncoder(&wantBuf)
			wantEnc.SetEscapeHTML(false)
			gotEnc := jsoncolor.NewEncoder(&gotBuf)
			gotEnc.SetEscapeHTML(false)
			wantErr = wantEnc.Encode(tc.v)
			gotErr = gotEnc.Encode(tc.v)
			requireSameResult(t, wantBuf.Bytes(), wantErr, gotBuf.Bytes(), gotErr)

			want, wantErr = stdjson.MarshalIndent(tc.v, "", "  ")
			got, gotErr = jsoncolor.MarshalIndent(tc.v, "", "  ")
			requireSameResult(t, want, wantErr, got, gotErr)

			// A prefix and indent that are not whitespace: the method's
			// output must be indented once, by jsoncolor, not also by the
			// encoder that runs the method.
			want, wantErr = stdjson.MarshalIndent(tc.v, ">>", "--")
			got, gotErr = jsoncolor.MarshalIndent(tc.v, ">>", "--")
			requireSameResult(t, want, wantErr, got, gotErr)

			wantBuf.Reset()
			gotBuf.Reset()
			wantEnc = stdjson.NewEncoder(&wantBuf)
			wantEnc.SetIndent(">>", "--")
			gotEnc = jsoncolor.NewEncoder(&gotBuf)
			gotEnc.SetIndent(">>", "--")
			wantErr = wantEnc.Encode(tc.v)
			gotErr = gotEnc.Encode(tc.v)
			requireSameResult(t, wantBuf.Bytes(), wantErr, gotBuf.Bytes(), gotErr)
		})
	}
}

// TestMarshal_MarshalJSONToDepthMatchesStdlib verifies that MarshalJSONTo
// output that, with the containers around it, nests more than 10000 deep
// fails as it does in encoding/json.
func TestMarshal_MarshalJSONToDepthMatchesStdlib(t *testing.T) {
	deep := strings.Repeat("[", 9998) + "0" + strings.Repeat("]", 9998)
	values := []any{
		mToDeep(10000), mToDeep(10001),
		[]mToDeep{10000},
		map[string]any{"a": []mToDeep{9999}},
		// Too deep on its own as well as in place.
		map[string]any{"abc": []any{1, mToDeep(10001)}},
		[]any{"<", mToDeep(10001)},
	}
	// encoding/json reports the offset in what the method wrote, before its
	// whitespace is dropped and HTML characters escaped.
	for _, prefix := range []string{`{"a":"<","b":`, `{"a":"\u003c","b":`, "{\n \"a\"  :  \"<\", \"b\" : "} {
		values = append(values, [][][]mToValue{{{mToValue(prefix + deep + "}")}}})
	}
	for _, v := range values {
		want, wantErr := stdjson.Marshal(v)
		got, gotErr := jsoncolor.Marshal(v)
		requireSameDepthResult(t, want, wantErr, got, gotErr)
	}
}

// mToWhere writes 10000 nested arrays when called at the top level, and
// invalid JSON anywhere else.
type mToWhere struct{}

func (mToWhere) MarshalJSONTo(e *jsontext.Encoder) error {
	if e.StackDepth() > 0 {
		return e.WriteValue(jsontext.Value("!"))
	}
	return mToDeep(10000).MarshalJSONTo(e)
}

// TestMarshal_MarshalJSONToDepthOffsetKept verifies that a method whose
// output is too deep where jsoncolor runs it, but invalid where encoding/json
// runs it, keeps the offset jsoncolor scanned rather than taking the offset of
// encoding/json's different error. jsoncolor runs the method at the top level
// (see #90), so the error itself differs from encoding/json's.
func TestMarshal_MarshalJSONToDepthOffsetKept(t *testing.T) {
	_, wantErr := stdjson.Marshal([]mToWhere{{}})
	require.ErrorContains(t, wantErr, "invalid character '!'")

	_, err := jsoncolor.Marshal([]mToWhere{{}})
	var se *jsoncolor.SyntaxError
	require.ErrorAs(t, err, &se)
	require.Equal(t, "exceeded max depth", se.Error())
	// Past the slice's "[" and the method's 10000 "[".
	require.Equal(t, int64(10001), se.Offset)
}

// TestUnmarshal_UnmarshalJSONFromStringOption verifies that a ",string" field
// whose type has only UnmarshalJSONFrom is decoded with the method, which
// takes precedence over the option, as in encoding/json (#90).
func TestUnmarshal_UnmarshalJSONFromStringOption(t *testing.T) {
	var want, got struct {
		A uFromInt `json:"a,string"`
	}
	require.NoError(t, stdjson.Unmarshal([]byte(`{"a":"3"}`), &want))
	require.NoError(t, jsoncolor.Unmarshal([]byte(`{"a":"3"}`), &got))
	require.Equal(t, want, got)
}
