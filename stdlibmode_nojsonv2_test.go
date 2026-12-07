//go:build !goexperiment.jsonv2

package jsoncolor

// stdlibJSONv2 reports whether encoding/json is backed by json/v2; see
// stdlibmode_jsonv2_test.go.
const stdlibJSONv2 = false
