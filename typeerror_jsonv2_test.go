//go:build goexperiment.jsonv2

package jsoncolor_test

import (
	stdjson "encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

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
