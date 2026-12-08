package jsoncolor_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// errMethod is the error the decoding methods of the me* types return, the
// same error each time, as a method may return a prebuilt error.
var errMethod = &jsoncolor.UnmarshalTypeError{Value: "method", Type: reflect.TypeFor[int]()}

type (
	meJSON    struct{}
	meText    struct{}
	meWrapped struct{}
	MeInner   struct{ X meJSON }
	// meAny is a named empty interface, decoded as interface{} is.
	meAny interface{}
)

func (*meJSON) UnmarshalJSON([]byte) error    { return errMethod }
func (*meText) UnmarshalText([]byte) error    { return errMethod }
func (*meWrapped) UnmarshalJSON([]byte) error { return fmt.Errorf("meWrapped: %w", errMethod) }

// methodErrorCase is a document whose decoding into dst fails with an error
// from a decoding method that returns errMethod.
type methodErrorCase struct {
	name string
	in   string
	dst  func() any
	// want is the error, if it isn't errMethod itself.
	want string
}

func methodErrorCases() []methodErrorCase {
	return []methodErrorCase{
		{name: "top", in: `1`, dst: func() any { return &meJSON{} }},
		{name: "field", in: `{"X":1}`, dst: func() any { return &struct{ X meJSON }{} }},
		{name: "nested-field", in: `{"A":{"X":1}}`, dst: func() any { return &struct{ A MeInner }{} }},
		{name: "pointer-field", in: `{"X":1}`, dst: func() any { return &struct{ X *meJSON }{} }},
		{name: "embedded-pointer", in: `{"X":1}`, dst: func() any { return &struct{ *MeInner }{} }},
		{name: "slice", in: `[1]`, dst: func() any { return &[]meJSON{} }},
		{name: "array", in: `[1]`, dst: func() any { return &[1]meJSON{} }},
		{name: "map-value", in: `{"k":1}`, dst: func() any { return &map[string]meJSON{} }},
		{name: "slice-field", in: `{"X":[1]}`, dst: func() any { return &struct{ X []meJSON }{} }},
		{name: "map-in-slice", in: `[{"k":1}]`, dst: func() any { return &[]map[string]meJSON{} }},
		{
			name: "interface-field", in: `{"X":1}`,
			dst: func() any { return &struct{ X json.Unmarshaler }{X: &meJSON{}} },
		},
		{
			name: "any-field", in: `{"X":1}`,
			dst: func() any { return &struct{ X any }{X: &meJSON{}} },
		},
		{
			name: "named-any-field", in: `{"X":1}`,
			dst: func() any { return &struct{ X meAny }{X: &meJSON{}} },
		},
		{
			name: "any-text-field", in: `{"X":"a"}`,
			dst: func() any { return &struct{ X any }{X: &meText{}} },
		},
		{
			name: "any-wrapped-field", in: `{"X":1}`, dst: func() any { return &struct{ X any }{X: &meWrapped{}} },
			want: "meWrapped: " + errMethod.Error(),
		},
		{name: "text-field", in: `{"X":"a"}`, dst: func() any { return &struct{ X meText }{} }},
		{name: "text-slice", in: `["a"]`, dst: func() any { return &[]meText{} }},
		{name: "text-key", in: `{"a":1}`, dst: func() any { return &map[meText]int{} }},
		{name: "text-key-field", in: `{"M":{"a":1}}`, dst: func() any { return &struct{ M map[meText]int }{} }},
		{
			name: "wrapped-field", in: `{"X":1}`, dst: func() any { return &struct{ X meWrapped }{} },
			want: "meWrapped: " + errMethod.Error(),
		},
	}
}

// TestUnmarshal_MethodErrorUntouched checks that an error from a value's
// UnmarshalJSON or UnmarshalText method is returned as it is, as in Go
// 1.27's encoding/json, in both experiment modes: not changed to add the
// path of a struct field, element or map key (#125). (Without the jsonv2
// experiment, encoding/json adds a struct field's path to it, in place;
// jsoncolor follows the default.) TestUnmarshal_MethodErrorMatchesStdlib
// compares with encoding/json, under the jsonv2 experiment.
func TestUnmarshal_MethodErrorUntouched(t *testing.T) {
	decoders := []struct {
		name   string
		decode func(in string, dst any) error
	}{
		{name: "Unmarshal", decode: func(in string, dst any) error {
			return jsoncolor.Unmarshal([]byte(in), dst)
		}},
		{name: "Parse", decode: func(in string, dst any) error {
			_, err := jsoncolor.Parse([]byte(in), dst, 0)
			return err
		}},
		{name: "Decoder", decode: func(in string, dst any) error {
			return jsoncolor.NewDecoder(bytes.NewReader([]byte(in))).Decode(dst)
		}},
	}
	for _, tc := range methodErrorCases() {
		for _, dc := range decoders {
			t.Run(tc.name+"/"+dc.name, func(t *testing.T) {
				// Twice, as a path added in place would grow each time.
				for range 2 {
					err := dc.decode(tc.in, tc.dst())
					if tc.want == "" {
						require.True(t, err == error(errMethod), "got %T: %v", err, err) //nolint:errorlint // the same error
					} else {
						require.ErrorIs(t, err, errMethod)
						require.EqualError(t, err, tc.want)
					}
					require.Empty(t, errMethod.Field)
					require.Empty(t, errMethod.Struct)
				}
			})
		}
	}
}

// TestUnmarshal_MethodErrorConcurrent decodes, at once, into independent
// values whose method returns the same error. With -race, that reports a
// data race if the error is changed (#125).
func TestUnmarshal_MethodErrorConcurrent(t *testing.T) {
	dsts := []func() any{
		func() any { return &struct{ A struct{ X []meJSON } }{} },
		// Through an interface holding a pointer.
		func() any { return &struct{ A struct{ X []any } }{A: struct{ X []any }{X: []any{&meJSON{}}}} },
	}
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Go(func() {
			for j := range 100 {
				err := jsoncolor.Unmarshal([]byte(`{"A":{"X":[1]}}`), dsts[j%len(dsts)]())
				if err != error(errMethod) { //nolint:errorlint // the same error
					errs[i] = err
					return
				}
			}
		})
	}
	wg.Wait()
	for _, err := range errs {
		require.NoError(t, err)
	}
	require.Empty(t, errMethod.Field)
	require.Empty(t, errMethod.Struct)
}
