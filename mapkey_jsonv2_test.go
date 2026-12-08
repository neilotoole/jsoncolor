//go:build goexperiment.jsonv2

package jsoncolor_test

import (
	stdjson "encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// Map key types for TestUnmarshal_MapKeyMatchesStdlib.
type (
	mkStr       string
	mkInt       int
	mkTextStr   string // string kind, with UnmarshalText
	mkTextInt   int    // integer kind, with UnmarshalText
	mkJSONInt   int    // integer kind, with UnmarshalJSON only
	mkTextValue struct{ S string }
	mkStruct    struct{ A int }
	mkPtrText   struct{ S string } // UnmarshalText on the pointer
	mkBytes     []byte
	mkByte      byte
	mkTextByte  byte // with UnmarshalText
	mkJSONByte  byte // with UnmarshalJSON
)

func (b *mkTextByte) UnmarshalText([]byte) error {
	*b = 't'
	return nil
}

func (b *mkJSONByte) UnmarshalJSON([]byte) error {
	*b = 'j'
	return nil
}

func (k *mkTextStr) UnmarshalText(b []byte) error {
	*k = mkTextStr("T:" + string(b))
	return nil
}

func (k *mkTextInt) UnmarshalText(b []byte) error {
	if string(b) == "bad" {
		return errors.New("mkTextInt: bad key")
	}
	*k = mkTextInt(len(b))
	return nil
}

func (k *mkJSONInt) UnmarshalJSON([]byte) error {
	*k = 99
	return nil
}

func (k *mkTextValue) UnmarshalText(b []byte) error {
	k.S = "V:" + string(b)
	return nil
}

func (k *mkPtrText) UnmarshalText(b []byte) error {
	k.S = "P:" + string(b)
	return nil
}

// mapKeyInputs are the object names decoded as map keys, as they appear
// in the JSON text.
var mapKeyInputs = []string{
	`1`, `+1`, `01`, `-1`, `-0`, `0`, `300`, `-129`, `256`, `1e2`, `1.5`, `-1.5e-3`,
	`9223372036854775807`, `9223372036854775808`, `18446744073709551616`, `1e400`,
	`NaN`, `Inf`, `0x10`, `1_0`, ` 1`, `1 `, `null`, `true`, `false`, `a`, ``,
	`bad`, `\u0031`, `\u006eull`, `\ud800`, "\xff",
	`-9223372036854775808`, `-9223372036854775809`, `9999999999999999999`, `18446744073709551615`,
	`YWJj`, `YWJ`, `YW Jj`, `YW\nJj`, `!!!!`,
}

// TestUnmarshal_MapKeyMatchesStdlib decodes an object with one member,
// named by each of mapKeyInputs, and a few other objects and null, into an
// empty map of each key type, and requires the result encoding/json gives
// (#107): the same map, the same error type, and for an
// *UnmarshalTypeError the same Value, Type and Err. As in
// TestUnmarshal_StringOptionMatchesStdlib, its Field and Struct aren't
// compared.
func TestUnmarshal_MapKeyMatchesStdlib(t *testing.T) {
	dests := []struct {
		name string
		mk   func() any
	}{
		{"string", func() any { return &map[string]int{} }},
		{"named-string", func() any { return &map[mkStr]int{} }},
		{"number", func() any { return &map[stdjson.Number]int{} }},
		{"int", func() any { return &map[int]int{} }},
		{"int8", func() any { return &map[int8]int{} }},
		{"int64", func() any { return &map[int64]int{} }},
		{"uint", func() any { return &map[uint]int{} }},
		{"uint8", func() any { return &map[uint8]int{} }},
		{"uintptr", func() any { return &map[uintptr]int{} }},
		{"named-int", func() any { return &map[mkInt]int{} }},
		{"float32", func() any { return &map[float32]int{} }},
		{"float64", func() any { return &map[float64]int{} }},
		{"bool", func() any { return &map[bool]int{} }},
		{"complex128", func() any { return &map[complex128]int{} }},
		{"any", func() any { return &map[any]int{} }},
		{"stringer", func() any { return &map[fmt.Stringer]int{} }},
		{"string-pointer", func() any { return &map[*string]int{} }},
		{"int-pointer", func() any { return &map[*int]int{} }},
		{"float64-pointer", func() any { return &map[*float64]int{} }},
		{"any-pointer", func() any { return &map[*any]int{} }},
		{"int-pointer-pointer", func() any { return &map[**int]int{} }},
		{"text-string", func() any { return &map[mkTextStr]int{} }},
		{"text-int", func() any { return &map[mkTextInt]int{} }},
		{"text-int-pointer", func() any { return &map[*mkTextInt]int{} }},
		{"json-int", func() any { return &map[mkJSONInt]int{} }},
		{"text-struct", func() any { return &map[mkTextValue]int{} }},
		{"text-struct-pointer", func() any { return &map[*mkPtrText]int{} }},
		{"struct", func() any { return &map[mkStruct]int{} }},
		{"bytes-pointer", func() any { return &map[*[]byte]int{} }},
		{"bytes-pointer-pointer", func() any { return &map[**[]byte]int{} }},
		{"named-bytes-pointer", func() any { return &map[*mkBytes]int{} }},
		{"named-byte-slice-pointer", func() any { return &map[*[]mkByte]int{} }},
		{"text-byte-slice-pointer", func() any { return &map[*[]mkTextByte]int{} }},
		{"json-byte-slice-pointer", func() any { return &map[*[]mkJSONByte]int{} }},
		{"raw-message-pointer", func() any { return &map[*stdjson.RawMessage]int{} }},
		{"byte-array", func() any { return &map[[3]byte]int{} }},
		{"byte-array-pointer", func() any { return &map[*[3]byte]int{} }},
		{"array", func() any { return &map[[2]int]int{} }},
	}
	docs := []string{`{}`, `null`, `{"1":1,"2":2}`, `{"1":1,"01":2}`, `{"a":1,"b":2}`}
	for _, in := range mapKeyInputs {
		docs = append(docs, `{"`+in+`":1}`)
	}
	for _, dst := range dests {
		for _, doc := range docs {
			t.Run(dst.name+"/"+doc, func(t *testing.T) {
				doc := []byte(doc)
				want, got := dst.mk(), dst.mk()
				wantErr := stdjson.Unmarshal(doc, want)
				gotErr := jsoncolor.Unmarshal(doc, got)
				require.Equal(t, showMap(want), showMap(got), "map")
				requireSameMapKeyError(t, wantErr, gotErr)
			})
		}
	}
}

// showMap formats the map v points to, with its keys sorted, following
// pointers in its keys.
func showMap(v any) string {
	m := reflect.ValueOf(v).Elem()
	if m.IsNil() {
		return "nil"
	}
	var entries []string
	for it := m.MapRange(); it.Next(); {
		k := it.Key()
		var s string
		for k.Kind() == reflect.Pointer || k.Kind() == reflect.Interface {
			if k.IsNil() {
				s += "nil"
				break
			}
			if k.Kind() == reflect.Pointer {
				s += "&"
			} else {
				s += fmt.Sprintf("(%v)", k.Elem().Type())
			}
			k = k.Elem()
		}
		if k.IsValid() && (k.Kind() != reflect.Pointer && k.Kind() != reflect.Interface) {
			s += fmt.Sprintf("%#v", k.Interface())
		}
		entries = append(entries, s+": "+fmt.Sprint(it.Value().Interface()))
	}
	slices.Sort(entries)
	return "{" + strings.Join(entries, ", ") + "}"
}

// requireSameMapKeyError requires got to be the error want is, as
// TestUnmarshal_MapKeyMatchesStdlib describes.
func requireSameMapKeyError(t *testing.T, want, got error) {
	t.Helper()
	if want == nil {
		require.NoError(t, got)
		return
	}
	require.Error(t, got, "encoding/json: %v", want)
	require.IsType(t, want, got, "encoding/json: %v; jsoncolor: %v", want, got)
	var wantTE, gotTE *stdjson.UnmarshalTypeError
	if !errors.As(want, &wantTE) {
		return
	}
	require.ErrorAs(t, got, &gotTE)
	require.Equal(t, wantTE.Value, gotTE.Value, "Value")
	require.Equal(t, wantTE.Type, gotTE.Type, "Type")
	require.Equal(t, wantTE.Err == nil, gotTE.Err == nil, "Err: %v", wantTE.Err)
	if wantTE.Err != nil {
		require.Equal(t, wantTE.Err.Error(), gotTE.Err.Error(), "Err")
	}
	require.Equal(t, errors.Is(want, strconv.ErrSyntax), errors.Is(got, strconv.ErrSyntax), "strconv.ErrSyntax")
}
