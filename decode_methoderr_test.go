package jsoncolor_test

import (
	"reflect"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// sharedTypeErr is the *UnmarshalTypeError that sharedErrValue's
// UnmarshalJSON method returns, the same one each time.
var sharedTypeErr = &jsoncolor.UnmarshalTypeError{Value: "x", Type: reflect.TypeFor[int]()}

type (
	sharedErrValue struct{}
	freshErrValue  struct{}
)

func (*sharedErrValue) UnmarshalJSON([]byte) error { return sharedTypeErr }

func (*freshErrValue) UnmarshalJSON([]byte) error {
	return &jsoncolor.UnmarshalTypeError{Value: "x", Type: reflect.TypeFor[int]()}
}

// TestUnmarshal_MethodTypeErrorUnchanged checks that the path to a value
// whose UnmarshalJSON method returns an *UnmarshalTypeError is added to a
// copy of the error, not to the method's own (#125). v0.10.1 wrote it into
// the method's error, so one returned more than once got the path again
// each time ("X.X.X."), and concurrent decodes raced on it.
func TestUnmarshal_MethodTypeErrorUnchanged(t *testing.T) {
	// The message is v0.10.1's for a new error each time.
	const want = "json: cannot unmarshal x into Go struct field struct { X jsoncolor_test.freshErrValue }.X. of type int"
	var fresh struct{ X freshErrValue }
	require.EqualError(t, jsoncolor.Unmarshal([]byte(`{"X":1}`), &fresh), want)

	const wantShared = "json: cannot unmarshal x into Go struct field struct { X jsoncolor_test.sharedErrValue }.X. of type int"
	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var s struct{ X sharedErrValue }
			err := jsoncolor.Unmarshal([]byte(`{"X":1}`), &s)
			require.EqualError(t, err, wantShared)
			var ute *jsoncolor.UnmarshalTypeError
			require.ErrorAs(t, err, &ute)
			require.Equal(t, "X.", ute.Field)
			require.NotSame(t, sharedTypeErr, ute)
		}()
	}
	wg.Wait()
	require.Empty(t, sharedTypeErr.Field)
	require.Empty(t, sharedTypeErr.Struct)

	// At the top level, with no path to add, the method's error is
	// returned as it is, as in v0.10.1.
	require.Same(t, sharedTypeErr, jsoncolor.Unmarshal([]byte(`1`), new(sharedErrValue)))
}
