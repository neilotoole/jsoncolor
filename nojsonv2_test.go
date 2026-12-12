//go:build !goexperiment.jsonv2

package jsoncolor_test

import (
	stdjson "encoding/json"
	"strings"
	"testing"

	"github.com/neilotoole/jsoncolor"
	"github.com/stretchr/testify/require"
)

// TestMarshal_ShallowPointerCycleMatchesStdlib verifies that, without the
// jsonv2 experiment, where encoding/json's older implementation counts the
// pointers it follows and so catches a cycle through pointers and
// interfaces alone at any depth, jsoncolor fails on one as it does.
func TestMarshal_ShallowPointerCycleMatchesStdlib(t *testing.T) {
	var selfAny any
	selfAny = &selfAny
	var selfP pcP
	selfP = &selfP
	var pingAny, pongAny any
	pingAny, pongAny = &pongAny, &pingAny

	for name, v := range map[string]any{
		"any":           selfAny,
		"named_pointer": selfP,
		"mutual":        pingAny,
		"in_struct":     struct{ A any }{selfAny},
	} {
		t.Run(name, func(t *testing.T) {
			_, wantErr := stdjson.Marshal(v)
			_, gotErr := jsoncolor.Marshal(v)
			var want, got *jsoncolor.UnsupportedValueError
			require.ErrorAs(t, wantErr, &want)
			require.ErrorAs(t, gotErr, &got)
			require.Equal(t, want.Str, got.Str)
			require.Equal(t, want.Value.Type(), got.Value.Type())
		})
	}
}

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
