//go:build goexperiment.jsonv2

package jsoncolor_test

import (
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

type (
	meFrom        struct{}
	meFromWrapped struct{}
	// meFromV2 decodes its value with json/v2, whose error encoding/json
	// converts.
	meFromV2 struct{ V struct{ N int } }
)

func (*meFrom) UnmarshalJSONFrom(*jsontext.Decoder) error { return errMethod }

func (*meFromWrapped) UnmarshalJSONFrom(*jsontext.Decoder) error {
	return fmt.Errorf("meFromWrapped: %w", errMethod)
}

func (m *meFromV2) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	return jsonv2.UnmarshalDecode(dec, &m.V)
}

// TestUnmarshal_MethodErrorMatchesStdlib checks that an error from a
// value's decoding method is returned as encoding/json returns it: the
// same error, unchanged (#125).
func TestUnmarshal_MethodErrorMatchesStdlib(t *testing.T) {
	testCases := append(methodErrorCases(),
		methodErrorCase{name: "from-top", in: `1`, dst: func() any { return &meFrom{} }},
		methodErrorCase{name: "from-field", in: `{"X":1}`, dst: func() any { return &struct{ X meFrom }{} }},
		methodErrorCase{name: "from-pointer-field", in: `{"X":1}`, dst: func() any { return &struct{ X *meFrom }{} }},
		methodErrorCase{name: "from-slice", in: `[1]`, dst: func() any { return &[]meFrom{} }},
		methodErrorCase{name: "from-map-value", in: `{"k":1}`, dst: func() any { return &map[string]meFrom{} }},
		methodErrorCase{
			name: "from-string-field", in: `{"X":"1"}`,
			dst: func() any {
				return &struct {
					X meFrom `json:",string"` //nolint:staticcheck // the option on a type with the method
				}{}
			},
		},
		methodErrorCase{
			name: "from-wrapped-field", in: `{"X":1}`, dst: func() any { return &struct{ X meFromWrapped }{} },
			want: "meFromWrapped: " + errMethod.Error(),
		},
	)
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			wantErr := json.Unmarshal([]byte(tc.in), tc.dst())
			require.Empty(t, errMethod.Field)
			require.Empty(t, errMethod.Struct)
			if tc.want == "" {
				require.True(t, wantErr == error(errMethod), "encoding/json: got %T: %v", wantErr, wantErr) //nolint:errorlint // the same error
			} else {
				require.EqualError(t, wantErr, tc.want)
			}

			gotErr := jsoncolor.Unmarshal([]byte(tc.in), tc.dst())
			require.Empty(t, errMethod.Field)
			require.Empty(t, errMethod.Struct)
			if tc.want == "" {
				require.True(t, gotErr == error(errMethod), "got %T: %v", gotErr, gotErr) //nolint:errorlint // the same error
			} else {
				require.ErrorIs(t, gotErr, errMethod)
				require.EqualError(t, gotErr, tc.want)
			}
		})
	}
}

// TestUnmarshal_UnmarshalJSONFromErrorPath pins the path in an
// *UnmarshalTypeError that an UnmarshalJSONFrom method gets from decoding
// with json/v2 (which, with encoding/json's options, converts its error):
// the path in the method's decoder. In encoding/json that decoder is the
// document's, so the path is the value's in the document. In jsoncolor
// it's the value's own decoder, and the path is within the value, as are
// its InputOffset and StackPointer. The error is the method's, which
// jsoncolor returns as it is (#125), and so doesn't add the value's path
// to. Giving the method's decoder the value's position in the document is
// tracked in #128.
func TestUnmarshal_UnmarshalJSONFromErrorPath(t *testing.T) {
	testCases := []struct {
		name string
		in   string
		dst  func() any
		// The path encoding/json reports.
		stdField string
	}{
		{name: "top", in: `{"N":"s"}`, dst: func() any { return &meFromV2{} }, stdField: "N"},
		{name: "field", in: `{"X":{"N":"s"}}`, dst: func() any { return &struct{ X meFromV2 }{} }, stdField: "X.N"},
		{name: "nested-field", in: `{"A":{"X":{"N":"s"}}}`, dst: func() any {
			return &struct{ A struct{ X meFromV2 } }{}
		}, stdField: "A.X.N"},
		{name: "pointer-field", in: `{"X":{"N":"s"}}`, dst: func() any { return &struct{ X *meFromV2 }{} }, stdField: "X.N"},
		{name: "slice", in: `[{"N":"s"}]`, dst: func() any { return &[]meFromV2{} }, stdField: "0.N"},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var want, got *json.UnmarshalTypeError
			require.True(t, errors.As(json.Unmarshal([]byte(tc.in), tc.dst()), &want))
			require.True(t, errors.As(jsoncolor.Unmarshal([]byte(tc.in), tc.dst()), &got))
			require.Equal(t, tc.stdField, want.Field)
			require.Equal(t, "N", got.Field)
			require.Equal(t, want.Value, got.Value)
			require.Equal(t, want.Type, got.Type)
		})
	}
}
