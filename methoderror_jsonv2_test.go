//go:build goexperiment.jsonv2

package jsoncolor_test

import (
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"strings"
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

// TestUnmarshal_UnmarshalJSONFromErrorPath: an *UnmarshalTypeError that an
// UnmarshalJSONFrom method gets from decoding with json/v2, on the decoder
// it's given, has the path and offset in the document, as in encoding/json,
// whose decoder of the document the method reads there too (#139).
func TestUnmarshal_UnmarshalJSONFromErrorPath(t *testing.T) {
	testCases := []struct {
		name string
		in   string
		dst  func() any
	}{
		{name: "top", in: `{"N":"s"}`, dst: func() any { return &meFromV2{} }},
		{name: "field", in: `{"X":{"N":"s"}}`, dst: func() any { return &struct{ X meFromV2 }{} }},
		{name: "nested-field", in: `{"A":{"X":{"N":"s"}}}`, dst: func() any {
			return &struct{ A struct{ X meFromV2 } }{}
		}},
		{name: "pointer-field", in: `{"X":{"N":"s"}}`, dst: func() any { return &struct{ X *meFromV2 }{} }},
		{name: "slice", in: `[{"N":"s"}]`, dst: func() any { return &[]meFromV2{} }},
		{name: "slice-index", in: `[{"N":1}, {"N":2} ,{"N":"s"}]`, dst: func() any { return &[]meFromV2{} }},
		{name: "map", in: `{"k": {"N":"s"}}`, dst: func() any { return &map[string]meFromV2{} }},
		{name: "after-unknown", in: `{"U":[1,{"a":[]}],"X":{"N":"s"}}`, dst: func() any { return &struct{ X meFromV2 }{} }},
		{name: "padded", in: " \n{ \"X\" :\t{ \"N\" : \"s\" } } ", dst: func() any { return &struct{ X meFromV2 }{} }},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var want, got *json.UnmarshalTypeError
			wantErr := json.Unmarshal([]byte(tc.in), tc.dst())
			gotErr := jsoncolor.Unmarshal([]byte(tc.in), tc.dst())
			require.True(t, errors.As(wantErr, &want), "encoding/json: %v", wantErr)
			require.True(t, errors.As(gotErr, &got), "jsoncolor: %v", gotErr)
			require.Equal(t, *want, *got)
			require.Equal(t, wantErr.Error(), gotErr.Error())

			wantErr = json.NewDecoder(strings.NewReader(tc.in)).Decode(tc.dst())
			gotErr = jsoncolor.NewDecoder(strings.NewReader(tc.in)).Decode(tc.dst())
			require.True(t, errors.As(wantErr, &want), "encoding/json Decoder: %v", wantErr)
			require.True(t, errors.As(gotErr, &got), "jsoncolor Decoder: %v", gotErr)
			require.Equal(t, *want, *got, "Decoder")
			require.Equal(t, wantErr.Error(), gotErr.Error(), "Decoder")
		})
	}
}
