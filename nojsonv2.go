//go:build !goexperiment.jsonv2

package jsoncolor

import "reflect"

// Without the jsonv2 experiment there are no MarshalJSONTo or
// UnmarshalJSONFrom methods to recognize; see jsonv2.go. A nil type is
// skipped wherever these are consulted.
var (
	jsonMarshalerToType     reflect.Type
	jsonUnmarshalerFromType reflect.Type
)
