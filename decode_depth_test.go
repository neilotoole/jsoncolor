package jsoncolor_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// The nesting encoding/json allows, as of Go 1.27, and the error it
// returns past it.
const (
	maxDecodeDepth = 10000
	maxDepthMsg    = "exceeded max depth"
)

type (
	depthSlice []depthSlice
	depthPtr   struct{ A *depthPtr }
	depthJSON  struct{}
	depthText  struct{}
)

func (*depthJSON) UnmarshalJSON([]byte) error { return nil }
func (*depthText) UnmarshalText([]byte) error { return nil }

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
	{name: "recursive-slice", new: func() any { return new(depthSlice) }},
	{name: "recursive-struct", new: func() any { return new(depthPtr) }, objects: true},
	{name: "raw-message", new: func() any { return new(jsoncolor.RawMessage) }},
	{name: "map-raw-message", new: func() any { return new(map[string]jsoncolor.RawMessage) }, objects: true},
	{name: "unmarshal-json", new: func() any { return new(depthJSON) }},
	{name: "struct-unknown-member", new: func() any { return new(struct{ B int }) }, objects: true},
	{name: "interface-holding-pointer", new: func() any {
		var p depthSlice
		return &struct{ A any }{A: &p}
	}, objects: true},
}

// depthInput returns the input for target, nested n deep, and the offset
// just past the first '{' or '[' past maxDecodeDepth, if there is one.
func depthInput(objects bool, n int) (in string, offset int64) {
	if objects {
		return deepObjects(n), int64(len(`{"A":`)*maxDecodeDepth + 1)
	}
	return deepArrays(n), int64(maxDecodeDepth + 1)
}

// TestUnmarshal_MaxDepth checks that, as in encoding/json, input nested
// maxDecodeDepth objects and arrays deep decodes, and that one more level
// fails with a *SyntaxError whose Offset is just past the '{' or '[' that
// is one too many, along every path that decodes the nesting.
func TestUnmarshal_MaxDepth(t *testing.T) {
	for _, tt := range depthTargets {
		t.Run(tt.name, func(t *testing.T) {
			in, _ := depthInput(tt.objects, maxDecodeDepth)
			if tt.name != "interface-holding-pointer" {
				require.NoError(t, jsoncolor.Unmarshal([]byte(in), tt.new()))
			}

			in, offset := depthInput(tt.objects, maxDecodeDepth+1)
			requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(in), tt.new()), offset)
		})
	}
}

// TestUnmarshal_MaxDepthStack checks that input nested far past what the
// stack holds, which overflowed it, ending the process, fails as input one
// level too deep does, along every path that decodes the nesting.
func TestUnmarshal_MaxDepthStack(t *testing.T) {
	const n = 3_000_000
	for _, tt := range depthTargets {
		t.Run(tt.name, func(t *testing.T) {
			in, offset := depthInput(tt.objects, n)
			requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(in), tt.new()), offset)

			var v any
			dec := jsoncolor.NewDecoder(strings.NewReader(in))
			requireMaxDepthError(t, dec.Decode(&v), offset)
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
	requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(in), new(S)),
		int64(len(`{"X":[{"U":`)+maxDecodeDepth-3+1))

	// A value whose UnmarshalJSON method is called, nested in arrays.
	in = `[` + deepArrays(maxDecodeDepth-1) + `]`
	require.NoError(t, jsoncolor.Unmarshal([]byte(in), new([]depthJSON)))
	in = `[` + deepArrays(maxDecodeDepth) + `]`
	requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(in), new([]depthJSON)), maxDecodeDepth+1)
}

// TestUnmarshal_MaxDepthFirst checks that, as in encoding/json, which
// checks the input before decoding it, input nested too deeply is reported
// before any other error, except a target that isn't a non-nil pointer.
func TestUnmarshal_MaxDepthFirst(t *testing.T) {
	deep := deepArrays(maxDecodeDepth + 1)

	// An error before the depth is reached. The object is the first level,
	// so the '[' that is one too many is the last but one.
	in := `{"A":"x","B":` + deep + `}`
	requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(in), new(struct {
		A int
		B any
	})), int64(len(`{"A":"x","B":`)+maxDecodeDepth))

	// A value of the wrong type, which isn't decoded.
	requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(deep), new(int)), maxDecodeDepth+1)

	// Input after the value.
	requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(deep+"x"), new(any)), maxDecodeDepth+1)

	// The target is checked first, but by a Decoder, which, as in
	// encoding/json, reads the value before it checks the target.
	var ie *jsoncolor.InvalidUnmarshalError
	require.ErrorAs(t, jsoncolor.Unmarshal([]byte(deep), nil), &ie)
	require.ErrorAs(t, jsoncolor.Unmarshal([]byte(deep), 0), &ie)
	_, err := jsoncolor.Parse([]byte(deep), nil, 0)
	require.ErrorAs(t, err, &ie)
	requireMaxDepthError(t, jsoncolor.NewDecoder(strings.NewReader(deep)).Decode(nil), maxDecodeDepth+1)
}

// TestDecoder_MaxDepth checks that a Decoder reports a value nested too
// deeply at its offset in the stream, as encoding/json does, and goes on
// reporting it.
func TestDecoder_MaxDepth(t *testing.T) {
	in := " 1 " + deepArrays(maxDecodeDepth) + "\n" + deepArrays(maxDecodeDepth+1) + " 2"
	dec := jsoncolor.NewDecoder(strings.NewReader(in))
	var v any
	require.NoError(t, dec.Decode(&v))
	require.NoError(t, dec.Decode(&v))
	offset := int64(len(" 1 ")+2*maxDecodeDepth+len("\n")) + maxDecodeDepth + 1
	for range 2 {
		requireMaxDepthError(t, dec.Decode(&v), offset)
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
// the bits that hold the decoder's depth.
func TestParse_MaxDepthFlags(t *testing.T) {
	in := []byte(deepArrays(maxDecodeDepth))
	for _, flags := range []jsoncolor.ParseFlags{1 << 16, 1 << 29, (1<<14 - 1) << 16} {
		var v any
		_, err := jsoncolor.Parse(in, &v, flags)
		require.NoError(t, err, "flags %#x", flags)
	}
}

// requireMaxDepthError requires err to be encoding/json's *SyntaxError for
// input nested too deeply, at offset.
func requireMaxDepthError(t *testing.T, err error, offset int64) {
	t.Helper()
	var se *jsoncolor.SyntaxError
	require.ErrorAs(t, err, &se)
	require.Equal(t, maxDepthMsg, se.Error())
	require.Equal(t, offset, se.Offset)
}

// Encoding a RawMessage nested too deeply fails too, as it already did.
func TestMarshal_RawMessageMaxDepth(t *testing.T) {
	var buf bytes.Buffer
	err := jsoncolor.NewEncoder(&buf).Encode(jsoncolor.RawMessage(deepArrays(3_000_000)))
	var se *jsoncolor.SyntaxError
	require.ErrorAs(t, err, &se)
}

// TestUnmarshal_DeepTypeErrorPath checks the path in an
// *UnmarshalTypeError from deep in nested input, as encoding/json (Go
// 1.27) gives it: the root type's name, and the path to the value. The
// decoders of the objects and arrays around the value each add their part
// to it, which once took time quadratic in the depth; so did finding the
// input after each of them, and decoding into an interface{} the values
// nested in one.
func TestUnmarshal_DeepTypeErrorPath(t *testing.T) {
	const n = maxDecodeDepth - 1
	path := func(token string) string { return strings.TrimSuffix(strings.Repeat(token+".", n), ".") }

	in := strings.Repeat(`{"A":`, n) + "1" + strings.Repeat("}", n)
	var ute *jsoncolor.UnmarshalTypeError
	require.ErrorAs(t, jsoncolor.Unmarshal([]byte(in), new(depthPtr)), &ute)
	require.Equal(t, path("A"), ute.Field)
	require.Equal(t, "depthPtr", ute.Struct)
	require.Equal(t, int64(len(in)-n), ute.Offset)

	in = strings.Repeat("[", n) + "1e1000" + strings.Repeat("]", n)
	require.ErrorAs(t, jsoncolor.Unmarshal([]byte(in), new(any)), &ute)
	require.Equal(t, path("0"), ute.Field)
	require.Empty(t, ute.Struct)
	require.Equal(t, int64(len(in)-n), ute.Offset)

	in = strings.Repeat("[", n) + `"x"` + strings.Repeat("]", n)
	require.ErrorAs(t, jsoncolor.Unmarshal([]byte(in), new(depthSlice)), &ute)
	require.Equal(t, path("0"), ute.Field)
	require.Equal(t, "depthSlice", ute.Struct)
	require.Equal(t, int64(len(in)-n), ute.Offset)
}

// stopReader delivers data in pieces of n bytes, and records a read after
// all of it, which on a stream would wait for input that may never come.
type stopReader struct {
	data     []byte
	n        int
	readMore bool
}

func (r *stopReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		r.readMore = true
		return 0, errors.New("read past the data")
	}
	n := copy(p[:min(len(p), r.n)], r.data)
	r.data = r.data[n:]
	return n, nil
}

// TestDecoder_MaxDepthWithoutMoreInput checks that a Decoder reports a
// value nested too deeply once it has read the '{' or '[' that is one too
// many, as encoding/json does, without reading on.
func TestDecoder_MaxDepthWithoutMoreInput(t *testing.T) {
	for _, in := range []string{
		strings.Repeat("[", maxDecodeDepth+1),
		strings.Repeat(`{"A":`, maxDecodeDepth) + "[",
	} {
		r := &stopReader{data: []byte(in), n: 1000}
		var v any
		requireMaxDepthError(t, jsoncolor.NewDecoder(r).Decode(&v), int64(len(in)))
		require.False(t, r.readMore)
	}
}

// TestUnmarshal_ArrayExtraElements checks that the elements of a JSON
// array past the length of a Go array, which are skipped, are separated by
// commas, as in encoding/json, so that a missing comma is reported before
// what follows it, such as input nested too deeply.
func TestUnmarshal_ArrayExtraElements(t *testing.T) {
	var se *jsoncolor.SyntaxError
	for _, in := range []string{`[0 1]`, `[0,1 2]`, `[0 ` + deepArrays(maxDecodeDepth+1) + `]`} {
		require.ErrorAs(t, jsoncolor.Unmarshal([]byte(in), new([1]int)), &se, in)
		require.NotEqual(t, maxDepthMsg, se.Error())
	}
	require.ErrorAs(t, jsoncolor.Unmarshal([]byte(`[1 2]`), new([0]int)), &se)
	require.NoError(t, jsoncolor.Unmarshal([]byte(`[1]`), new([0]int)))
	require.NoError(t, jsoncolor.Unmarshal([]byte(`[1,2]`), new([0]int)))
	require.NoError(t, jsoncolor.Unmarshal([]byte(`[0,1,2]`), new([1]int)))
}

// TestUnmarshal_InterfaceNumberError checks that a number that doesn't fit
// a float64, nested in an interface{}, is reported alone, not with the
// rest of the array it's in, and at its offset in the input.
func TestUnmarshal_InterfaceNumberError(t *testing.T) {
	var ute *jsoncolor.UnmarshalTypeError
	require.ErrorAs(t, jsoncolor.Unmarshal([]byte(`[1e1000,2]`), new(any)), &ute)
	require.Equal(t, "number 1e1000", ute.Value)
	require.Equal(t, "0", ute.Field)
	require.Equal(t, int64(len(`[1e1000`)), ute.Offset)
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

// TestUnmarshal_MapKeyNotFormatted checks that a map key is never
// formatted, which may call its String method, for an error: the path of
// an *UnmarshalTypeError holds the key as it is in the input, as in
// encoding/json (Go 1.27).
func TestUnmarshal_MapKeyNotFormatted(t *testing.T) {
	keyCalls = 0
	err := jsoncolor.Unmarshal([]byte(`{"k":1}`), new(map[mapKey]mapSentErr))
	require.ErrorIs(t, err, errMapValue)
	in := `{"k":` + deepArrays(maxDecodeDepth) + `}`
	requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(in), new(map[mapKey]any)), int64(len(`{"k":`)+maxDecodeDepth))
	require.Zero(t, keyCalls)

	// A value too deep only within the document, in a map in a struct,
	// decoded as a value of a type it doesn't fit, or as a RawMessage.
	prefix := `{"M":{"k":`
	in = prefix + deepArrays(maxDecodeDepth-1) + `}}`
	offset := int64(len(prefix) + maxDecodeDepth - 1)
	requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(in), new(struct{ M map[mapKey]int })), offset)
	requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(in), new(struct{ M map[mapKey]string })), offset)
	requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(in), new(struct{ M map[mapKey]jsoncolor.RawMessage })), offset)
	require.Zero(t, keyCalls)

	var ute *jsoncolor.UnmarshalTypeError
	require.ErrorAs(t, jsoncolor.Unmarshal([]byte(`{"k":"x"}`), new(map[mapKey]int)), &ute)
	require.Equal(t, "k", ute.Field)
	require.Zero(t, keyCalls)
}

type depthBytes struct {
	A *depthBytes
	B []byte
}

// TestUnmarshal_WrappedTypeErrorPath checks the path in an
// *UnmarshalTypeError that another error wraps, as the error for bad
// base64 is without the jsonv2 experiment, and that the wrapper is what's
// returned.
func TestUnmarshal_WrappedTypeErrorPath(t *testing.T) {
	const n = 1000
	in := strings.Repeat(`{"A":`, n) + `{"B":"!"}` + strings.Repeat("}", n)
	err := jsoncolor.Unmarshal([]byte(in), new(depthBytes))
	var ute *jsoncolor.UnmarshalTypeError
	require.ErrorAs(t, err, &ute)
	require.Equal(t, strings.Repeat("A.", n)+"B", ute.Field)
	require.Equal(t, "depthBytes", ute.Struct)
	require.Equal(t, int64(len(in)-n-1), ute.Offset)
	require.Contains(t, err.Error(), "illegal base64 data")
}
