package jsoncolor_test

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// The nesting that decoding allows, as in encoding/json, and the start of
// the message of the *SyntaxError past it, which goes on with the input
// from the '{' or '[' that is one too many, as jsoncolor's other syntax
// errors go on with the input where they are.
const (
	maxDecodeDepth = 10000
	maxDepthPrefix = "json: exceeded max depth: "
)

type (
	depthPtr  struct{ A *depthPtr }
	depthJSON struct{}
)

func (*depthJSON) UnmarshalJSON([]byte) error { return nil }

// deepArrays returns n nested JSON arrays.
func deepArrays(n int) string {
	return strings.Repeat("[", n) + strings.Repeat("]", n)
}

// deepObjects returns n nested JSON objects, each with the member "A".
func deepObjects(n int) string {
	return strings.Repeat(`{"A":`, n) + "null" + strings.Repeat("}", n)
}

// depthTargets are the values decoded into by the depth tests: each
// decodes the nesting along a different path.
var depthTargets = []struct {
	name    string
	new     func() any
	objects bool // the input is nested objects rather than arrays
}{
	{name: "any", new: func() any { return new(any) }},
	{name: "any-objects", new: func() any { return new(any) }, objects: true},
	{name: "map-any", new: func() any { return new(map[string]any) }, objects: true},
	{name: "slice-any", new: func() any { return new([]any) }},
	{name: "array-any", new: func() any { return new([1]any) }},
	{name: "recursive-struct", new: func() any { return new(depthPtr) }, objects: true},
	{name: "raw-message", new: func() any { return new(jsoncolor.RawMessage) }},
	{name: "map-raw-message", new: func() any { return new(map[string]jsoncolor.RawMessage) }, objects: true},
	{name: "unmarshal-json", new: func() any { return new(depthJSON) }},
	{name: "struct-unknown-member", new: func() any { return new(struct{ B int }) }, objects: true},
	{name: "interface-holding-pointer", new: func() any {
		var p depthPtr
		return &struct{ A any }{A: &p}
	}, objects: true},
}

// depthInput returns the input for target, nested n deep, and the offset
// of the first '{' or '[' past maxDecodeDepth, if there is one.
func depthInput(objects bool, n int) (in string, offset int) {
	if objects {
		return deepObjects(n), len(`{"A":`) * maxDecodeDepth
	}
	return deepArrays(n), maxDecodeDepth
}

// TestUnmarshal_MaxDepth checks that, as in encoding/json, input nested
// maxDecodeDepth objects and arrays deep decodes, and that one more level
// fails with a *SyntaxError, along every path that decodes the nesting.
func TestUnmarshal_MaxDepth(t *testing.T) {
	for _, tt := range depthTargets {
		t.Run(tt.name, func(t *testing.T) {
			in, _ := depthInput(tt.objects, maxDecodeDepth)
			require.NoError(t, jsoncolor.Unmarshal([]byte(in), tt.new()))

			in, offset := depthInput(tt.objects, maxDecodeDepth+1)
			requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(in), tt.new()), in[offset:])
		})
	}
}

// TestUnmarshal_MaxDepthStack checks that input nested far past what the
// stack holds, which overflowed it in v0.10.1, ending the process, fails as
// input one level too deep does, along every path that decodes the nesting.
func TestUnmarshal_MaxDepthStack(t *testing.T) {
	const n = 3_000_000
	for _, tt := range depthTargets {
		t.Run(tt.name, func(t *testing.T) {
			in, offset := depthInput(tt.objects, n)
			requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(in), tt.new()), in[offset:])

			dec := jsoncolor.NewDecoder(strings.NewReader(in))
			requireMaxDepthError(t, dec.Decode(tt.new()), in[offset:])
		})
	}
	require.False(t, jsoncolor.Valid([]byte(deepArrays(n))))
	require.False(t, jsoncolor.Valid([]byte(deepObjects(n))))
}

// TestUnmarshal_MaxDepthAcrossValues checks that the depth counts every
// object and array open around a value, whether jsoncolor decodes them or
// skips them.
func TestUnmarshal_MaxDepthAcrossValues(t *testing.T) {
	// A struct, an array and a struct, holding an unknown member's value,
	// which is skipped.
	type S struct{ X []struct{ B int } }
	in := `{"X":[{"U":` + deepArrays(maxDecodeDepth-3) + `}]}`
	require.NoError(t, jsoncolor.Unmarshal([]byte(in), new(S)))
	in = `{"X":[{"U":` + deepArrays(maxDecodeDepth-2) + `}]}`
	requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(in), new(S)), in[len(`{"X":[{"U":`)+maxDecodeDepth-3:])

	// A value whose UnmarshalJSON method is called, nested in arrays.
	in = `[` + deepArrays(maxDecodeDepth-1) + `]`
	require.NoError(t, jsoncolor.Unmarshal([]byte(in), new([]depthJSON)))
	in = `[` + deepArrays(maxDecodeDepth) + `]`
	requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(in), new([]depthJSON)), in[maxDecodeDepth:])

	// A value of a type it doesn't fit, which is parsed at its depth for
	// the error, and so is a RawMessage.
	in = `{"A":` + deepArrays(maxDecodeDepth) + `}`
	for _, v := range []any{
		new(struct{ A int }), new(struct{ A uint }), new(struct{ A string }),
		new(struct{ A float64 }), new(struct{ A bool }), new(struct{ A jsoncolor.RawMessage }),
	} {
		requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(in), v), in[len(`{"A":`)+maxDecodeDepth-1:])
	}

	// The contents of a string with the string option are a value of their
	// own, whose depth starts at 0.
	in = `{"A":"` + deepArrays(maxDecodeDepth) + `"}`
	var se *jsoncolor.SyntaxError
	err := jsoncolor.Unmarshal([]byte(in), new(struct {
		A int `json:",string"`
	}))
	require.Error(t, err)
	require.False(t, errors.As(err, &se) && strings.HasPrefix(se.Error(), maxDepthPrefix), err)
}

// TestUnmarshal_MaxDepthPrecedence checks that, as in v0.10.1, a value
// nested too deeply is reported in place of an error from decoding before
// it where v0.10.1 reports a syntax error after that error in its place:
// where an object or array whose decoding failed parses itself again.
func TestUnmarshal_MaxDepthPrecedence(t *testing.T) {
	deep := deepArrays(maxDecodeDepth + 1)

	// A struct parses itself again on an error. The object is the first
	// level, so the '[' that is one too many is the last but one.
	in := `{"A":"x","B":` + deep + `}`
	requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(in), new(struct {
		A int
		B any
	})), in[len(`{"A":"x","B":`)+maxDecodeDepth-1:])

	// A value of the wrong type is parsed for its error.
	requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(deep), new(int)), deep[maxDecodeDepth:])

	// Input after the value.
	requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(deep+"x"), new(any)), deep[maxDecodeDepth:])

	// A target that isn't a non-nil pointer: the input is parsed first.
	requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(deep), nil), deep[maxDecodeDepth:])
	requireMaxDepthError(t, jsoncolor.NewDecoder(strings.NewReader(deep)).Decode(nil), deep[maxDecodeDepth:])
}

// TestDecoder_MaxDepth checks that a Decoder reports a value nested too
// deeply after the values before it, and goes on reporting it.
func TestDecoder_MaxDepth(t *testing.T) {
	deep := deepArrays(maxDecodeDepth + 1)
	in := " 1 " + deepArrays(maxDecodeDepth) + "\n" + deep + " 2"
	dec := jsoncolor.NewDecoder(strings.NewReader(in))
	var v any
	require.NoError(t, dec.Decode(&v))
	require.NoError(t, dec.Decode(&v))
	for range 2 {
		requireMaxDepthError(t, dec.Decode(&v), deep[maxDecodeDepth:])
	}
}

// TestValid_MaxDepth checks that Valid, as in encoding/json, reports input
// nested too deeply as invalid.
func TestValid_MaxDepth(t *testing.T) {
	require.True(t, jsoncolor.Valid([]byte(deepArrays(maxDecodeDepth))))
	require.False(t, jsoncolor.Valid([]byte(deepArrays(maxDecodeDepth+1))))
	require.True(t, jsoncolor.Valid([]byte(deepObjects(maxDecodeDepth))))
	require.False(t, jsoncolor.Valid([]byte(deepObjects(maxDecodeDepth+1))))
}

// TestParse_MaxDepthFlags checks that Parse ignores flags a caller sets in
// the bits that hold the decoder's own state.
func TestParse_MaxDepthFlags(t *testing.T) {
	in := []byte(deepArrays(maxDecodeDepth))
	for _, flags := range []jsoncolor.ParseFlags{1 << 15, 1 << 16, 1 << 29, 1 << 30, (1<<16 - 1) << 15} {
		var v any
		_, err := jsoncolor.Parse(in, &v, flags)
		require.NoError(t, err, "flags %#x", flags)

		// A struct and a slice that parse themselves again on an error.
		var s struct{ A []int }
		_, err = jsoncolor.Parse([]byte(`{"A":[1,"x"],"B":[}`), &s, flags)
		require.EqualError(t, err, `json: invalid character '}' looking for beginning of value: }`, "flags %#x", flags)
	}
}

// requireMaxDepthError requires err to be the *SyntaxError for input nested
// too deeply, where rest is the input from the '{' or '[' that is one too
// many.
func requireMaxDepthError(t *testing.T, err error, rest string) {
	t.Helper()
	var se *jsoncolor.SyntaxError
	require.ErrorAs(t, err, &se)
	if len(rest) > 32 {
		rest = rest[:32] + "..."
	}
	require.Equal(t, maxDepthPrefix+rest, se.Error())
}

// TestUnmarshal_DeepTypeErrorPath checks the path in an
// *UnmarshalTypeError from deep in nested input. The decoders of the
// objects and arrays around the value each added their part to it, which
// took time quadratic in the depth; so did finding the input after each of
// them, and decoding into an interface{} the values nested in one.
func TestUnmarshal_DeepTypeErrorPath(t *testing.T) {
	const n = maxDecodeDepth - 1

	in := strings.Repeat(`{"A":`, n) + "1" + strings.Repeat("}", n)
	var ute *jsoncolor.UnmarshalTypeError
	require.ErrorAs(t, jsoncolor.Unmarshal([]byte(in), new(depthPtr)), &ute)
	require.Equal(t, strings.Repeat("A.", n), ute.Field)
	require.Equal(t, strings.Repeat("jsoncolor_test.depthPtr", n), ute.Struct)

	in = strings.Repeat("[", n) + "1e1000" + strings.Repeat("]", n)
	require.ErrorAs(t, jsoncolor.Unmarshal([]byte(in), new(any)), &ute)
	require.Equal(t, strings.Repeat("0.", n), ute.Field)
	require.Equal(t, strings.Repeat("[]interface {}", n), ute.Struct)

	// A struct, a slice and a map, whose part wraps the path on both sides.
	in = strings.Repeat(`{"A":[{"k":`, n/3) + `"x"` + strings.Repeat("}]}", n/3)
	require.ErrorAs(t, jsoncolor.Unmarshal([]byte(in), new(depthMap)), &ute)
	require.Equal(t, strings.Repeat("A.0.k.", n/3), ute.Field)
	require.Equal(t, strings.Repeat("jsoncolor_test.depthMap[]map[string]jsoncolor_test.depthMapmap[string]jsoncolor_test.depthMap{", n/3)+
		strings.Repeat("}", n/3), ute.Struct)
}

type depthMap struct{ A []map[string]depthMap }

// wrapErr's UnmarshalJSON method returns an *UnmarshalTypeError wrapped in
// another error, a new one each time.
type (
	wrapErr  struct{}
	wrapDeep struct {
		A *wrapDeep
		B wrapErr
	}
)

func (*wrapErr) UnmarshalJSON([]byte) error {
	return fmt.Errorf("wrapped: %w", &jsoncolor.UnmarshalTypeError{Value: "v", Type: reflect.TypeFor[int]()})
}

// TestUnmarshal_WrappedTypeErrorPath checks the path in an
// *UnmarshalTypeError that another error wraps, and that the wrapper is
// what's returned. The wrapper can't be copied, so the path is written into
// the method's own error, as in v0.10.1: one made anew for each call, as
// here, is safe.
func TestUnmarshal_WrappedTypeErrorPath(t *testing.T) {
	const n = 1000
	in := strings.Repeat(`{"A":`, n) + `{"B":1}` + strings.Repeat("}", n)
	err := jsoncolor.Unmarshal([]byte(in), new(wrapDeep))
	var ute *jsoncolor.UnmarshalTypeError
	require.ErrorAs(t, err, &ute)
	require.Equal(t, strings.Repeat("A.", n)+"B.", ute.Field)
	require.Equal(t, strings.Repeat("jsoncolor_test.wrapDeep", n+1), ute.Struct)
	require.Equal(t, "wrapped: json: cannot unmarshal v into Go value of type int", err.Error())
}

// keyCalls counts the calls of mapKey's String method.
var keyCalls int

type (
	mapKey     string
	mapSentErr struct{}
)

var errMapValue = errors.New("value refused")

func (k mapKey) String() string                  { keyCalls++; return string(k) }
func (*mapSentErr) UnmarshalJSON(b []byte) error { return errMapValue }

// TestUnmarshal_MapKeyNotFormatted checks that a map key is formatted,
// which may call its String method, only to add it to the path of an
// *UnmarshalTypeError: not for an error without one, as in v0.10.1, and not
// for a value nested too deeply.
func TestUnmarshal_MapKeyNotFormatted(t *testing.T) {
	keyCalls = 0
	err := jsoncolor.Unmarshal([]byte(`{"k":1}`), new(map[mapKey]mapSentErr))
	require.ErrorIs(t, err, errMapValue)
	in := `{"k":` + deepArrays(maxDecodeDepth) + `}`
	requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(in), new(map[mapKey]any)), in[len(`{"k":`)+maxDecodeDepth-1:])
	require.Zero(t, keyCalls)

	// A value too deep only within the document, in a map in a struct,
	// decoded as a value of a type it doesn't fit, or as a RawMessage.
	prefix := `{"M":{"k":`
	in = prefix + deepArrays(maxDecodeDepth-1) + `}}`
	rest := in[len(prefix)+maxDecodeDepth-2:]
	requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(in), new(struct{ M map[mapKey]int })), rest)
	requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(in), new(struct{ M map[mapKey]string })), rest)
	requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(in), new(struct {
		M map[mapKey]jsoncolor.RawMessage
	})), rest)
	require.Zero(t, keyCalls)

	var ute *jsoncolor.UnmarshalTypeError
	require.ErrorAs(t, jsoncolor.Unmarshal([]byte(`{"k":"x"}`), new(map[mapKey]int)), &ute)
	require.Equal(t, "k.", ute.Field)
	require.Equal(t, 1, keyCalls)
}

// TestUnmarshal_DepthKeepsErrors pins v0.10.1's errors, and the rest Parse
// returns, for input that didn't overflow its stack, as found by running
// v0.10.1: decoding linearly in the depth, and the limit, change none of
// them. That includes a syntax error reported in place of an error before
// it, where an object or array whose decoding failed parses itself again,
// and the path in an *UnmarshalTypeError.
func TestUnmarshal_DepthKeepsErrors(t *testing.T) {
	testCases := []struct {
		name      string
		in        string
		new       func() any
		rest      string
		parse     string
		unmarshal string // if not the same as parse
	}{
		{
			name: "type-error-then-deep",
			in:   `{"A":"x","B":` + deepArrays(9000) + `}`,
			new: func() any {
				return new(struct {
					A int
					B any
				})
			},
			parse: `json: cannot unmarshal "\"x\",\"B\":[[[[[[[[[[[[[[[[[[[[[[[[..." into Go struct field struct { A int; B interface {} }.A. of type int`,
		},
		{
			name:  "nested-type-error",
			in:    `{"A":{"A":{"A":"x"}}}`,
			new:   func() any { return new(depthPtr) },
			parse: `json: cannot unmarshal "\"x\"}}}" into Go struct field jsoncolor_test.depthPtrjsoncolor_test.depthPtrjsoncolor_test.depthPtr.A.A.A. of type jsoncolor_test.depthPtr`,
		},
		{
			name: "type-error-then-syntax-error",
			in:   `{"A":"x","B":[1,}`,
			new: func() any {
				return new(struct {
					A int
					B []int
				})
			},
			rest:  `}`,
			parse: `json: invalid character '}' looking for beginning of value: }`,
		},
		{
			name:  "syntax-error-in-slice-in-array",
			in:    `[["x",}]]`,
			new:   func() any { return new([1][]int) },
			rest:  `}]]`,
			parse: `json: invalid character '}' looking for beginning of value: }]]`,
		},
		{
			name:  "syntax-error-after-type-error-in-slice",
			in:    `[{"A":"x"},[1,}]`,
			new:   func() any { return new([]struct{ A int }) },
			rest:  `}]`,
			parse: `json: invalid character '}' looking for beginning of value: }]`,
		},
		{
			name:  "number-too-large-in-any",
			in:    `[1e1000,2]`,
			new:   func() any { return new(any) },
			parse: `json: cannot unmarshal "1e1000" into Go struct field []interface {}.0. of type float64`,
		},
		{
			name:      "type-error-in-array",
			in:        `[1,"x"] `,
			new:       func() any { return new([2]int) },
			rest:      `] `,
			parse:     `json: cannot unmarshal "\"x\"] " into Go struct field [2]int.1. of type int`,
			unmarshal: `json: invalid character ']' after top-level value: ] `,
		},
		{
			name:  "slice-then-syntax-error",
			in:    `{"A":[1,"x"],"B":[}`,
			new:   func() any { return new(struct{ A []int }) },
			rest:  `}`,
			parse: `json: invalid character '}' looking for beginning of value: }`,
		},
		{
			name: "interface-holding-pointer",
			in:   `{"A":{"A":"x"}}`,
			new: func() any {
				var p depthPtr
				return &struct{ A any }{A: &p}
			},
			parse: `json: cannot unmarshal "\"x\"}}" into Go struct field struct { A interface {} }jsoncolor_test.depthPtr.A.A. of type jsoncolor_test.depthPtr`,
		},
		{
			name:  "map-then-syntax-error",
			in:    `{"a":"x","b":[}`,
			new:   func() any { return new(map[string]int) },
			rest:  `}`,
			parse: `json: invalid character '}' looking for beginning of value: }`,
		},
		{
			name: "nested-slices",
			in:   `{"A":[[1,"x"]],"B":2}`,
			new: func() any {
				return new(struct {
					A [][]int
					B string
				})
			},
			parse: `json: cannot unmarshal "\"x\"]],\"B\":2}" into Go struct field struct { A [][]int; B string }[][]int[]int.A.0.1. of type int`,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			rest, err := jsoncolor.Parse([]byte(tc.in), tc.new(), 0)
			require.EqualError(t, err, tc.parse)
			require.Equal(t, tc.rest, string(rest))

			want := tc.unmarshal
			if want == "" {
				want = tc.parse
			}
			require.EqualError(t, jsoncolor.Unmarshal([]byte(tc.in), tc.new()), want)
		})
	}
}
