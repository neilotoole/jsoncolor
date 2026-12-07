//go:build goexperiment.jsonv2

package jsoncolor

import (
	jsonv2 "encoding/json/v2"
	"errors"
	"reflect"
)

// The MarshalJSONTo and UnmarshalJSONFrom methods of json/v2, which back
// encoding/json in Go 1.27. Their package exists only with the jsonv2
// experiment, which is on by default; with GOEXPERIMENT=nojsonv2,
// encoding/json ignores these methods and so does jsoncolor (nojsonv2.go).
var (
	jsonMarshalerToType     = reflect.TypeFor[jsonv2.MarshalerTo]()
	jsonUnmarshalerFromType = reflect.TypeFor[jsonv2.UnmarshalerFrom]()
)

// unmarshalTypeErrorWithReason returns e with its Err set to reason, which
// its message then ends with.
func unmarshalTypeErrorWithReason(e *UnmarshalTypeError, reason string) error {
	return unmarshalTypeErrorWithErr(e, errors.New(reason))
}

// unmarshalTypeErrorWithErr returns e with its Err set to err, which its
// message then ends with, and which it unwraps to.
func unmarshalTypeErrorWithErr(e *UnmarshalTypeError, err error) error {
	e.Err = err
	return e
}
