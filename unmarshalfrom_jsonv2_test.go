//go:build goexperiment.jsonv2

package jsoncolor_test

import (
	"bytes"
	stdjson "encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// Types with UnmarshalJSONFrom for TestUnmarshal_UnmarshalJSONFromMatchesStdlib.
type (
	// ufValue stores the value it reads, prefixed by "F:".
	ufValue struct{ S string }
	// ufErr fails without reading.
	ufErr struct{ S string }
	// ufUnsupported declines, without reading, so its UnmarshalJSON is used.
	ufUnsupported struct{ S string }
	// ufUnsupportedPlain declines, without reading, so it decodes as a
	// struct.
	ufUnsupportedPlain struct{ A int }
	// ufAll has every unmarshaling method: UnmarshalJSONFrom is used.
	ufAll struct{ S string }
	// ufAny decodes the value into an any, through json/v2, with the
	// options it is called with.
	ufAny struct{ V any }
	// ufNone reads nothing, which json/v2 reports.
	ufNone struct{ S string }
	// ufInt is an integer type with UnmarshalJSONFrom.
	ufInt int
	// ufByte is a byte type with UnmarshalJSONFrom.
	ufByte byte
	// ufOuter has ufValue's method, promoted from its embedded field.
	ufOuter struct {
		ufValue
		B int
	}
)

func (u *ufValue) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	v, err := dec.ReadValue()
	if err != nil {
		return err
	}
	u.S = "F:" + string(v)
	return nil
}

func (u *ufErr) UnmarshalJSONFrom(*jsontext.Decoder) error { return errors.New("ufErr: refused") }

func (u *ufUnsupported) UnmarshalJSONFrom(*jsontext.Decoder) error { return errors.ErrUnsupported }

func (u *ufUnsupported) UnmarshalJSON(b []byte) error {
	u.S = "J:" + string(b)
	return nil
}

func (u *ufUnsupportedPlain) UnmarshalJSONFrom(*jsontext.Decoder) error {
	return errors.ErrUnsupported
}

func (u *ufAll) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	v, err := dec.ReadValue()
	if err != nil {
		return err
	}
	u.S = "F:" + string(v)
	return nil
}

func (u *ufAll) UnmarshalJSON(b []byte) error {
	u.S = "J:" + string(b)
	return nil
}

func (u *ufAll) UnmarshalText(b []byte) error {
	u.S = "T:" + string(b)
	return nil
}

func (u *ufAny) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	return jsonv2.UnmarshalDecode(dec, &u.V)
}

func (u *ufNone) UnmarshalJSONFrom(*jsontext.Decoder) error { return nil }

func (u *ufInt) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	v, err := dec.ReadValue()
	if err != nil {
		return err
	}
	*u = ufInt(len(v))
	return nil
}

func (u *ufByte) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	v, err := dec.ReadValue()
	if err != nil {
		return err
	}
	*u = ufByte('a' + len(v))
	return nil
}

// unmarshalFromInputs are the JSON values decoded into each destination.
var unmarshalFromInputs = []string{
	`"x"`, `"YWJj"`, `1`, `-2.5`, `true`, `null`, `{}`, `{"A":1,"S":"s"}`, `[]`, `[1,"a"]`,
	` "padded" `, `{"A":{"B":[1,2,{"C":null}]}}`, `12345678901234567890`,
}

// TestUnmarshal_UnmarshalJSONFromMatchesStdlib decodes each of
// unmarshalFromInputs, alone and as a field, element or map value, into
// types with UnmarshalJSONFrom, and requires what encoding/json gives: the
// same value and the same error, by type and message.
func TestUnmarshal_UnmarshalJSONFromMatchesStdlib(t *testing.T) {
	ip := func(v ufValue) *ufValue { return &v }
	dests := []struct {
		name string
		mk   func() any
		wrap func(in string) string // the document holding the input
	}{
		{"value", func() any { return &ufValue{S: "orig"} }, nil},
		{"pointer", func() any { var p *ufValue; return &p }, nil},
		{"pointer-set", func() any { return func() any { p := ip(ufValue{S: "orig"}); return &p }() }, nil},
		{"err", func() any { return &ufErr{} }, nil},
		{"unsupported", func() any { return &ufUnsupported{} }, nil},
		{"unsupported-plain", func() any { return &ufUnsupportedPlain{A: 7} }, nil},
		{"all", func() any { return &ufAll{} }, nil},
		{"any", func() any { return &ufAny{} }, nil},
		{"none", func() any { return &ufNone{} }, nil},
		{"int", func() any { var n ufInt; return &n }, nil},
		{"outer", func() any { return &ufOuter{B: 3} }, nil},
		{"field", func() any {
			return &struct {
				A int
				X ufValue
			}{}
		}, func(in string) string { return `{"A":1,"X":` + in + `}` }},
		{"field-pointer", func() any {
			return &struct{ X *ufValue }{}
		}, func(in string) string { return `{"X":` + in + `}` }},
		{"field-err", func() any {
			return &struct{ X ufErr }{}
		}, func(in string) string { return `{"X":` + in + `}` }},
		{"field-unsupported-plain", func() any {
			return &struct{ X ufUnsupportedPlain }{}
		}, func(in string) string { return `{"X":` + in + `}` }},
		{"field-string-option", func() any {
			return &struct {
				X ufInt `json:",string"`
			}{}
		}, func(in string) string { return `{"X":` + in + `}` }},
		{"slice", func() any { return &[]ufValue{} }, func(in string) string { return `[` + in + `,` + in + `]` }},
		{"array", func() any { return &[2]ufValue{} }, func(in string) string { return `[` + in + `]` }},
		{"map-value", func() any { return &map[string]ufValue{} }, func(in string) string { return `{"k":` + in + `}` }},
		{"map-key", func() any { return &map[ufInt]int{} }, func(in string) string {
			if strings.HasPrefix(strings.TrimSpace(in), `"`) {
				return `{` + in + `:1}`
			}
			return `{"` + strings.TrimSpace(in) + `":1}`
		}},
		{"embeds-number", func() any { return &struct{ stdjson.Number }{} }, nil},
		{"field-number-string-option", func() any {
			return &struct {
				N stdjson.Number `json:",string"`
			}{}
		}, func(in string) string { return `{"N":` + in + `}` }},
		{"any-holding-pointer", func() any { var x any = &ufValue{}; return &x }, nil},
		{"bytes-of-method-byte", func() any { return &[]ufByte{} }, nil},
	}
	// The inputs used, where not all are. Into a slice, a value that isn't
	// an array, a string or null gives an *UnmarshalTypeError whose Value
	// differs from encoding/json's, for every slice type (#90). As a map
	// key, an input with a string inside isn't valid JSON.
	only := map[string]func(in string) bool{
		"bytes-of-method-byte": func(in string) bool { return strings.IndexAny(in[:1], `["n`) == 0 },
		"map-key":              func(in string) bool { return !strings.Contains(strings.Trim(in, ` "`), `"`) },
	}
	for _, dst := range dests {
		for _, in := range unmarshalFromInputs {
			if f := only[dst.name]; f != nil && !f(in) {
				continue
			}
			doc := in
			if dst.wrap != nil {
				doc = dst.wrap(in)
			}
			t.Run(dst.name+"/"+in, func(t *testing.T) {
				want, got := dst.mk(), dst.mk()
				wantErr := stdjson.Unmarshal([]byte(doc), want)
				gotErr := jsoncolor.Unmarshal([]byte(doc), got)
				require.Equal(t, showDeep(reflect.ValueOf(want).Elem()), showDeep(reflect.ValueOf(got).Elem()), "value; doc %s", doc)
				requireSameUnmarshalFromError(t, wantErr, gotErr)
			})
		}
	}
}

// TestDecoder_UnmarshalJSONFromOptions checks that a Decoder's UseNumber
// and DisallowUnknownFields reach what UnmarshalJSONFrom decodes, as in
// encoding/json.
func TestDecoder_UnmarshalJSONFromOptions(t *testing.T) {
	const doc = `{"V":{"N":1.5,"M":{"X":1}}}`
	for _, useNumber := range []bool{false, true} {
		std := stdjson.NewDecoder(bytes.NewReader([]byte(doc)))
		jc := jsoncolor.NewDecoder(bytes.NewReader([]byte(doc)))
		if useNumber {
			std.UseNumber()
			jc.UseNumber()
		}
		var want, got struct{ V ufAny }
		require.NoError(t, std.Decode(&want))
		require.NoError(t, jc.Decode(&got))
		require.Equal(t, fmt.Sprintf("%#v", want), fmt.Sprintf("%#v", got), "UseNumber %v", useNumber)
	}

	type inner struct{ A int }
	type wrapped struct{ X ufStrict }
	_ = inner{}
	for _, in := range []string{`{"X":{"A":1}}`, `{"X":{"A":1,"B":2}}`} {
		std := stdjson.NewDecoder(bytes.NewReader([]byte(in)))
		jc := jsoncolor.NewDecoder(bytes.NewReader([]byte(in)))
		std.DisallowUnknownFields()
		jc.DisallowUnknownFields()
		var want, got wrapped
		wantErr := std.Decode(&want)
		gotErr := jc.Decode(&got)
		require.Equal(t, want, got, in)
		require.Equal(t, fmt.Sprint(wantErr), fmt.Sprint(gotErr), in)
	}
}

// ufStrict decodes the value into a struct through json/v2, with the
// options it is called with.
type ufStrict struct{ A int }

func (u *ufStrict) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	var v struct{ A int }
	if err := jsonv2.UnmarshalDecode(dec, &v); err != nil {
		return err
	}
	u.A = v.A
	return nil
}

// showDeep formats v, following pointers and interfaces, so that values
// that hold equal pointers compare equal.
func showDeep(v reflect.Value) string {
	switch v.Kind() { //nolint:exhaustive // the rest are formatted as they are
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return "nil"
		}
		if v.Kind() == reflect.Interface {
			return "(" + v.Elem().Type().String() + ")" + showDeep(v.Elem())
		}
		return "&" + showDeep(v.Elem())
	case reflect.Struct:
		parts := make([]string, v.NumField())
		for i := range parts {
			parts[i] = v.Type().Field(i).Name + ":" + showDeep(v.Field(i))
		}
		return v.Type().String() + "{" + strings.Join(parts, " ") + "}"
	case reflect.Slice, reflect.Array:
		if v.Kind() == reflect.Slice && v.IsNil() {
			return "nil"
		}
		parts := make([]string, v.Len())
		for i := range parts {
			parts[i] = showDeep(v.Index(i))
		}
		return "[" + strings.Join(parts, " ") + "]"
	case reflect.Map:
		if v.IsNil() {
			return "nil"
		}
		var parts []string
		for it := v.MapRange(); it.Next(); {
			parts = append(parts, showDeep(it.Key())+":"+showDeep(it.Value()))
		}
		slices.Sort(parts)
		return "map[" + strings.Join(parts, " ") + "]"
	}
	return fmt.Sprintf("%#v", v)
}

// requireSameUnmarshalFromError requires got to be the error want is: of
// the same type, and for an *UnmarshalTypeError with the same Value, Type
// and Err, or otherwise with the same message. As in
// TestUnmarshal_MapKeyMatchesStdlib, an *UnmarshalTypeError's Field and
// Struct, which jsoncolor names differently, aren't compared.
func requireSameUnmarshalFromError(t *testing.T, want, got error) {
	t.Helper()
	if want == nil {
		require.NoError(t, got)
		return
	}
	require.Error(t, got, "encoding/json: %v", want)
	require.IsType(t, want, got, "encoding/json: %v; jsoncolor: %v", want, got)
	var wantTE, gotTE *stdjson.UnmarshalTypeError
	if !errors.As(want, &wantTE) {
		require.Equal(t, want.Error(), got.Error())
		return
	}
	require.ErrorAs(t, got, &gotTE)
	require.Equal(t, wantTE.Value, gotTE.Value, "Value")
	require.Equal(t, wantTE.Type, gotTE.Type, "Type")
	require.Equal(t, fmt.Sprint(wantTE.Err), fmt.Sprint(gotTE.Err), "Err")
}
