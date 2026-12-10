//go:build goexperiment.jsonv2

package jsoncolor_test

import (
	stdjson "encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// msJSON's UnmarshalJSON decodes its value into an int with json/v2, and
// so returns json/v2's error for a value that isn't a number.
type msJSON struct{ N int }

func (m *msJSON) UnmarshalJSON(b []byte) error { return jsonv2.Unmarshal(b, &m.N) }

// msText is as msJSON, for UnmarshalText.
type msText struct{ N int }

func (m *msText) UnmarshalText(b []byte) error { return jsonv2.Unmarshal(b, &m.N) }

// msUnknown's UnmarshalJSON decodes its value into a struct with json/v2,
// rejecting unknown members.
type msUnknown struct{ A int }

func (m *msUnknown) UnmarshalJSON(b []byte) error {
	var v struct{ A int }
	err := jsonv2.Unmarshal(b, &v, jsonv2.RejectUnknownMembers(true))
	m.A = v.A
	return err
}

// msBuilt's UnmarshalJSON returns a *jsonv2.SemanticError it builds.
type msBuilt struct{}

func (*msBuilt) UnmarshalJSON([]byte) error {
	return &jsonv2.SemanticError{JSONKind: '"', GoType: reflect.TypeFor[int](), Err: errMethod}
}

// msWrapped's UnmarshalJSON returns json/v2's error wrapped, which
// encoding/json doesn't convert.
type msWrapped struct{ N int }

func (m *msWrapped) UnmarshalJSON(b []byte) error {
	if err := jsonv2.Unmarshal(b, &m.N); err != nil {
		return fmt.Errorf("msWrapped: %w", err)
	}
	return nil
}

// TestUnmarshal_MethodSemanticErrorMatchesStdlib: a *jsonv2.SemanticError
// that an UnmarshalJSON or UnmarshalText method returns is converted as
// encoding/json converts it, to an *UnmarshalTypeError or the error for an
// unknown field, as it already was from UnmarshalJSONFrom.
func TestUnmarshal_MethodSemanticErrorMatchesStdlib(t *testing.T) {
	type dst struct {
		name string
		in   func(v string) string
		new  func(v any) any
	}
	dsts := []dst{
		{"top", func(v string) string { return v }, func(v any) any { return v }},
		{"field", func(v string) string { return `{"X":` + v + `}` }, func(v any) any {
			return reflect.New(reflect.StructOf([]reflect.StructField{{Name: "X", Type: reflect.TypeOf(v).Elem()}})).Interface()
		}},
		{"slice", func(v string) string { return `[0,` + v + `]` }, func(v any) any {
			return reflect.New(reflect.SliceOf(reflect.TypeOf(v).Elem())).Interface()
		}},
		{"map", func(v string) string { return `{"k":` + v + `}` }, func(v any) any {
			return reflect.New(reflect.MapOf(reflect.TypeFor[string](), reflect.TypeOf(v).Elem())).Interface()
		}},
	}
	methods := []struct {
		name string
		in   string
		new  func() any
	}{
		{"json", `"x"`, func() any { return new(msJSON) }},
		{"text", `"\"x\""`, func() any { return new(msText) }},
		{"unknown", `{"B":1}`, func() any { return new(msUnknown) }},
		{"built", `1`, func() any { return new(msBuilt) }},
		{"wrapped", `"x"`, func() any { return new(msWrapped) }},
	}
	for _, m := range methods {
		for _, d := range dsts {
			if d.name == "slice" && m.name == "text" {
				// 0 isn't a string for UnmarshalText.
				continue
			}
			t.Run(m.name+"/"+d.name, func(t *testing.T) {
				in := d.in(m.in)
				want := stdjson.Unmarshal([]byte(in), d.new(m.new()))
				got := jsoncolor.Unmarshal([]byte(in), d.new(m.new()))
				require.Error(t, want)
				require.IsType(t, want, got, "%v", got)
				require.Equal(t, want.Error(), got.Error())
				var wantTE, gotTE *stdjson.UnmarshalTypeError
				if errorsAs(want, &wantTE) {
					require.True(t, errorsAs(got, &gotTE))
					require.Equal(t, *wantTE, *gotTE)
				}

				want = stdjson.NewDecoder(strings.NewReader(in)).Decode(d.new(m.new()))
				got = jsoncolor.NewDecoder(strings.NewReader(in)).Decode(d.new(m.new()))
				require.IsType(t, want, got, "Decoder: %v", got)
				require.Equal(t, want.Error(), got.Error(), "Decoder")
			})
		}
	}
}
