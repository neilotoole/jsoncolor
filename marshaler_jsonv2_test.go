//go:build goexperiment.jsonv2

package jsoncolor_test

import (
	"bytes"
	stdjson "encoding/json"
	"encoding/json/jsontext"
	"errors"
	"testing"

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

// TestMarshal_MarshalJSONToMatchesStdlib verifies MarshalJSONTo handling
// against encoding/json, via Marshal and via an Encoder without HTML
// escaping.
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
		})
	}
}
