package jsoncolor_test

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// The tests in this file check that decoding goes on after an error that
// doesn't stop it, as in Go 1.27's encoding/json (#129): the error is
// recorded, the rest of the input is decoded, and the first such error is
// returned. The values expected are encoding/json's, with or without
// GOEXPERIMENT=nojsonv2 where the two agree, and its default otherwise.

type contT struct {
	A int
	B string
}

type contNested struct {
	A int
	B contT
	C int
}

var errContMethod = errors.New("method fails")

type contMethod struct{ V int }

func (m *contMethod) UnmarshalJSON(b []byte) error {
	switch string(b) {
	case `"bad"`:
		return errContMethod
	case `"syntax"`:
		return &jsoncolor.SyntaxError{}
	}
	m.V = 1
	return nil
}

type contText struct{ V string }

func (m *contText) UnmarshalText(b []byte) error {
	if string(b) == "bad" {
		return errContMethod
	}
	m.V = string(b)
	return nil
}

// contKey is a map key whose UnmarshalText rejects "x".
type contKey string

func (k *contKey) UnmarshalText(b []byte) error {
	if string(b) == "x" {
		return errContMethod
	}
	*k = contKey(b)
	return nil
}

// requireTypeError requires err to be an *UnmarshalTypeError whose message
// names field.
func requireTypeError(t *testing.T, err error, field string) {
	t.Helper()
	var te *jsoncolor.UnmarshalTypeError
	require.ErrorAs(t, err, &te)
	require.Contains(t, te.Field, field)
}

func TestUnmarshal_ContinueStruct(t *testing.T) {
	t.Run("type-mismatch", func(t *testing.T) {
		var v contT
		err := jsoncolor.Unmarshal([]byte(`{"A":"x","B":"y"}`), &v)
		requireTypeError(t, err, "A")
		require.Equal(t, contT{B: "y"}, v)
	})
	t.Run("first-error", func(t *testing.T) {
		var v contT
		err := jsoncolor.Unmarshal([]byte(`{"B":2,"A":"x"}`), &v)
		requireTypeError(t, err, "B")
		require.Equal(t, contT{}, v)
	})
	t.Run("kept", func(t *testing.T) {
		v := contT{A: 9}
		err := jsoncolor.Unmarshal([]byte(`{"A":"x","B":"y"}`), &v)
		requireTypeError(t, err, "A")
		require.Equal(t, contT{A: 9, B: "y"}, v)
	})
	t.Run("nested", func(t *testing.T) {
		var v contNested
		err := jsoncolor.Unmarshal([]byte(`{"A":1,"B":{"A":"x","B":"y"},"C":3}`), &v)
		requireTypeError(t, err, "B.A")
		require.Equal(t, contNested{A: 1, B: contT{B: "y"}, C: 3}, v)
	})
	t.Run("nil-pointer", func(t *testing.T) {
		// The pointer is allocated before the error, as in encoding/json.
		var v struct {
			N *contT
			B string
		}
		err := jsoncolor.Unmarshal([]byte(`{"N":"x","B":"y"}`), &v)
		requireTypeError(t, err, "N")
		require.Equal(t, &contT{}, v.N)
		require.Equal(t, "y", v.B)
	})
	t.Run("overflow", func(t *testing.T) {
		var v struct {
			A int
			B int8
			C uint
			D string
		}
		err := jsoncolor.Unmarshal([]byte(`{"A":9223372036854775808,"B":300,"C":-1,"D":"y"}`), &v)
		requireTypeError(t, err, "A")
		require.Equal(t, "y", v.D)
	})
	t.Run("string-option", func(t *testing.T) {
		var v struct {
			Q int `json:",string"`
			B string
		}
		err := jsoncolor.Unmarshal([]byte(`{"Q":"zz","B":"y"}`), &v)
		requireTypeError(t, err, "Q")
		require.Equal(t, "y", v.B)
	})
	t.Run("bytes", func(t *testing.T) {
		var v struct {
			Z []byte
			B string
		}
		err := jsoncolor.Unmarshal([]byte(`{"Z":"!!","B":"y"}`), &v)
		var te *jsoncolor.UnmarshalTypeError
		require.ErrorAs(t, err, &te)
		require.Equal(t, "y", v.B)
	})
	t.Run("interface-with-methods", func(t *testing.T) {
		var v struct {
			X interface{ M() }
			Y int
		}
		err := jsoncolor.Unmarshal([]byte(`{"X":1,"Y":2}`), &v)
		requireTypeError(t, err, "X")
		require.Equal(t, 2, v.Y)
	})
}

func TestUnmarshal_ContinueMethodError(t *testing.T) {
	t.Run("UnmarshalJSON", func(t *testing.T) {
		var v struct {
			M contMethod
			B string
			S []int
		}
		err := jsoncolor.Unmarshal([]byte(`{"M":"bad","B":"y","S":[1,"x",3]}`), &v)
		require.Same(t, errContMethod, err)
		require.Equal(t, "y", v.B)
		require.Equal(t, []int{1, 0, 3}, v.S)
	})
	t.Run("syntax-error", func(t *testing.T) {
		// A method's *SyntaxError is its own, not one in the input.
		var v map[string]contMethod
		err := jsoncolor.Unmarshal([]byte(`{"m":"syntax","n":2}`), &v)
		var se *jsoncolor.SyntaxError
		require.ErrorAs(t, err, &se)
		require.Equal(t, map[string]contMethod{"m": {}, "n": {V: 1}}, v)
	})
	t.Run("UnmarshalText", func(t *testing.T) {
		var v struct {
			T contText
			Y int
		}
		err := jsoncolor.Unmarshal([]byte(`{"T":"bad","Y":2}`), &v)
		require.Same(t, errContMethod, err)
		require.Equal(t, 2, v.Y)
	})
}

func TestUnmarshal_ContinueArray(t *testing.T) {
	t.Run("slice", func(t *testing.T) {
		var v []int
		err := jsoncolor.Unmarshal([]byte(`[1,"x",3]`), &v)
		requireTypeError(t, err, "1")
		require.Equal(t, []int{1, 0, 3}, v)
	})
	t.Run("slice-reused", func(t *testing.T) {
		// The element that fails keeps what the slice held there.
		v := []int{7, 8, 9, 10}
		err := jsoncolor.Unmarshal([]byte(`[1,"x",3]`), &v)
		requireTypeError(t, err, "1")
		require.Equal(t, []int{1, 8, 3}, v)
	})
	t.Run("array", func(t *testing.T) {
		v := [2]int{5, 6}
		err := jsoncolor.Unmarshal([]byte(`["x",2,3]`), &v)
		requireTypeError(t, err, "0")
		require.Equal(t, [2]int{5, 2}, v)
	})
	t.Run("structs", func(t *testing.T) {
		var v []contT
		err := jsoncolor.Unmarshal([]byte(`[{"A":"x","B":"y"},{"A":2,"B":"z"}]`), &v)
		requireTypeError(t, err, "0.A")
		require.Equal(t, []contT{{B: "y"}, {A: 2, B: "z"}}, v)
	})
}

func TestUnmarshal_ContinueInterface(t *testing.T) {
	t.Run("slice", func(t *testing.T) {
		// As in encoding/json, a number that doesn't fit a float64 is 0.
		var v []any
		err := jsoncolor.Unmarshal([]byte(`[1,1e1000,3]`), &v)
		requireTypeError(t, err, "1")
		require.Equal(t, []any{1.0, 0.0, 3.0}, v)
	})
	t.Run("nested", func(t *testing.T) {
		var v struct {
			X any
			B string
		}
		err := jsoncolor.Unmarshal([]byte(`{"X":{"a":[1,1e1000]},"B":"y"}`), &v)
		requireTypeError(t, err, "a.1")
		require.Equal(t, map[string]any{"a": []any{1.0, 0.0}}, v.X)
		require.Equal(t, "y", v.B)
	})
	t.Run("replaced", func(t *testing.T) {
		v := struct {
			X any
			B string
		}{X: "keep"}
		err := jsoncolor.Unmarshal([]byte(`{"X":1e1000,"B":"y"}`), &v)
		requireTypeError(t, err, "X")
		require.Equal(t, 0.0, v.X)
		require.Equal(t, "y", v.B)
	})
	t.Run("top", func(t *testing.T) {
		var v any = "keep"
		err := jsoncolor.Unmarshal([]byte(`1e1000`), &v)
		var te *jsoncolor.UnmarshalTypeError
		require.ErrorAs(t, err, &te)
		require.Equal(t, 0.0, v)
	})
}

func TestUnmarshal_ContinueMap(t *testing.T) {
	t.Run("key", func(t *testing.T) {
		// A key that fails is skipped, with its value.
		var v map[contKey]int
		err := jsoncolor.Unmarshal([]byte(`{"x":1,"k2":2}`), &v)
		require.Same(t, errContMethod, err)
		require.Equal(t, map[contKey]int{"k2": 2}, v)
	})
	t.Run("only-key", func(t *testing.T) {
		// The map is made before its first key.
		var v map[contKey]int
		err := jsoncolor.Unmarshal([]byte(`{"x":{"deep":[1]}}`), &v)
		require.Same(t, errContMethod, err)
		require.NotNil(t, v)
		require.Empty(t, v)
	})
	t.Run("int-key", func(t *testing.T) {
		var v map[int]int
		err := jsoncolor.Unmarshal([]byte(`{"x":1,"2":2}`), &v)
		var te *jsoncolor.UnmarshalTypeError
		require.ErrorAs(t, err, &te)
		require.Equal(t, map[int]int{2: 2}, v)
	})
	t.Run("value", func(t *testing.T) {
		// A value that fails is set, as far as its decoding got.
		var v map[string]int
		err := jsoncolor.Unmarshal([]byte(`{"a":"x","b":2}`), &v)
		requireTypeError(t, err, "a")
		require.Equal(t, map[string]int{"a": 0, "b": 2}, v)
	})
	t.Run("struct-value", func(t *testing.T) {
		var v map[string]contT
		err := jsoncolor.Unmarshal([]byte(`{"k":{"A":"x","B":"y"},"l":{"A":1}}`), &v)
		requireTypeError(t, err, "k.A")
		require.Equal(t, map[string]contT{"k": {B: "y"}, "l": {A: 1}}, v)
	})
	t.Run("interface-value", func(t *testing.T) {
		var v map[string]any
		err := jsoncolor.Unmarshal([]byte(`{"a":1e1000,"b":2}`), &v)
		requireTypeError(t, err, "a")
		require.Equal(t, map[string]any{"a": 0.0, "b": 2.0}, v)
	})
}

func TestDecoder_ContinueUnknownField(t *testing.T) {
	decode := func(in string) (contT, error) {
		var v contT
		dec := jsoncolor.NewDecoder(strings.NewReader(in))
		dec.DisallowUnknownFields()
		err := dec.Decode(&v)
		return v, err
	}

	v, err := decode(`{"A":1,"X":2,"B":"y"}`)
	require.EqualError(t, err, `json: unknown field "X"`)
	require.Equal(t, contT{A: 1, B: "y"}, v)

	v, err = decode(`{"X":{"deep":[1]},"A":"x","B":"y"}`)
	require.EqualError(t, err, `json: unknown field "X"`)
	require.Equal(t, contT{B: "y"}, v)

	// The first error is returned, whichever it is.
	v, err = decode(`{"A":"x","X":2,"B":"y"}`)
	requireTypeError(t, err, "A")
	require.Equal(t, contT{B: "y"}, v)
}

func TestDecoder_ContinueStream(t *testing.T) {
	// The value after one with an error is decoded as usual.
	dec := jsoncolor.NewDecoder(strings.NewReader(`{"A":"x","B":"y"} {"A":2,"B":"z"}`))
	var v contT
	requireTypeError(t, dec.Decode(&v), "A")
	require.Equal(t, contT{B: "y"}, v)
	v = contT{}
	require.NoError(t, dec.Decode(&v))
	require.Equal(t, contT{A: 2, B: "z"}, v)
}

func TestUnmarshal_ContinueEmbeddedPointer(t *testing.T) {
	type embed struct{ Q int }
	type S struct {
		*embed
		R int
	}
	var v S
	err := jsoncolor.Unmarshal([]byte(`{"Q":1,"R":2}`), &v)
	var te *jsoncolor.UnmarshalTypeError
	require.ErrorAs(t, err, &te)
	require.Equal(t, "number", te.Value)

	// The error names the kind of the value, null too.
	v = S{}
	err = jsoncolor.Unmarshal([]byte(`{"Q":null,"R":2}`), &v)
	require.ErrorAs(t, err, &te)
	require.Equal(t, "null", te.Value)
	require.Equal(t, 2, v.R)

	v = S{}
	err = jsoncolor.Unmarshal([]byte(`{"Q":1,"R":2}`), &v)
	require.ErrorAs(t, err, &te)
	require.Equal(t, "S", te.Type.Name())
	require.ErrorContains(t, err, "cannot set embedded pointer to unexported struct type")
	require.Nil(t, v.embed)
	require.Equal(t, 2, v.R)
}

// TestUnmarshal_ContinueThenStop checks that the errors that do stop the
// decoding are reported over one recorded before them, as encoding/json,
// which checks the input before decoding it, reports them.
func TestUnmarshal_ContinueThenStop(t *testing.T) {
	t.Run("syntax", func(t *testing.T) {
		var v contT
		err := jsoncolor.Unmarshal([]byte(`{"A":"x","B":"y",}`), &v)
		var se *jsoncolor.SyntaxError
		require.ErrorAs(t, err, &se)
	})
	t.Run("depth", func(t *testing.T) {
		var v struct {
			A int
			B any
		}
		in := `{"A":"x","B":` + strings.Repeat("[", 10001) + strings.Repeat("]", 10001) + `}`
		err := jsoncolor.Unmarshal([]byte(in), &v)
		require.EqualError(t, err, "exceeded max depth")
	})
	t.Run("malformed-number", func(t *testing.T) {
		// A number malformed after its digits, such as "1.", into an
		// integer is a syntax error, not a type error to go on from.
		for _, tt := range []struct {
			in string
			v  any
		}{
			{`[1.,2]`, new([]int)},
			{`{"A":1.,"B":"y"}`, new(contT)},
			{`[-12E,3]`, new([]int8)},
			{`[1e]`, new([]uint)},
			{`1.`, new(int)},
		} {
			err := jsoncolor.Unmarshal([]byte(tt.in), tt.v)
			var se *jsoncolor.SyntaxError
			require.ErrorAs(t, err, &se, tt.in)
		}
	})
	t.Run("trailing", func(t *testing.T) {
		var v contT
		err := jsoncolor.Unmarshal([]byte(`{"A":"x"} x`), &v)
		var se *jsoncolor.SyntaxError
		require.ErrorAs(t, err, &se)
	})
	t.Run("format", func(t *testing.T) {
		// An object for a struct with json/v2's format option stops the
		// decoding, as in encoding/json.
		type F struct {
			X int `json:",format:foo"`
		}
		var v struct {
			F F
			B string
		}
		err := jsoncolor.Unmarshal([]byte(`{"F":{"X":1},"B":"y"}`), &v)
		var te *jsoncolor.UnmarshalTypeError
		require.ErrorAs(t, err, &te)
		require.ErrorContains(t, err, "unsupported `format` tag option")
		require.Empty(t, v.B)
	})
}

// TestUnmarshal_SyntaxErrorPartial checks what a syntax error leaves in
// the target. jsoncolor decodes in one pass, as json/v2's own Unmarshal
// does, so what precedes the error is decoded; encoding/json, which checks
// the whole input first, leaves the target as it was (#129). Neither
// documents it. An interface{} keeps its value, as in both, since its
// JSON value is read whole before it's decoded.
func TestUnmarshal_SyntaxErrorPartial(t *testing.T) {
	type W struct {
		B string
		X any
	}
	for _, in := range []string{`{"B":"y","X":[1,`, `{"B":"y","X":{"a":}}`, `{"B":"y","X":tru}`} {
		t.Run(in, func(t *testing.T) {
			v := W{X: "keep"}
			err := jsoncolor.Unmarshal([]byte(in), &v)
			var se *jsoncolor.SyntaxError
			require.ErrorAs(t, err, &se)
			require.Equal(t, W{B: "y", X: "keep"}, v)
		})
	}

	t.Run("top", func(t *testing.T) {
		var v any = "keep"
		err := jsoncolor.Unmarshal([]byte(`[1,`), &v)
		var se *jsoncolor.SyntaxError
		require.ErrorAs(t, err, &se)
		require.Equal(t, "keep", v)
	})
}

type (
	contEOFJSON struct{}
	contEOFText struct{}
)

func (*contEOFJSON) UnmarshalJSON([]byte) error { return io.EOF }

func (*contEOFText) UnmarshalText([]byte) error { return io.EOF }

// TestUnmarshal_ContinueMethodEOF checks that io.EOF from a value's
// UnmarshalJSON or UnmarshalText method is the *SyntaxError for input that
// ends early, as in encoding/json, which doesn't stop the decoding, and
// isn't io.EOF from Decoder.Decode, which would end the stream there.
func TestUnmarshal_ContinueMethodEOF(t *testing.T) {
	type W struct {
		J contEOFJSON
		T contEOFText
		Y int
	}
	for _, in := range []string{`{"J":1,"Y":9}`, `{"T":"x","Y":9}`} {
		t.Run(in, func(t *testing.T) {
			var v W
			err := jsoncolor.Unmarshal([]byte(in), &v)
			var se *jsoncolor.SyntaxError
			require.ErrorAs(t, err, &se)
			require.EqualError(t, err, "unexpected end of JSON input")
			require.Equal(t, 9, v.Y)
		})
	}

	t.Run("stream", func(t *testing.T) {
		dec := jsoncolor.NewDecoder(strings.NewReader(`{"J":1} {"Y":2}`))
		var v W
		err := dec.Decode(&v)
		var se *jsoncolor.SyntaxError
		require.ErrorAs(t, err, &se)
		require.NoError(t, dec.Decode(&v))
		require.Equal(t, 2, v.Y)
	})

	t.Run("wrapped", func(t *testing.T) {
		// Only io.EOF itself: an error that wraps it is the method's own.
		var v struct {
			W contWrappedEOF
		}
		err := jsoncolor.Unmarshal([]byte(`{"W":1}`), &v)
		require.ErrorIs(t, err, io.EOF)
		var se *jsoncolor.SyntaxError
		require.False(t, errors.As(err, &se))
	})
}

type contWrappedEOF struct{}

func (*contWrappedEOF) UnmarshalJSON([]byte) error { return fmt.Errorf("wrapped: %w", io.EOF) }

// TestUnmarshal_FormatGivesWay checks that the error for an object decoded
// into a struct with json/v2's format option, which stops the decoding,
// gives way to an error recorded before it, as in encoding/json.
func TestUnmarshal_FormatGivesWay(t *testing.T) {
	type F struct {
		X int `json:",format:foo"`
	}
	type N struct {
		B int
		F F
		C int
	}
	type W struct {
		A int
		F F
		N N
		Y int
	}
	tests := []struct {
		in, field string
	}{
		{`{"A":"bad","F":{"X":1},"Y":9}`, "A"},
		{`{"A":"bad","N":{"B":"bad","F":{"X":1},"C":1},"Y":9}`, "A"},
		{`{"N":{"B":"bad","F":{"X":1},"C":1},"Y":9}`, "N.B"},
		{`{"N":{"F":{"X":1},"C":1},"Y":9}`, "N.F"},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			var v W
			err := jsoncolor.Unmarshal([]byte(tt.in), &v)
			requireTypeError(t, err, tt.field)
			// The decoding stops all the same.
			require.Zero(t, v.N.C)
			require.Zero(t, v.Y)
		})
	}
}

// contStringKey is a map key that counts the calls to its String method.
type contStringKey string

var contStringCalls int

func (k contStringKey) String() string {
	contStringCalls++
	return string(k)
}

// TestUnmarshal_FormatGivesWayKey checks that a map's key isn't formatted,
// which calls its String method, for the errors from its values, even one
// that gives way to an earlier one (see TestUnmarshal_FormatGivesWay): the
// path of an *UnmarshalTypeError holds the key as in the input.
func TestUnmarshal_FormatGivesWayKey(t *testing.T) {
	type F struct {
		X int `json:",format:foo"`
	}
	contStringCalls = 0
	var v map[contStringKey]F
	err := jsoncolor.Unmarshal([]byte(`{"a":1,"b":{}}`), &v)
	requireTypeError(t, err, "a")
	require.Zero(t, contStringCalls)
}
