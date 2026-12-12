//go:build !goexperiment.jsonv2

package jsoncolor_test

import (
	stdjson "encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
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
