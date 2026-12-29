package json_test

import (
	"bytes"
	stdjson "encoding/json"
	"encoding/json/jsontext"
	stdjson2 "encoding/json/v2"
	"errors"
	"reflect"
	"testing"

	jsoncolor2 "github.com/neilotoole/jsoncolor/v2"
)

// matchStdlib checks that Marshal with the default palette returns stdlib's
// error, or stdlib's text once colors are stripped.
func matchStdlib(t *testing.T, value any, opts ...jsoncolor2.Options) {
	t.Helper()
	want, wantErr := stdjson2.Marshal(value, opts...)
	got, err := jsoncolor2.Marshal(value, append(opts, jsoncolor2.DefaultPalette())...)
	if !reflect.DeepEqual(err, wantErr) {
		t.Errorf("error = %v, want %v", err, wantErr)
		return
	}
	if stripped := ansi.ReplaceAll(got, nil); wantErr == nil && !bytes.Equal(stripped, want) {
		t.Errorf("Marshal = %s, want %s", stripped, want)
	}
}

// onlyDecode has a decode method only, which makes stdlib marshal an empty
// omitempty field of its type rather than omit it unseen.
type onlyDecode string

func (*onlyDecode) UnmarshalText([]byte) error { return nil }

// declines has a MarshalJSONTo method that declines, so stdlib encodes the
// struct as usual.
type declines struct {
	X string `json:"x,omitempty,string"`
}

func (declines) MarshalJSONTo(*jsontext.Encoder) error { return errors.ErrUnsupported }

// pointerJSON has a JSON method on its pointer only, which the legacy
// semantics skip for an unaddressable value.
type pointerJSON struct {
	X string `json:"x,omitempty,string"`
}

func (*pointerJSON) MarshalJSON() ([]byte, error) { return []byte(`"method"`), nil }

// recovers encodes a struct that stdlib rejects, then writes an object of
// its own with the same member name.
type recovers int

// rejected has a misspelled option, which stdlib rejects before it writes
// anything.
type rejected struct {
	A string `json:"x,omitempty,string"`
	B string `json:"y,omitEmpty"`
}

func (recovers) MarshalJSONTo(enc *jsontext.Encoder) error {
	if err := stdjson2.MarshalEncode(enc, rejected{}); err == nil {
		return errors.New("stdlib accepted the struct")
	}
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	if err := enc.WriteToken(jsontext.String("x")); err != nil {
		return err
	}
	if err := stdjson2.MarshalEncode(enc, ""); err != nil {
		return err
	}
	return enc.WriteToken(jsontext.EndObject)
}

type taggedInner struct {
	B string `json:"b,omitempty,string"`
}

// TestEmptyFieldsMatchStdlib checks empty fields that stdlib omits, or
// doesn't, with options that fail or keep the field if it is marshaled.
func TestEmptyFieldsMatchStdlib(t *testing.T) {
	legacyNames := []jsoncolor2.Options{stdjson.DefaultOptionsV1(), stdjson.OmitEmptyWithLegacySemantics(false)}
	tests := []struct {
		name  string
		value any
		opts  []jsoncolor2.Options
	}{
		{"omitzero then fallback", struct {
			B string            `json:"b,omitzero,omitempty,string"`
			X map[string]string `json:",embed"`
		}{X: map[string]string{"b": ""}}, nil},
		{"OmitZeroStructFields then fallback", struct {
			B string            `json:"b,omitempty,string"`
			X map[string]string `json:",embed"`
		}{X: map[string]string{"b": ""}}, []jsoncolor2.Options{jsoncolor2.OmitZeroStructFields(true)}},
		{"nil embedded pointer then fallback", struct {
			*taggedInner
			X map[string]string `json:",embed"`
		}{X: map[string]string{"b": ""}}, nil},
		{"hook recovers from a rejected struct", recovers(1), nil},
		{"decode method only", struct {
			X onlyDecode `json:"x,omitempty,string"`
		}{}, nil},
		{"decode method only, legacy string", struct {
			X onlyDecode `json:"x,omitempty,string"`
		}{}, []jsoncolor2.Options{stdjson.StringifyWithLegacySemantics(true)}},
		{"caller empties the value", struct {
			X string `json:"x,omitempty,string"`
		}{X: "a"}, []jsoncolor2.Options{jsoncolor2.WithMarshalers(jsoncolor2.MarshalToFunc(
			func(_ *jsontext.Encoder, s *string) error { *s = ""; return errors.ErrUnsupported }))}},
		{"nil MarshalerTo interface", struct {
			X jsoncolor2.MarshalerTo `json:"x,omitempty,string"`
		}{}, nil},
		{"nil TextMarshaler interface", struct {
			X interface{ MarshalText() ([]byte, error) } `json:"x,omitempty,string"`
		}{}, nil},
		{"method declines", declines{}, nil},
		{"legacy semantics skip a pointer method", pointerJSON{}, []jsoncolor2.Options{stdjson.CallMethodsWithLegacySemantics(true)}},
		{"legacy errors, malformed name", struct {
			X string `json:"a\\b,omitempty,string"`
		}{}, legacyNames},
		{"legacy errors, invalid UTF-8 name", struct {
			X string `json:"\xff,omitempty,string"`
		}{}, legacyNames},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { matchStdlib(t, tt.value, tt.opts...) })
	}
}

// TestEmptyFieldAtMaxDepth checks an empty omitempty array as deep as stdlib
// allows a value to be.
func TestEmptyFieldAtMaxDepth(t *testing.T) {
	type leaf struct {
		A [0]int `json:"a,omitempty"`
	}
	nest := func(depth int) any {
		value := any(leaf{})
		for range depth {
			value = []any{value}
		}
		return value
	}
	// Find the deepest nesting that stdlib encodes.
	lo, hi := 0, 20000
	for lo+1 < hi {
		mid := (lo + hi) / 2
		if _, err := stdjson2.Marshal(nest(mid)); err == nil {
			lo = mid
		} else {
			hi = mid
		}
	}
	value := nest(lo)
	matchStdlib(t, value)
}
