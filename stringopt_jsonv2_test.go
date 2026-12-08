//go:build goexperiment.jsonv2

package jsoncolor_test

import (
	stdjson "encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// stringOptionInputs are JSON values for a struct field with the string
// option: values of each kind, and strings holding numbers in and out of
// Go's and JSON's syntax, bools, null, JSON strings, and broken ones.
var stringOptionInputs = []string{
	"null",
	"12",
	"0.0",
	"true",
	"{}",
	"[]",
	"\"12\"",
	"\"-12\"",
	"\"+12\"",
	"\"+0\"",
	"\"012\"",
	"\"0\"",
	"\"-0\"",
	"\"1.5\"",
	"\"1e2\"",
	"\"-0.0\"",
	"\"0x10\"",
	"\"0x1p3\"",
	"\"1_000\"",
	"\"300\"",
	"\"-1\"",
	"\"9223372036854775808\"",
	"\"127\"",
	"\"-128\"",
	"\"128\"",
	"\"256\"",
	"\"65536\"",
	"\"2147483648\"",
	"\"-2147483649\"",
	"\"4294967296\"",
	"\"-9223372036854775809\"",
	"\"18446744073709551615\"",
	"\"18446744073709551616\"",
	"\"999999999999999999\"",
	"\"1000000000000000000\"",
	"\"-0001\"",
	"\"1.5e400\"",
	"\"1e400\"",
	"\"NaN\"",
	"\"Inf\"",
	"\"-Infinity\"",
	"\" 12\"",
	"\"12 \"",
	"\"\\t1\"",
	"\"1\\n\"",
	"\"\"",
	"\"null\"",
	"\"\\u006eull\"",
	"\"true\"",
	"\"false\"",
	"\"abc\"",
	"\"{}\"",
	"\"[]\"",
	"\"\\u0031\\u0032\"",
	"\"\xbf\"",
	"\"\\\"abc\\\"\"",
	"\"\\\"\\\"\"",
	"\"\\\"12\"",
	"\"\\\"a\\\"b\"",
	"\"\\\"a\\\" \"",
	"\"\\\"\\\\q\\\"\"",
	"\"\\\"\\\\u12\\\"\"",
	"\"\\\"a\\tb\\\"\"",
	"\"\\\"\\\\u00e9\\\"\"",
	"\"\\\"\\\\ud800\\\\udc00\\\"\"",
	"\"\\\"\\\\ud800\\\"\"",
	"\"\\\"\\\\ud800\\\\u0041\\\"\"",
	"\"\\\"null\\\"\"",
}

// TestUnmarshal_StringOptionMatchesStdlib decodes stringOptionInputs into
// struct fields of each kind the string option applies to, as values and
// as pointers, nil and not, starting from a value other than zero. It
// requires the value and error encoding/json gives (#90): the same value
// left in the field, the same error type, and for an *UnmarshalTypeError
// the same Value, Type and Err. Its Field and Struct aren't compared:
// jsoncolor names them differently for every error from a struct field.
//
// A **int field isn't included: the option doesn't apply to it, in
// encoding/json or jsoncolor, which decode null into it differently.
func TestUnmarshal_StringOptionMatchesStdlib(t *testing.T) {
	type (
		myInt int
		myStr string
	)
	ip := func(v int) *int { return &v }
	dests := []struct {
		name string
		mk   func() any
	}{
		{"int", func() any {
			return &struct {
				X int `json:",string"`
			}{7}
		}},
		{"int8", func() any {
			return &struct {
				X int8 `json:",string"`
			}{7}
		}},
		{"int16", func() any {
			return &struct {
				X int16 `json:",string"`
			}{7}
		}},
		{"int32", func() any {
			return &struct {
				X int32 `json:",string"`
			}{7}
		}},
		{"int64", func() any {
			return &struct {
				X int64 `json:",string"`
			}{7}
		}},
		{"uint", func() any {
			return &struct {
				X uint `json:",string"`
			}{7}
		}},
		{"uint8", func() any {
			return &struct {
				X uint8 `json:",string"`
			}{7}
		}},
		{"uint16", func() any {
			return &struct {
				X uint16 `json:",string"`
			}{7}
		}},
		{"uint32", func() any {
			return &struct {
				X uint32 `json:",string"`
			}{7}
		}},
		{"uint64", func() any {
			return &struct {
				X uint64 `json:",string"`
			}{7}
		}},
		{"uintptr", func() any {
			return &struct {
				X uintptr `json:",string"`
			}{7}
		}},
		{"float64", func() any {
			return &struct {
				X float64 `json:",string"`
			}{7.5}
		}},
		{"float32", func() any {
			return &struct {
				X float32 `json:",string"`
			}{7.5}
		}},
		{"bool", func() any {
			return &struct {
				X bool `json:",string"`
			}{true}
		}},
		{"string", func() any {
			return &struct {
				X string `json:",string"`
			}{"orig"}
		}},
		{"named-int", func() any {
			return &struct {
				X myInt `json:",string"`
			}{7}
		}},
		{"named-string", func() any {
			return &struct {
				X myStr `json:",string"`
			}{"orig"}
		}},
		{"int-pointer", func() any {
			return &struct {
				X *int `json:",string"`
			}{ip(7)}
		}},
		{"int-pointer-nil", func() any {
			return &struct {
				X *int `json:",string"`
			}{}
		}},
		{"named-int-pointer-nil", func() any {
			return &struct {
				X *myInt `json:",string"`
			}{}
		}},
		{"uint-pointer", func() any {
			u := uint(7)
			return &struct {
				X *uint `json:",string"`
			}{&u}
		}},
		{"float64-pointer", func() any {
			f := 7.5
			return &struct {
				X *float64 `json:",string"`
			}{&f}
		}},
		{"bool-pointer", func() any {
			b := true
			return &struct {
				X *bool `json:",string"`
			}{&b}
		}},
		{"string-pointer", func() any {
			s := "orig"
			return &struct {
				X *string `json:",string"`
			}{&s}
		}},
		{"string-pointer-nil", func() any {
			return &struct {
				X *string `json:",string"`
			}{}
		}},
	}
	for _, dst := range dests {
		for _, in := range stringOptionInputs {
			t.Run(dst.name+"/"+in, func(t *testing.T) {
				doc := []byte(`{"X":` + in + `}`)
				want, got := dst.mk(), dst.mk()
				wantErr := stdjson.Unmarshal(doc, want)
				gotErr := jsoncolor.Unmarshal(doc, got)
				require.Equal(t, showField(want), showField(got), "value")
				requireSameStringOptionError(t, wantErr, gotErr)
			})
		}
	}
}

// showField formats the field X of the struct v points to, following
// pointers, so that NaN compares equal to itself.
func showField(v any) string {
	x := reflect.ValueOf(v).Elem().FieldByName("X")
	var s string
	for x.Kind() == reflect.Pointer {
		if x.IsNil() {
			return s + "nil"
		}
		s += "&"
		x = x.Elem()
	}
	return s + fmt.Sprintf("%#v", x.Interface())
}

// requireSameStringOptionError requires got to be the error want is, as
// TestUnmarshal_StringOptionMatchesStdlib describes.
func requireSameStringOptionError(t *testing.T, want, got error) {
	t.Helper()
	if want == nil {
		require.NoError(t, got)
		return
	}
	require.Error(t, got, "encoding/json: %v", want)
	require.IsType(t, want, got)
	var wantTE, gotTE *stdjson.UnmarshalTypeError
	require.True(t, errors.As(want, &wantTE), "encoding/json: %v", want)
	require.ErrorAs(t, got, &gotTE)
	require.Equal(t, wantTE.Value, gotTE.Value, "Value")
	require.Equal(t, wantTE.Type, gotTE.Type, "Type")
	require.Equal(t, wantTE.Err == nil, gotTE.Err == nil, "Err: %v", wantTE.Err)
	if wantTE.Err != nil {
		require.IsType(t, wantTE.Err, gotTE.Err)
		require.Equal(t, wantTE.Err.Error(), gotTE.Err.Error(), "Err")
	}
	require.Equal(t, errors.Is(want, strconv.ErrSyntax), errors.Is(got, strconv.ErrSyntax), "strconv.ErrSyntax")
}
