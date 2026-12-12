//go:build goexperiment.jsonv2

package jsoncolor_test

import (
	stdjson "encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/neilotoole/jsoncolor"
	"github.com/stretchr/testify/require"
)

type (
	contFromEOF  struct{}
	contFromNone struct{}
)

func (*contFromEOF) UnmarshalJSONFrom(*jsontext.Decoder) error { return io.EOF }

func (*contFromNone) UnmarshalJSONFrom(*jsontext.Decoder) error { return nil }

// TestUnmarshal_ContinueMethodFromError checks that an error from a value's
// UnmarshalJSONFrom method doesn't stop the decoding, as in encoding/json
// (#129): not even the *SyntaxError it returns for io.EOF, which is the
// method's, not one in the input.
func TestUnmarshal_ContinueMethodFromError(t *testing.T) {
	t.Run("EOF", func(t *testing.T) {
		var v struct {
			F contFromEOF
			B string
		}
		err := jsoncolor.Unmarshal([]byte(`{"F":1,"B":"y"}`), &v)
		var se *jsoncolor.SyntaxError
		require.ErrorAs(t, err, &se)
		require.EqualError(t, err, "unexpected end of JSON input")
		require.Equal(t, "y", v.B)
	})
	t.Run("reads-nothing", func(t *testing.T) {
		var v struct {
			F contFromNone
			B string
		}
		err := jsoncolor.Unmarshal([]byte(`{"F":1,"B":"y"}`), &v)
		require.EqualError(t, err, "must read or write exactly one value")
		require.Equal(t, "y", v.B)
	})
}

// errContDisk is the error contFailReader fails with.
var errContDisk = errors.New("disk on fire")

type contFailReader struct{}

func (contFailReader) Read([]byte) (int, error) { return 0, errContDisk }

type (
	// contSyn's methods return a *jsontext.SyntacticError from a decoder
	// of their own.
	contSyn struct{}
	// contIO's methods return a jsontext.Decoder's error for one from
	// its reader.
	contIO struct{}
)

func (*contSyn) UnmarshalJSON([]byte) error {
	_, err := jsontext.NewDecoder(strings.NewReader(`[1,`)).ReadValue()
	return err
}

func (*contIO) UnmarshalJSON([]byte) error {
	_, err := jsontext.NewDecoder(contFailReader{}).ReadValue()
	return err
}

// contIOText's UnmarshalText returns as contIO's UnmarshalJSON does.
type contIOText struct{}

func (*contIOText) UnmarshalText([]byte) error {
	_, err := jsontext.NewDecoder(contFailReader{}).ReadValue()
	return err
}

type contIOFrom struct{}

func (*contIOFrom) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if _, err := dec.ReadValue(); err != nil {
		return err
	}
	_, err := jsontext.NewDecoder(contFailReader{}).ReadValue()
	return err
}

// TestUnmarshal_StopMethodError checks that a *jsontext.SyntacticError or
// an I/O error from a jsontext.Decoder, returned by a value's decoding
// method, stops the decoding, as in encoding/json, and is reported over an
// error recorded before it: the first as a *SyntaxError, the second as
// the error the reader returned. What the decoding got to is kept.
func TestUnmarshal_StopMethodError(t *testing.T) {
	type W struct {
		A  int
		S  contSyn
		I  contIO
		IT contIOText
		F  contIOFrom
		L  []contSyn
		M  map[string]contIO
		Y  int
	}

	t.Run("syntax", func(t *testing.T) {
		var v W
		err := jsoncolor.Unmarshal([]byte(`{"A":"bad","S":1,"Y":9}`), &v)
		var se *jsoncolor.SyntaxError
		require.ErrorAs(t, err, &se)
		require.Zero(t, v.Y)
	})
	for _, in := range []string{`{"A":"bad","I":1,"Y":9}`, `{"A":"bad","IT":"x","Y":9}`, `{"A":"bad","F":1,"Y":9}`} {
		t.Run(in, func(t *testing.T) {
			var v W
			err := jsoncolor.Unmarshal([]byte(in), &v)
			require.Same(t, errContDisk, err)
			require.Zero(t, v.Y)
		})
	}
	t.Run("slice", func(t *testing.T) {
		var v W
		err := jsoncolor.Unmarshal([]byte(`{"L":[1,2],"Y":9}`), &v)
		var se *jsoncolor.SyntaxError
		require.ErrorAs(t, err, &se)
		require.Len(t, v.L, 1)
		require.Zero(t, v.Y)
	})
	t.Run("map", func(t *testing.T) {
		var v W
		err := jsoncolor.Unmarshal([]byte(`{"M":{"a":1,"b":2},"Y":9}`), &v)
		require.Same(t, errContDisk, err)
		require.Equal(t, map[string]contIO{"a": {}}, v.M)
		require.Zero(t, v.Y)
	})
	t.Run("stream", func(t *testing.T) {
		dec := jsoncolor.NewDecoder(strings.NewReader(`{"I":1} {"Y":2}`))
		var v W
		require.Same(t, errContDisk, dec.Decode(&v))
		require.NoError(t, dec.Decode(&v))
		require.Equal(t, 2, v.Y)
	})
}

// contShared is the error contSharedReader fails with: a value's method
// gets it through a jsontext.Decoder's I/O error.
var contShared = &jsoncolor.UnmarshalTypeError{Value: "shared"}

type contSharedReader struct{}

func (contSharedReader) Read([]byte) (int, error) { return 0, contShared }

func contSharedIO() error {
	_, err := jsontext.NewDecoder(contSharedReader{}).ReadValue()
	return err
}

type (
	contSharedJSON struct{}
	contSharedText struct{}
	contSharedFrom struct{}
	// contSharedSyn's UnmarshalJSON returns the I/O error in a
	// *jsontext.SyntacticError, which encoding/json reports as the error
	// the reader returned.
	contSharedSyn struct{}
)

func (*contSharedSyn) UnmarshalJSON([]byte) error {
	return &jsontext.SyntacticError{ByteOffset: 1, Err: contSharedIO()}
}

func (*contSharedJSON) UnmarshalJSON([]byte) error { return contSharedIO() }

func (*contSharedText) UnmarshalText([]byte) error { return contSharedIO() }

func (*contSharedFrom) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := dec.SkipValue(); err != nil {
		return err
	}
	return contSharedIO()
}

// TestUnmarshal_StopMethodErrorUnchanged checks that the error a reader
// returned, which stops the decoding when a value's method returns it in
// a jsontext.Decoder's I/O error, is returned as it is: the path of the
// member isn't added to it, which would change an error that isn't
// jsoncolor's, and race with other decodes (#125).
func TestUnmarshal_StopMethodErrorUnchanged(t *testing.T) {
	var v struct {
		J contSharedJSON
		T contSharedText
		F contSharedFrom
		S contSharedSyn
	}
	for _, in := range []string{`{"J":1}`, `{"T":"x"}`, `{"F":1}`, `{"S":1}`} {
		for range 2 {
			err := jsoncolor.Unmarshal([]byte(in), &v)
			require.Same(t, contShared, err, in)
			require.Empty(t, contShared.Field, in)
			require.Empty(t, contShared.Struct, in)
		}
	}
}

// stdDecoder is encoding/json's Decoder as a tokenDecoder.
type stdDecoder struct{ *stdjson.Decoder }

func (d stdDecoder) Token() (jsoncolor.Token, error) { return d.Decoder.Token() }

// TestDecoder_TokenMatchesStdlib checks that streamCases have
// encoding/json's results, and that jsoncolor gives them (#135). With
// JSONCOLOR_PRINT_STREAM set, it prints them instead.
func TestDecoder_TokenMatchesStdlib(t *testing.T) {
	var b strings.Builder
	for i, c := range streamCases {
		want := streamCalls(stdDecoder{stdjson.NewDecoder(&streamReader{reads: append([]streamRead(nil), c.reads...)})}, c)
		got := streamCalls(jsoncolor.NewDecoder(&streamReader{reads: append([]streamRead(nil), c.reads...)}), c)
		if os.Getenv("JSONCOLOR_PRINT_STREAM") != "" {
			fmt.Fprintf(&b, "%d %#v\n", i, want)
			continue
		}
		require.Equal(t, want, c.want, "case %d: %q: encoding/json", i, c.calls)
		require.Equal(t, want, got, "case %d: %q", i, c.calls)
	}
	if b.Len() > 0 {
		t.Log("\n" + b.String())
	}
}

// syntaxErrorInputs are malformed JSON inputs, of each kind of syntax
// error.
var syntaxErrorInputs = []string{
	``, ` `, `[1 x`, `{"a" 1`, `[1,]`, `{"a":1,}`, `1 x`, `[1,`, `"\x"`, `"abc`,
	`tru`, `[tru`, `nul`, `{"a`, `{"a":`, `[`, `{`, `1e`, `[1.`, `-`, `12.5e`,
	`[1,2e`, `0.`, `00`, `-0.`, `01`, `[1 2]`, `{"a":1 "b":2}`, `{"a":1]`, `[1}`,
	`{1:2}`, `{"a"}`, `[,1]`, `"\ud800"x`, "[\"\x01\"]", "\xff", `[1,{"a":[2,}]`,
	`  [1, 2, 3+]`, `{"X": "foo", "Y"}`, `{"X":12x}`, `{"F3": -}`, " 42 \x01",
	`{"a":"b",}`, `[1,2,3]]`, `{}}`, `"a" "b"`, `[1e1000x]`, `{"é":é}`,
}

// TestUnmarshal_SyntaxErrorMatchesStdlib checks that a *SyntaxError from
// Unmarshal has encoding/json's message and Offset (#116), whatever the
// target.
func TestUnmarshal_SyntaxErrorMatchesStdlib(t *testing.T) {
	targets := []func() any{newOf[any](), newOf[[]int](), newOf[map[string]int](), newOf[struct{ A, B int }](), newOf[int]()}
	for _, in := range syntaxErrorInputs {
		for _, mk := range targets {
			wantErr := stdjson.Unmarshal([]byte(in), mk())
			gotErr := jsoncolor.Unmarshal([]byte(in), mk())
			var want, got *stdjson.SyntaxError
			require.True(t, errors.As(wantErr, &want), "%q: %v", in, wantErr)
			require.ErrorAs(t, gotErr, &got, "%q", in)
			require.Equal(t, want.Error(), got.Error(), "%q", in)
			require.Equal(t, want.Offset, got.Offset, "%q", in)
		}
	}
}

// TestDecoder_SyntaxErrorMatchesStdlib checks that a *SyntaxError from a
// Decoder has encoding/json's message, and its Offset in the stream.
func TestDecoder_SyntaxErrorMatchesStdlib(t *testing.T) {
	for _, in := range syntaxErrorInputs {
		in := `{"ok":1}  [2]` + "\n" + in
		std := stdjson.NewDecoder(strings.NewReader(in))
		dec := jsoncolor.NewDecoder(strings.NewReader(in))
		for range 4 {
			var a, b any
			wantErr, gotErr := std.Decode(&a), dec.Decode(&b)
			require.Equal(t, a, b, "%q", in)
			var want, got *stdjson.SyntaxError
			if !errors.As(wantErr, &want) {
				require.Equal(t, wantErr, gotErr, "%q", in)
				if wantErr != nil {
					break
				}
				continue
			}
			require.ErrorAs(t, gotErr, &got, "%q", in)
			require.Equal(t, want.Error(), got.Error(), "%q", in)
			require.Equal(t, want.Offset, got.Offset, "%q", in)
			break
		}
	}
}

type (
	uteNamedInt   int64
	uteNamedFloat float32
	uteNamedStr   string
	uteNamedSlice []int
	uteNamedMap   map[string]int
	uteInner      struct{ Q int }
	uteText       struct{}
)

func (*uteText) UnmarshalText([]byte) error { return nil }

type (
	uteByte  uint8
	uteBytes []uteByte
	// uteRest's catch-all values are of a named type, and uteRestNum's
	// are Numbers.
	uteRest struct {
		A    int
		Rest map[string]uteNamedInt `json:",embed"`
	}
	uteRestNum struct {
		Rest map[string]stdjson.Number `json:",embed"`
	}
	uteNumInner struct{ Num stdjson.Number }
	// uteNumEmbed promotes a Number through a nil pointer to an unexported
	// embedded struct.
	uteNumEmbed struct {
		*uteNumInner
		R int
	}
)

type uteT struct {
	A   int
	S   []int
	M   map[string]int
	MI  map[int]int
	P   *int
	X   [2]int
	N   uteNamedInt
	F   uteNamedFloat
	NS  uteNamedStr
	ST  int `json:",string"`
	Num stdjson.Number
	E   error
	T   uteText
	B   []byte
	uteInner
}

// TestUnmarshal_TypeErrorMatchesStdlib checks every field of the
// *UnmarshalTypeError that Unmarshal and Decoder.Decode return against
// encoding/json's (#128): Value, Type, Offset, Struct, Field and Err, and so
// its message.
func TestUnmarshal_TypeErrorMatchesStdlib(t *testing.T) {
	type tc struct {
		in  string
		dst func() any
	}
	tcs := []tc{
		{`{"A":"x","B":"y"}`, newOf[uteT]()},
		{`{"a":"x"}`, newOf[uteT]()},
		{`{"A":{"b":1}}`, newOf[uteT]()},
		{`{"A":[1,2]}`, newOf[uteT]()},
		{`{"A":true}`, newOf[uteT]()},
		{`{"A":1.5}`, newOf[uteT]()},
		{`{"A":1e1000}`, newOf[uteT]()},
		{`{"A":9223372036854775808}`, newOf[uteT]()},
		{` {"A" : "x" , "B":1}`, newOf[uteT]()},
		{`{"S":[1,"x"]}`, newOf[uteT]()},
		{`{"M":{"a/b~c.d":"x"}}`, newOf[uteT]()},
		{`{"MI":{"x":1}}`, newOf[uteT]()},
		{`{"MI":{"1":"x"}}`, newOf[uteT]()},
		{`{"P":"x"}`, newOf[uteT]()},
		{`{"X":[1,"x"]}`, newOf[uteT]()},
		{`{"N":"x"}`, newOf[uteT]()},
		{`{"N":1.5}`, newOf[uteT]()},
		{`{"F":"x"}`, newOf[uteT]()},
		{`{"NS":1}`, newOf[uteT]()},
		{`{"ST":"zz"}`, newOf[uteT]()},
		{`{"ST":12}`, newOf[uteT]()},
		{`{"ST":"1e1000"}`, newOf[uteT]()},
		{`{"Num":"invalid"}`, newOf[uteT]()},
		{`{"Num":true}`, newOf[uteT]()},
		{`{"E":1}`, newOf[uteT]()},
		{`{"T":1}`, newOf[uteT]()},
		{`{"B":"!!"}`, newOf[uteT]()},
		{`{"Q":"x"}`, newOf[uteT]()},
		{`{"A":1,"S":"x"}`, newOf[uteT]()},
		{`[1,"x"]`, newOf[uteNamedSlice]()},
		{`{"a":"x"}`, newOf[uteNamedMap]()},
		{`{"a":"x"}`, newOf[map[string]int]()},
		{`"x"`, newOf[uteNamedInt]()},
		{`"x"`, newOf[int]()},
		{`[1e1000,2]`, newOf[any]()},
		{`{"z":"x"}`, newOf[uteRest]()},
		{`{"A":1,"z":1.5}`, newOf[uteRest]()},
		{`{"z":true}`, newOf[uteRestNum]()},
		{`{"z":"x"}`, newOf[uteRestNum]()},
		{`[1,300]`, newOf[[]uteByte]()},
		{`[1,"x"]`, newOf[uteBytes]()},
		{`{"Num":"x","R":1}`, newOf[uteNumEmbed]()},
		{`{"a":[1,{"b":1e1000}]}`, newOf[any]()},
	}
	for _, tc := range tcs {
		t.Run(tc.in, func(t *testing.T) {
			var want, got *stdjson.UnmarshalTypeError
			wantErr := stdjson.Unmarshal([]byte(tc.in), tc.dst())
			gotErr := jsoncolor.Unmarshal([]byte(tc.in), tc.dst())
			require.True(t, errors.As(wantErr, &want), "%v", wantErr)
			require.ErrorAs(t, gotErr, &got)
			requireSameTypeError(t, want, got)
			require.Equal(t, wantErr.Error(), gotErr.Error())
		})
	}

	// Through a Decoder, the offset is within the value decoded.
	in := `{"A":1}  {"A":"x"}`
	std := stdjson.NewDecoder(strings.NewReader(in))
	dec := jsoncolor.NewDecoder(strings.NewReader(in))
	for i := range 2 {
		var a, b uteT
		wantErr, gotErr := std.Decode(&a), dec.Decode(&b)
		if i == 0 {
			require.NoError(t, wantErr)
			require.NoError(t, gotErr)
			continue
		}
		var want, got *stdjson.UnmarshalTypeError
		require.True(t, errors.As(wantErr, &want))
		require.ErrorAs(t, gotErr, &got)
		requireSameTypeError(t, want, got)
	}
}

// newOf returns a function that returns a new *T.
func newOf[T any]() func() any { return func() any { return new(T) } }

func requireSameTypeError(t *testing.T, want, got *stdjson.UnmarshalTypeError) {
	t.Helper()
	require.Equal(t, want.Value, got.Value, "Value")
	require.Equal(t, want.Type, got.Type, "Type")
	require.Equal(t, want.Offset, got.Offset, "Offset")
	require.Equal(t, want.Struct, got.Struct, "Struct")
	require.Equal(t, want.Field, got.Field, "Field")
	if want.Err == nil {
		require.NoError(t, got.Err, "Err")
	} else {
		require.EqualError(t, got.Err, want.Err.Error(), "Err")
	}
}
