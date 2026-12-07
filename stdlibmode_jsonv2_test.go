//go:build goexperiment.jsonv2

package jsoncolor

// stdlibJSONv2 reports whether encoding/json is backed by json/v2, as in
// Go 1.27's default build. With GOEXPERIMENT=nojsonv2 it is the older
// implementation, which some tests' expectations differ from (#98).
const stdlibJSONv2 = true
