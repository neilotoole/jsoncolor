//go:build goexperiment.jsonv2

package jsoncolor_test

import (
	"encoding/json/jsontext"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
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
