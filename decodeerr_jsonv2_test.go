//go:build goexperiment.jsonv2

package jsoncolor

import "testing"

// TestJSONTextIOErrorType checks that jsontextIOErrorType is the type of
// jsontext's error for one from a reader, which methodStopError matches
// to stop the decoding as encoding/json does: it's unexported, so a probe
// finds it, and a change to jsontext would go unnoticed otherwise.
func TestJSONTextIOErrorType(t *testing.T) {
	if got := jsontextIOErrorType.String(); got != "*jsontext.ioError" {
		t.Fatalf("jsontextIOErrorType is %s, want *jsontext.ioError", got)
	}
}
