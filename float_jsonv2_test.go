//go:build goexperiment.jsonv2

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

// TestMarshal_UnsupportedFloatKey checks that the *UnsupportedValueError
// for a NaN or infinite map key holds the key in its own type, as
// encoding/json does (see TestMarshal_UnsupportedFloatValue). Without the
// jsonv2 experiment, encoding/json doesn't accept float keys at all.
func TestMarshal_UnsupportedFloatKey(t *testing.T) {
	for _, v := range []any{
		map[float32]int{float32(math.NaN()): 1},
		map[namedFloat64]int{namedFloat64(math.Inf(1)): 1},
		map[any]int{float32(math.NaN()): 1},
		map[any]int{namedFloat32(math.Inf(-1)): 1},
	} {
		t.Run(fmt.Sprintf("%T", v), func(t *testing.T) {
			_, wantErr := stdjson.Marshal(v)
			_, err := jsoncolor.Marshal(v)
			var want, got *stdjson.UnsupportedValueError
			require.True(t, errors.As(wantErr, &want), "%v", wantErr)
			require.ErrorAs(t, err, &got)
			require.Equal(t, want.Str, got.Str)
			require.Equal(t, want.Value.Type(), got.Value.Type())
		})
	}
}
