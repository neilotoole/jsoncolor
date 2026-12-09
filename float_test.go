package jsoncolor_test

import (
	stdjson "encoding/json"
	"errors"
	"fmt"
	"math"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

type (
	namedFloat64 float64
	namedFloat32 float32
)

// TestMarshal_UnsupportedFloatValue checks that the *UnsupportedValueError
// for NaN or an infinity holds the value in its own type, as encoding/json
// does (Go issue 81176), in both experiment modes. jsoncolor gave every
// float as a float64.
func TestMarshal_UnsupportedFloatValue(t *testing.T) {
	for _, v := range []any{
		math.NaN(),
		float32(math.NaN()),
		namedFloat64(math.Inf(1)),
		namedFloat32(math.Inf(-1)),
		[]float32{float32(math.Inf(1))},
		map[string]namedFloat64{"k": namedFloat64(math.NaN())},
		struct{ F namedFloat32 }{namedFloat32(math.NaN())},
	} {
		t.Run(fmt.Sprintf("%T", v), func(t *testing.T) {
			_, wantErr := stdjson.Marshal(v)
			_, err := jsoncolor.Marshal(v)
			var want, got *stdjson.UnsupportedValueError
			require.True(t, errors.As(wantErr, &want))
			require.ErrorAs(t, err, &got)
			require.Equal(t, want.Str, got.Str)
			require.Equal(t, want.Value.Type(), got.Value.Type())
			require.Equal(t, math.IsNaN(want.Value.Float()), math.IsNaN(got.Value.Float()))
			if !math.IsNaN(want.Value.Float()) {
				require.Equal(t, want.Value.Float(), got.Value.Float())
			}
		})
	}
}
