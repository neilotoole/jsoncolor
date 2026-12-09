//go:build goexperiment.jsonv2

package jsoncolor_test

import (
	"encoding/json/jsontext"
	"io"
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
