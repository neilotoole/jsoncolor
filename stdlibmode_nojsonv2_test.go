//go:build !goexperiment.jsonv2

package jsoncolor

import (
	"errors"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"
)

// stdlibJSONv2 reports whether encoding/json is backed by json/v2; see
// stdlibmode_jsonv2_test.go.
const stdlibJSONv2 = false

// TestUnmarshalTypeErrorWrappers checks that, without the jsonv2
// experiment, an *UnmarshalTypeError with a reason added unwraps to the
// *UnmarshalTypeError, and one with a cause added unwraps to both.
func TestUnmarshalTypeErrorWrappers(t *testing.T) {
	e := &UnmarshalTypeError{Value: "object", Type: reflect.TypeFor[int]()}
	require.Same(t, e, errors.Unwrap(unmarshalTypeErrorWithReason(e, "reason")))

	cause := errors.New("cause")
	err := unmarshalTypeErrorWithErr(e, cause)
	var te *UnmarshalTypeError
	require.ErrorAs(t, err, &te)
	require.Same(t, e, te)
	require.ErrorIs(t, err, cause)
	require.EqualError(t, err, e.Error()+": cause")
}
