package jsoncolor_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// TestUnmarshal_EmbedFallbackRawNotObject verifies that decoding into a
// RawMessage catch-all field whose content is not a JSON object fails,
// rather than panicking as Go 1.27.4's encoding/json does.
func TestUnmarshal_EmbedFallbackRawNotObject(t *testing.T) {
	type R struct {
		R jsoncolor.RawMessage `json:",embed"`
	}
	for _, raw := range []string{`[1]`, `}`, ` `} {
		v := R{jsoncolor.RawMessage(raw)}
		err := jsoncolor.Unmarshal([]byte(`{"a":1}`), &v)
		var te *jsoncolor.UnmarshalTypeError
		require.ErrorAs(t, err, &te, "%q", raw)
	}
}

// TestUnmarshal_EmbedFallbackUnexportedNilPointer verifies that a member
// for a catch-all field promoted through a nil pointer to an unexported
// embedded struct fails, as any field there does, rather than panicking as
// Go 1.27.4's encoding/json does.
func TestUnmarshal_EmbedFallbackUnexportedNilPointer(t *testing.T) {
	type inner struct {
		M map[string]int `json:",embed"`
	}
	type outer struct {
		X int
		*inner
	}
	var v outer
	err := jsoncolor.Unmarshal([]byte(`{"X":1,"k":2}`), &v)
	require.ErrorContains(t, err, "cannot set embedded pointer to unexported struct")
}
