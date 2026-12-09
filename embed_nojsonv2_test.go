//go:build !goexperiment.jsonv2

package jsoncolor_test

import (
	stdjson "encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// TestMarshal_EmbedFallbackInvalidNoJSONv2 pins what encoding a RawMessage
// catch-all field that holds invalid JSON reports without the jsonv2
// experiment, where there is no jsontext to report it as Go 1.27 does by
// default (see TestMarshal_EmbedFallbackInvalidMatchesStdlib): an
// *UnsupportedValueError with jsoncolor's own message, with Value unset, as
// for members nested too deep below the struct.
func TestMarshal_EmbedFallbackInvalidNoJSONv2(t *testing.T) {
	type R struct {
		X int
		R stdjson.RawMessage `json:",embed"`
	}
	nest := strings.Repeat("[", 9999) + strings.Repeat("]", 9999)
	for raw, want := range map[string]string{
		`{"a":1,}`:           "invalid character '}' looking for beginning of object key string",
		`{"a":1} x`:          "invalid character 'x' after top-level value",
		`{"a":` + nest + `}`: "exceeded max depth",
		`[1]`:                "embedded raw value must be a JSON object",
		` x`:                 "embedded raw value must be a JSON object",
		`   `:                "unexpected EOF",
	} {
		_, err := jsoncolor.Marshal([]R{{1, stdjson.RawMessage(raw)}})
		var ue *jsoncolor.UnsupportedValueError
		require.ErrorAs(t, err, &ue)
		require.Equal(t, "json: unsupported value: "+want, err.Error())
		require.False(t, ue.Value.IsValid())
	}
}
