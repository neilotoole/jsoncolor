package jsoncolor_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// muJSON's UnmarshalJSON returns err.
type muJSON struct{ err error }

func (m *muJSON) UnmarshalJSON([]byte) error { return m.err }

// muText's UnmarshalText returns err.
type muText struct{ err error }

func (m *muText) UnmarshalText([]byte) error { return m.err }

// TestUnmarshal_MethodErrUnsupported: an UnmarshalJSON or UnmarshalText
// method may not return errors.ErrUnsupported, or an error that wraps it,
// which only UnmarshalJSONFrom may decline with. jsoncolor returns Go
// 1.27's encoding/json's error for that in its place (#154), also with
// GOEXPERIMENT=nojsonv2, whose encoding/json returns the method's error.
// Other errors are returned as they are.
func TestUnmarshal_MethodErrUnsupported(t *testing.T) {
	wrapped := fmt.Errorf("declined: %w", errors.ErrUnsupported)
	other := errors.New("other")
	tests := []struct {
		name string
		v    any
		want string
	}{
		{"json", &muJSON{errors.ErrUnsupported}, "UnmarshalJSON method may not return errors.ErrUnsupported"},
		{"json-wrapped", &muJSON{wrapped}, "UnmarshalJSON method may not return errors.ErrUnsupported"},
		{"json-other", &muJSON{other}, "other"},
		{"text", &muText{errors.ErrUnsupported}, "UnmarshalText method may not return errors.ErrUnsupported"},
		{"text-wrapped", &muText{wrapped}, "UnmarshalText method may not return errors.ErrUnsupported"},
		{"text-other", &muText{other}, "other"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := jsoncolor.Unmarshal([]byte(`"x"`), tc.v)
			require.EqualError(t, err, tc.want)
			require.NotErrorIs(t, err, errors.ErrUnsupported)
			// A new error each time, as in encoding/json.
			again := jsoncolor.Unmarshal([]byte(`"x"`), tc.v)
			require.EqualError(t, again, tc.want)
			if tc.want != "other" {
				require.False(t, err == again, "the same error twice") //nolint:errorlint // its identity
			}
		})
	}
}
