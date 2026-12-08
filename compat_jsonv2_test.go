//go:build goexperiment.jsonv2

package jsoncolor_test

// Go 1.27's encoding/json runs json/v2 with the options that keep the old
// encoding/json behavior (DefaultOptionsV1), each of which encoding/json's
// package documentation lists under "Migrating to v2". These tests pin
// jsoncolor to encoding/json for the behaviors those options cover that it
// already matches, so that a change in a later Go release fails here (#91).

import (
	"bytes"
	stdjson "encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

type (
	v1cPair struct{ A, B int }
	v1cByte byte
	v1cInt  int

	// v1cMethodByte is a byte type with MarshalJSON: a slice of it is a
	// JSON array whose elements call the method, not base64.
	v1cMethodByte byte

	// v1cValueJSONByte and v1cValueTextByte are byte types with a
	// value-receiver UnmarshalJSON or UnmarshalText (#119).
	v1cValueJSONByte byte
	v1cValueTextByte byte

	// v1cBothByte has a value-receiver UnmarshalText and a
	// pointer-receiver UnmarshalJSON, which takes precedence (#119).
	v1cBothByte byte

	// v1cUnmarshalByte is a byte type with UnmarshalJSON: a slice of it
	// still decodes from base64.
	v1cUnmarshalByte byte

	// v1cText has a pointer-receiver UnmarshalText.
	v1cText struct{ S string }

	// v1cJSON has a pointer-receiver UnmarshalJSON.
	v1cJSON struct{ S string }

	// v1cAny is a named empty interface.
	v1cAny any

	// v1cNumTag and v1cNumPtrTag have a Number with the string option.
	v1cNumTag struct {
		N stdjson.Number `json:",string"`
	}
	v1cNumPtrTag struct {
		N *stdjson.Number `json:",string"`
	}

	v1cString struct {
		S  string         `json:",string"`
		I  int            `json:",string"`
		F  float64        `json:",string"`
		B  bool           `json:",string"`
		P  *int           `json:",string"`
		U  uint8          `json:",string"`
		PS *string        `json:",string"`
		N  stdjson.Number `json:",string"`
	}

	// v1cTimeString has a time.Time field with the string option, which
	// legacy semantics ignore for it.
	v1cTimeString struct {
		T time.Time `json:",string"`
	}

	// v1cRawJSON has a MarshalJSON that returns it as it is.
	v1cRawJSON string

	// v1cRawEmbed has a RawMessage catch-all field.
	v1cRawEmbed struct {
		A int
		R stdjson.RawMessage `json:",embed"`
	}

	// v1cTimePtr is a defined pointer to a time.Time, which has no methods.
	v1cTimePtr *time.Time
)

func (r v1cRawJSON) MarshalJSON() ([]byte, error)    { return []byte(r), nil }
func (b v1cMethodByte) MarshalJSON() ([]byte, error) { return fmt.Appendf(nil, `"m%d"`, b), nil }
func (u *v1cText) UnmarshalText(b []byte) error      { u.S = "text:" + string(b); return nil }
func (u *v1cJSON) UnmarshalJSON(b []byte) error      { u.S = "json:" + string(b); return nil }
func (v1cValueJSONByte) UnmarshalJSON([]byte) error  { return nil }
func (v1cValueTextByte) UnmarshalText([]byte) error  { return nil }
func (v1cBothByte) UnmarshalText([]byte) error       { return errors.New("UnmarshalText called") }
func (u *v1cBothByte) UnmarshalJSON(b []byte) error  { *u = v1cBothByte(len(b)); return nil }

func (u *v1cUnmarshalByte) UnmarshalJSON(b []byte) error {
	*u = v1cUnmarshalByte(len(b))
	return nil
}

// TestUnmarshal_LegacyOptionsMatchStdlib decodes into fresh copies of a
// value, possibly non-zero, with encoding/json and jsoncolor, and requires
// the same value and error.
func TestUnmarshal_LegacyOptionsMatchStdlib(t *testing.T) {
	intp := func(i int) *int { return &i }
	for _, tc := range []struct {
		name string
		in   string
		mk   func() any // returns a pointer to the destination
	}{
		// MergeWithLegacySemantics: null leaves a bool, number, string,
		// array or struct as it is, and zeros the rest.
		{"null/int", `null`, func() any { x := 5; return &x }},
		{"null/string", `null`, func() any { x := "s"; return &x }},
		{"null/bool", `null`, func() any { x := true; return &x }},
		{"null/array", `null`, func() any { x := [2]int{1, 2}; return &x }},
		{"null/struct", `null`, func() any { x := v1cPair{1, 2}; return &x }},
		{"null/slice", `null`, func() any { x := []int{1}; return &x }},
		{"null/map", `null`, func() any { x := map[string]int{"a": 1}; return &x }},
		{"null/pointer", `null`, func() any { x := intp(3); return &x }},
		{"null/any", `null`, func() any { var x any = 5; return &x }},
		{"null/any-pointer", `null`, func() any { var x any = intp(3); return &x }},
		{"null/time", `null`, func() any { x := time.Unix(5, 0).UTC(); return &x }},
		{"null/text-unmarshaler", `null`, func() any { x := v1cText{"orig"}; return &x }},
		{"null/text-unmarshaler-field", `{"U":null}`, func() any { x := struct{ U v1cText }{v1cText{"orig"}}; return &x }},
		{"null/json-unmarshaler-pointer", `null`, func() any { x := &v1cJSON{"orig"}; return &x }},
		// MergeWithLegacySemantics: a value other than null merges into
		// slice elements (even past the length), struct fields, pointers,
		// and an interface's non-nil pointer, but replaces a map value.
		{"merge/slice-past-len", `[{"A":9}]`, func() any { x := []v1cPair{{1, 2}, {3, 4}}[:0]; return &x }},
		{"merge/slice", `[{"A":9}]`, func() any { x := []v1cPair{{1, 2}, {3, 4}}; return &x }},
		{"merge/slice-shorter", `[7]`, func() any { x := []int{1, 2, 3}; return &x }},
		{"merge/nil-slice-empty", `[]`, func() any { var x []int; return &x }},
		{"merge/map-value", `{"a":{"B":2}}`, func() any { x := map[string]v1cPair{"a": {1, 0}}; return &x }},
		{"merge/map-pointer-value", `{"a":{"B":2}}`, func() any { x := map[string]*v1cPair{"a": {1, 0}}; return &x }},
		{"merge/map", `{"b":2}`, func() any { x := map[string]int{"a": 1}; return &x }},
		{"merge/pointer", `{"B":2}`, func() any { x := &v1cPair{1, 0}; return &x }},
		{"merge/any-struct", `{"B":2}`, func() any { var x any = v1cPair{1, 0}; return &x }},
		{"merge/any-pointer", `{"B":2}`, func() any { var x any = &v1cPair{1, 0}; return &x }},
		{"merge/any-pointer-number", `7`, func() any { var x any = intp(3); return &x }},
		{"merge/any-map", `{"b":2}`, func() any { var x any = map[string]any{"a": 1}; return &x }},
		{"merge/any-pointer-pointer", `5`, func() any { y := intp(3); var x any = &y; return &x }},
		// UnmarshalArrayFromAnyLength: extra elements are skipped, and the
		// rest of the array past a shorter one's elements is zeroed (#107).
		{"array/longer", `[1,2,3,4]`, func() any { var x [2]int; return &x }},
		{"array/shorter", `[1]`, func() any { x := [3]int{7, 8, 9}; return &x }},
		{"array/shorter-struct", `[{"A":9}]`, func() any { x := [2]v1cPair{{1, 2}, {3, 4}}; return &x }},
		{"array/empty", `[]`, func() any { x := [3]int{7, 8, 9}; return &x }},
		{"array/shorter-pointer", `[null]`, func() any { x := [2]*int{intp(1), intp(2)}; return &x }},
		{"array/shorter-field", `{"A":[1]}`, func() any { x := struct{ A [2]int }{[2]int{7, 8}}; return &x }},
		// An empty JSON array makes a new empty slice (#107).
		{"slice/empty", `[]`, func() any { x := []int{1, 2, 3}; return &x }},
		// null calls a pointer-receiver UnmarshalJSON on an addressable
		// value that isn't a pointer (#107).
		{"null/json-unmarshaler", `null`, func() any { x := v1cJSON{"orig"}; return &x }},
		{"null/json-unmarshaler-field", `{"U":null}`, func() any { x := struct{ U v1cJSON }{v1cJSON{"orig"}}; return &x }},
		{"null/json-unmarshaler-elem", `[null]`, func() any { x := []v1cJSON{{"orig"}}; return &x }},
		{"null/json-unmarshaler-array-elem", `[null]`, func() any { x := [1]v1cJSON{{"orig"}}; return &x }},
		{"null/json-unmarshaler-map-value", `{"a":null}`, func() any { x := map[string]v1cJSON{"a": {"orig"}}; return &x }},
		{"null/json-unmarshaler-pointer-field", `{"U":null}`, func() any { x := struct{ U *v1cJSON }{&v1cJSON{"orig"}}; return &x }},
		// An interface holding a nil pointer decodes as if it were nil
		// (#107).
		{"any/nil-pointer-object", `{"B":2}`, func() any { var x any = (*v1cPair)(nil); return &x }},
		{"any/nil-pointer-array", `[1]`, func() any { var x any = (*[]int)(nil); return &x }},
		{"any/nil-pointer-number", `1`, func() any { var x any = (*int)(nil); return &x }},
		{"any/nil-pointer-null", `null`, func() any { var x any = (*int)(nil); return &x }},
		// So does a named empty interface, and one holding a value that
		// isn't a pointer is replaced (#107).
		{"any/named-nil-pointer-object", `{"B":2}`, func() any { var x v1cAny = (*v1cPair)(nil); return &x }},
		{"any/named-nil-pointer-field", `{"P":[1]}`, func() any { x := struct{ P v1cAny }{(*v1cPair)(nil)}; return &x }},
		{"any/named-value-object", `{"B":2}`, func() any { var x v1cAny = 5; return &x }},
		{"any/named-pointer-object", `{"B":2}`, func() any { var x v1cAny = &v1cPair{1, 1}; return &x }},
		{"any/named-pointer-null", `null`, func() any { var x v1cAny = &v1cPair{1, 1}; return &x }},
		{"any/named-pointer-pointer-null", `null`, func() any { p := &v1cPair{1, 1}; var x v1cAny = &p; return &x }},
		// A JSON string holding a number decodes into a Number (#107).
		{"number/quoted", `"1.5"`, func() any { var x stdjson.Number; return &x }},
		{"number/quoted-field", `{"N":"-2e3"}`, func() any { var x struct{ N stdjson.Number }; return &x }},
		{"number/quoted-invalid", `"abc"`, func() any { var x stdjson.Number; return &x }},
		{"number/quoted-empty", `""`, func() any { var x stdjson.Number; return &x }},
		{"number/quoted-spaces", `" 1"`, func() any { var x stdjson.Number; return &x }},
		// With the string option, a Number is still one JSON string
		// holding a number, not quoted again (#107).
		{"number/string-tag", `{"N":"12"}`, func() any { var x v1cNumTag; return &x }},
		{"number/string-tag-null", `{"N":null}`, func() any { x := v1cNumTag{"9"}; return &x }},
		{"number/string-tag-pointer", `{"N":"12"}`, func() any { var x v1cNumPtrTag; return &x }},
		{"number/string-tag-pointer-null", `{"N":null}`, func() any { n := stdjson.Number("9"); x := v1cNumPtrTag{&n}; return &x }},
		// FormatBytesWithLegacySemantics, FormatByteArrayAsArray and
		// ParseBytesWithLooseRFC4648.
		{"bytes/base64", `"AQI="`, func() any { var x []byte; return &x }},
		{"bytes/base64-crlf", `"AQ\r\nI="`, func() any { var x []byte; return &x }},
		{"bytes/array", `[1,2]`, func() any { var x []byte; return &x }},
		{"bytes/null", `null`, func() any { x := []byte{1}; return &x }},
		{"bytes/named-base64", `"AQI="`, func() any { var x []v1cByte; return &x }},
		{"bytes/named-array", `[1,2]`, func() any { var x []v1cByte; return &x }},
		{"bytes/byte-array", `[1,2]`, func() any { var x [2]byte; return &x }},
		// Bad base64 is an *UnmarshalTypeError wrapping the
		// base64.CorruptInputError (#90).
		{"bytes/bad-base64", `"0"`, func() any { var x []byte; return &x }},
		{"bytes/bad-base64-padding", `"AQ="`, func() any { var x []byte; return &x }},
		{"bytes/bad-base64-keeps-value", `"AQ==x"`, func() any { x := []byte{9}; return &x }},
		{"bytes/bad-base64-named", `"0"`, func() any { var x []v1cByte; return &x }},
		{"bytes/bad-base64-elem-unmarshaler", `"0"`, func() any { var x []v1cUnmarshalByte; return &x }},
		{"bytes/elem-unmarshaler-base64", `"AQI="`, func() any { var x []v1cUnmarshalByte; return &x }},
		{"bytes/elem-unmarshaler-array", `[1,null,"ab"]`, func() any { var x []v1cUnmarshalByte; return &x }},
		// A byte element type's value-receiver method is called for each
		// element, as is a pointer-receiver one, and UnmarshalJSON takes
		// precedence over UnmarshalText (#119).
		{"bytes/elem-value-json", `[1,null,"x"]`, func() any { var x []v1cValueJSONByte; return &x }},
		{"bytes/elem-value-json-base64", `"AQI="`, func() any { var x []v1cValueJSONByte; return &x }},
		{"bytes/elem-value-text", `["a","b"]`, func() any { var x []v1cValueTextByte; return &x }},
		{"bytes/elem-value-text-null", `["a",null]`, func() any { var x []v1cValueTextByte; return &x }},
		{"bytes/elem-value-json-array", `[1,2]`, func() any { var x [2]v1cValueJSONByte; return &x }},
		{"bytes/elem-both", `["a",1]`, func() any { var x []v1cBothByte; return &x }},
		// ParseTimeWithLooseRFC3339 and FormatDurationAsNano.
		{"time/rfc3339", `"2020-01-02T03:04:05Z"`, func() any { var x time.Time; return &x }},
		{"time/fraction", `"2020-01-02T03:04:05.000Z"`, func() any { var x time.Time; return &x }},
		{"time/long-fraction", `"2020-01-02T03:04:05.1234567891Z"`, func() any { var x time.Time; return &x }},
		{"time/minus-zero-offset", `"2020-01-02T03:04:05-00:00"`, func() any { var x time.Time; return &x }},
		{"time/offset", `"2020-01-02T03:04:05+23:59"`, func() any { var x time.Time; return &x }},
		{"time/year-zero", `"0000-01-01T00:00:00Z"`, func() any { var x time.Time; return &x }},
		{"time/one-digit-hour", `"2020-01-02T3:04:05Z"`, func() any { var x time.Time; return &x }},
		{"time/comma", `"2020-01-02T03:04:05,5Z"`, func() any { var x time.Time; return &x }},
		{"duration/number", `1500`, func() any { var x time.Duration; return &x }},
		{"duration/null", `null`, func() any { x := time.Duration(5); return &x }},
		// time.Time is parsed with UnmarshalText from the unescaped string,
		// and fails with *time.ParseError, keeping its value (#108).
		{"time/bad", `"bad"`, func() any { var x time.Time; return &x }},
		{"time/bad-keeps-value", `"bad"`, func() any { x := time.Unix(5, 0).UTC(); return &x }},
		{"time/empty", `""`, func() any { var x time.Time; return &x }},
		{"time/truncated", `"2020-01-02T03:04"`, func() any { var x time.Time; return &x }},
		{"time/lower-case", `"2020-01-02t03:04:05z"`, func() any { var x time.Time; return &x }},
		{"time/escaped", "\"\x5cu0032020-01-02T03:04:05\x5cu005a\"", func() any { var x time.Time; return &x }},
		{"time/escaped-bad", "\"\x5cu0032020-01-02T03:04:05\"", func() any { var x time.Time; return &x }},
		{"time/escaped-quote", `"2020-01-02T03:04:05Z\""`, func() any { var x time.Time; return &x }},
		{"time/invalid-utf8", "\"\xff\"", func() any { var x time.Time; return &x }},
		{"time/null-keeps-value", `null`, func() any { x := time.Unix(5, 0).UTC(); return &x }},
		{"time/field-bad", `{"T":"bad"}`, func() any { var x struct{ T time.Time }; return &x }},
		{"time/pointer-field-bad", `{"T":"bad"}`, func() any { var x struct{ T *time.Time }; return &x }},
		{"time/string-option", `{"T":"2020-01-02T03:04:05Z"}`, func() any { var x v1cTimeString; return &x }},
		{"time/string-option-quoted", `{"T":"\"2020-01-02T03:04:05Z\""}`, func() any { var x v1cTimeString; return &x }},
		{"time/map-key-bad", `{"bad":1}`, func() any { x := map[time.Time]int{}; return &x }},
		// AllowInvalidUTF8 and AllowDuplicateNames.
		{"utf8/string", "\"a\xffb\"", func() any { var x string; return &x }},
		{"utf8/any", "\"a\xffb\"", func() any { var x any; return &x }},
		{"utf8/name", "{\"\xff\":1}", func() any { var x map[string]int; return &x }},
		{"utf8/lone-surrogate", `"\ud800"`, func() any { var x string; return &x }},
		{"utf8/lone-surrogate-then-escape", `"\ud800\u0041"`, func() any { var x string; return &x }},
		{"utf8/low-surrogate", `"\udc00x"`, func() any { var x string; return &x }},
		{"duplicate/struct", `{"A":1,"A":2}`, func() any { var x v1cPair; return &x }},
		{"duplicate/map", `{"a":1,"a":2}`, func() any { var x map[string]int; return &x }},
		{"duplicate/any", `{"a":1,"a":2}`, func() any { var x any; return &x }},
		// StringifyWithLegacySemantics, where jsoncolor already matches.
		{"string/all", `{"S":"\"abc\"","I":"12","F":"1.5","B":"true","P":"3","U":"7","PS":"\"x\"","N":"5"}`, func() any { var x v1cString; return &x }},
		{"string/quoted-null", `{"I":"null"}`, func() any { var x v1cString; return &x }},
		{"string/quoted-null-pointer", `{"P":"null"}`, func() any { x := v1cString{P: intp(4)}; return &x }},
		{"string/null", `{"I":null}`, func() any { x := v1cString{I: 4}; return &x }},
		{"string/escaped", `{"S":"\"a\\u0041\""}`, func() any { var x v1cString; return &x }},
		// Methods and other kinds.
		{"method/json-number", `5`, func() any { var x v1cJSON; return &x }},
		{"method/text-string", `"s"`, func() any { var x v1cText; return &x }},
		{"method/text-map-value", `{"a":"s"}`, func() any { var x map[string]v1cText; return &x }},
		{"number/negative-zero", `-0`, func() any { var x float64; return &x }},
		{"number/negative-zero-any", `-0`, func() any { var x any; return &x }},
		{"number/negative-zero-float", `-0.0`, func() any { var x float64; return &x }},
		{"number/json-number", `1.50`, func() any { var x stdjson.Number; return &x }},
		{"map/int-keys", `{"1":1,"-2":2}`, func() any { var x map[int]int; return &x }},
		{"raw/spaces", ` {"a" : 1} `, func() any { var x stdjson.RawMessage; return &x }},
		{"raw/field-spaces", `{"R": {"a" : 1} }`, func() any { var x struct{ R stdjson.RawMessage }; return &x }},
		{"raw/field-escapes", "{\"R\":\"\\u0041\xff\"}", func() any { var x struct{ R stdjson.RawMessage }; return &x }},
		{"struct/unexported-field", `{"a":1,"A":2}`, func() any { var x struct{ a, A int }; return &x }},
		{"struct/embedded-non-struct", `{"v1cByte":3}`, func() any { var x struct{ v1cByte }; return &x }},
		{"struct/embedded-non-struct-pointer", `{"V1cInt":3}`, func() any { var x struct{ *V1cInt }; return &x }},
		{"interface/non-empty-null", `null`, func() any { var x io.Reader = strings.NewReader(""); return &x }},
		{"target/non-pointer", `1`, func() any { return 0 }},
		// The target is checked before the input's syntax (#90).
		{"target/nil-malformed", "\xad", func() any { return nil }},
		{"target/nil-empty", ``, func() any { return nil }},
		{"target/non-pointer-malformed", `{`, func() any { return 0 }},
		{"target/nil-pointer-malformed", `[1,]`, func() any { return (*int)(nil) }},
		{"target/non-pointer-trailing", `1 x`, func() any { return map[string]int{} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want, got := tc.mk(), tc.mk()
			wantErr := stdjson.Unmarshal([]byte(tc.in), want)
			gotErr := jsoncolor.Unmarshal([]byte(tc.in), got)
			requireSameError(t, wantErr, gotErr)
			require.Equal(t, want, got)
			// Equal compares floats with ==, for which -0 equals 0.
			require.Equal(t, floatBits(want), floatBits(got), "float bits")
		})
	}
}

// floatBits returns the bits of the float64 that p points to, directly or
// in an interface, or 0 if it points to something else.
func floatBits(p any) uint64 {
	switch v := p.(type) {
	case *float64:
		return math.Float64bits(*v)
	case *any:
		if f, ok := (*v).(float64); ok {
			return math.Float64bits(f)
		}
	}
	return 0
}

// TestUnmarshal_MergeKeepsPointersMatchesStdlib checks that jsoncolor
// decodes into an existing pointer where encoding/json does, rather than
// into an equal copy, and replaces one where encoding/json does.
func TestUnmarshal_MergeKeepsPointersMatchesStdlib(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   string
		// mk returns a pointer to the destination, and the pointer in it
		// that decoding may keep.
		mk func() (dst any, orig unsafe.Pointer)
		// ptr returns that pointer's current value.
		ptr func(dst any) unsafe.Pointer
	}{
		{
			"pointer", `{"B":2}`,
			func() (any, unsafe.Pointer) { x := &v1cPair{1, 0}; return &x, unsafe.Pointer(x) },
			func(dst any) unsafe.Pointer { return unsafe.Pointer(*dst.(**v1cPair)) },
		},
		{
			"pointer-null", `null`,
			func() (any, unsafe.Pointer) { x := &v1cPair{1, 0}; return &x, unsafe.Pointer(x) },
			func(dst any) unsafe.Pointer { return unsafe.Pointer(*dst.(**v1cPair)) },
		},
		{
			"struct-field", `{"P":{"B":2}}`,
			func() (any, unsafe.Pointer) {
				x := struct{ P *v1cPair }{&v1cPair{1, 0}}
				return &x, unsafe.Pointer(x.P)
			},
			func(dst any) unsafe.Pointer { return unsafe.Pointer(dst.(*struct{ P *v1cPair }).P) },
		},
		{
			"slice-element", `[{"B":2}]`,
			func() (any, unsafe.Pointer) { x := []*v1cPair{{1, 0}}; return &x, unsafe.Pointer(x[0]) },
			func(dst any) unsafe.Pointer { return unsafe.Pointer((*dst.(*[]*v1cPair))[0]) },
		},
		{
			"map-value", `{"a":{"B":2}}`,
			func() (any, unsafe.Pointer) {
				x := map[string]*v1cPair{"a": {1, 0}}
				return &x, unsafe.Pointer(x["a"])
			},
			func(dst any) unsafe.Pointer { return unsafe.Pointer((*dst.(*map[string]*v1cPair))["a"]) },
		},
		{
			"any-pointer", `{"B":2}`,
			func() (any, unsafe.Pointer) { p := &v1cPair{1, 0}; var x any = p; return &x, unsafe.Pointer(p) },
			func(dst any) unsafe.Pointer { p, _ := (*dst.(*any)).(*v1cPair); return unsafe.Pointer(p) },
		},
		{
			"any-pointer-number", `7`,
			func() (any, unsafe.Pointer) { p := new(int); var x any = p; return &x, unsafe.Pointer(p) },
			func(dst any) unsafe.Pointer { p, _ := (*dst.(*any)).(*int); return unsafe.Pointer(p) },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want, wantOrig := tc.mk()
			got, gotOrig := tc.mk()
			requireSameError(t, stdjson.Unmarshal([]byte(tc.in), want), jsoncolor.Unmarshal([]byte(tc.in), got))
			require.Equal(t, want, got)
			require.Equal(t, tc.ptr(want) == wantOrig, tc.ptr(got) == gotOrig, "pointer kept")
		})
	}
}

// V1cInt is exported so that a struct embedding a pointer to it can set it.
type V1cInt int

// TestMarshal_LegacyOptionsMatchStdlib encodes values with Marshal,
// MarshalIndent and an Encoder, with and without HTML escaping and
// indentation, and requires the same output and error as encoding/json.
func TestMarshal_LegacyOptionsMatchStdlib(t *testing.T) {
	empty := stdjson.Number("")
	outOfRange := time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
	inRange := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, tc := range []struct {
		name string
		v    any
	}{
		// FormatNilSliceAsNull and FormatNilMapAsNull.
		{"nil-slice", []int(nil)},
		{"nil-map", map[string]int(nil)},
		{"nil-map-element", []map[string]int{nil}},
		// FormatByteArrayAsArray and FormatBytesWithLegacySemantics.
		{"bytes", []byte{1, 2}},
		{"byte-array", [2]byte{1, 2}},
		{"named-bytes", []v1cByte{1, 2}},
		{"named-byte-array", [2]v1cByte{1, 2}},
		{"method-bytes", []v1cMethodByte{1, 2}},
		{"method-byte-array", [2]v1cMethodByte{1, 2}},
		// FormatDurationAsNano, and time.Time in range.
		{"duration", time.Second},
		{"time", time.Date(2020, 1, 2, 3, 4, 5, 6, time.UTC)},
		{"time-zone-seconds", time.Date(2020, 1, 1, 0, 0, 0, 0, time.FixedZone("x", 30))},
		{"time-zone-negative", time.Date(2020, 1, 2, 3, 4, 5, 0, time.FixedZone("", -90))},
		{"time-nil-pointer", struct{ T *time.Time }{}},
		{"time-map-key", map[time.Time]int{time.Unix(0, 0).UTC(): 1}},
		// A time.Time RFC 3339 can't represent fails, as with MarshalJSON
		// (#108).
		{"time-year-10000", time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)},
		{"time-year-minus-1", time.Date(-1, 12, 31, 0, 0, 0, 0, time.UTC)},
		{"time-year-9999", time.Date(9999, 12, 31, 23, 59, 59, 999999999, time.UTC)},
		{"time-zone-25h", time.Date(2020, 1, 1, 0, 0, 0, 0, time.FixedZone("", 25*3600))},
		{"time-zone-minus-24h", time.Date(2020, 1, 1, 0, 0, 0, 0, time.FixedZone("", -24*3600))},
		{"time-zone-100h", time.Date(2020, 1, 1, 0, 0, 0, 0, time.FixedZone("", 100*3600))},
		{"time-zone-23h59m", time.Date(2020, 1, 1, 0, 0, 0, 0, time.FixedZone("", 23*3600+59*60))},
		{"time-out-of-range-pointer", &outOfRange},
		{"time-out-of-range-field", struct{ T time.Time }{outOfRange}},
		{"time-out-of-range-any", []any{outOfRange}},
		{"time-out-of-range-map-key", map[time.Time]int{outOfRange: 1}},
		{"time-out-of-range-pointer-map-key", map[*time.Time]int{&outOfRange: 1}},
		{"time-nil-pointer-map-key", map[*time.Time]int{nil: 1}},
		{"time-defined-pointer-map-key", map[v1cTimePtr]int{v1cTimePtr(&inRange): 1}},
		{"time-defined-pointer-nil-map-key", map[v1cTimePtr]int{nil: 1}},
		{"time-defined-pointer-out-of-range-map-key", map[v1cTimePtr]int{v1cTimePtr(&outOfRange): 1}},
		{"time-out-of-range-any-map-key", map[any]int{outOfRange: 1}},
		{"time-out-of-range-embedded", struct{ time.Time }{outOfRange}},
		{"time-out-of-range-embedded-map-key", map[struct{ time.Time }]int{{outOfRange}: 1}},
		{"time-string-option", struct {
			T time.Time `json:",string"`
		}{}},
		{"time-omitempty", struct {
			T time.Time `json:",omitempty"`
		}{}},
		// Deterministic.
		{"map-int-keys", map[int]int{10: 1, 9: 2, -1: 3}},
		{"map-uintptr-keys", map[uintptr]int{1: 1}},
		// EscapeForHTML, EscapeForJS and AllowInvalidUTF8.
		{"string-escapes", "a\u2028b\u2029<>&"},
		{"invalid-utf8-key", map[string]int{"\xff": 1}},
		// StringifyWithLegacySemantics.
		{"string-option", struct {
			S string         `json:",string"`
			B bool           `json:",string"`
			F float64        `json:",string"`
			P *int           `json:",string"`
			A any            `json:",string"`
			M map[string]int `json:",string"`
		}{S: `a"b`, B: true, F: 1.5, A: 3}},
		{"number-string-option", struct {
			N stdjson.Number `json:",string"`
		}{"12"}},
		// Numbers and raw values.
		{"number-empty", empty},
		{"number-empty-pointer", &empty},
		{"number-empty-field", struct{ N stdjson.Number }{}},
		{"number-space", stdjson.Number(" 1")},
		{"raw-nil", stdjson.RawMessage(nil)},
		{"raw-empty", stdjson.RawMessage{}},
		{"raw-empty-field", struct{ R stdjson.RawMessage }{stdjson.RawMessage{}}},
		{"raw-nil-field", struct{ R stdjson.RawMessage }{}},
		{"raw-empty-omitempty", struct {
			R stdjson.RawMessage `json:",omitempty"`
		}{stdjson.RawMessage{}}},
		{"raw-nil-pointer", (*stdjson.RawMessage)(nil)},
		// U+2028 and U+2029 are escaped in a RawMessage and MarshalJSON's
		// output too, without HTML escaping; U+2027 and U+202A aren't.
		{"raw-line-terminators", stdjson.RawMessage("{\"k\u2029\": [\"a\u2028b\", 1, \"\u2028\"]}")},
		{"raw-line-terminators-html", stdjson.RawMessage("\"<\u2028&\u2029>\"")},
		{"raw-line-terminators-escaped", stdjson.RawMessage("\"\\u2028\"")},
		{"raw-line-terminator-neighbors", stdjson.RawMessage("\"\u2027\u202a\u20ac\"")},
		{"raw-line-terminators-field", struct{ R stdjson.RawMessage }{stdjson.RawMessage("\"\u2028\"")}},
		{"marshaler-line-terminators", v1cRawJSON("{\"k\u2028\":\"v\u2029\"}")},
		{"raw-embed-line-terminators", v1cRawEmbed{1, stdjson.RawMessage("{\"k\u2028\":\"v\u2029\"}")}},
		{"float32", float32(1e20)},
		{"float32-small", float32(1e-7)},
		{"float-large", 1e21},
		{"float-small", 1e-7},
		{"negative-zero", math.Copysign(0, -1)},
		// Unsupported values and structure.
		{"nan", math.NaN()},
		{"chan", make(chan int)},
		{"chan-field", struct{ C chan int }{}},
		{"func-nil", (func())(nil)},
		{"complex", complex(1, 2)},
		{"unexported-only", struct{ a int }{1}},
		{"pointer-pointer-nil", (**int)(nil)},
		{"any-nil", []any{nil}},
		{"embedded-non-struct", struct{ v1cByte }{3}},
		{"embedded-non-struct-pointer", struct{ *V1cInt }{new(V1cInt)}},
		{"embedded-non-struct-pointer-nil", struct{ *V1cInt }{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want, wantErr := stdjson.Marshal(tc.v)
			got, gotErr := jsoncolor.Marshal(tc.v)
			requireSameError(t, wantErr, gotErr)
			require.Equal(t, string(want), string(got), "Marshal")

			// Indent replaces a prefix or indent of other than spaces and
			// tabs with placeholders, so those are tested too.
			for _, ind := range [][2]string{{"", ""}, {"", "\t"}, {"> ", "-"}, {"\n", "x"}} {
				want, wantErr := stdjson.MarshalIndent(tc.v, ind[0], ind[1])
				got, gotErr := jsoncolor.MarshalIndent(tc.v, ind[0], ind[1])
				requireSameError(t, wantErr, gotErr)
				require.Equal(t, string(want), string(got), "MarshalIndent(%q, %q)", ind[0], ind[1])

				for _, html := range []bool{true, false} {
					var wantBuf, gotBuf bytes.Buffer
					wantEnc, gotEnc := stdjson.NewEncoder(&wantBuf), jsoncolor.NewEncoder(&gotBuf)
					wantEnc.SetEscapeHTML(html)
					gotEnc.SetEscapeHTML(html)
					wantEnc.SetIndent(ind[0], ind[1])
					gotEnc.SetIndent(ind[0], ind[1])
					requireSameError(t, wantEnc.Encode(tc.v), gotEnc.Encode(tc.v))
					require.Equal(t, wantBuf.String(), gotBuf.String(), "Encoder, html %v, indent %q, %q", html, ind[0], ind[1])
				}
			}
		})
	}
}

// streamDecoder is the part of a Decoder that the stream tests use.
type streamDecoder interface {
	Decode(v any) error
	InputOffset() int64
	Buffered() io.Reader
	DisallowUnknownFields()
	UseNumber()
}

// failingReader returns data one byte at a time, then err. If withLast,
// it returns the last byte together with err, as io.Reader allows, and
// io.EOF after that, so that a decoder that drops the error returned with
// the data doesn't see it again on its next read.
type failingReader struct {
	data     []byte
	err      error
	withLast bool
}

func (r *failingReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		if r.withLast {
			return 0, io.EOF
		}
		return 0, r.err
	}
	if len(p) == 0 {
		return 0, nil
	}
	n := copy(p, r.data[:1])
	r.data = r.data[n:]
	if r.withLast && len(r.data) == 0 {
		return n, r.err
	}
	return n, nil
}

// TestDecoder_StreamMatchesStdlib decodes a stream of values with a
// Decoder until io.EOF, or four times, and requires the same values,
// errors and input offsets as encoding/json.
func TestDecoder_StreamMatchesStdlib(t *testing.T) {
	type pair struct{ A int }
	newAny := func() any { return new(any) }
	for _, tc := range []struct {
		name    string
		in      string
		opt     func(streamDecoder)
		mk      func() any
		readErr error // if set, the input is read one byte at a time, then this error
		// withLast makes the reader return its last byte with readErr.
		withLast bool
	}{
		{name: "adjacent-objects", in: `{}{}`},
		{name: "adjacent-strings", in: `"a""b"`},
		{name: "array-number", in: `[]1`},
		{name: "adjacent-literals", in: `truefalse`},
		{name: "number", in: `12`},
		{name: "leading-zero", in: `01`},
		{name: "empty", in: ``},
		{name: "spaces", in: `   `},
		{name: "trailing-newlines", in: "1\n\n"},
		{name: "truncated-object", in: `{`},
		{name: "truncated-member", in: `{"a":`},
		{name: "truncated-array", in: `[1,2`},
		{name: "truncated-string", in: `"ab`},
		{name: "truncated-literal", in: `nul`},
		{name: "truncated-second", in: `{"a":1}{"b"`},
		{name: "minus", in: `-`},
		{name: "dot", in: `1.`},
		{name: "exponent", in: `1e`},
		{name: "invalid-utf8", in: "\"\xff\""},
		{name: "unknown-nested", in: `{"A":{"Z":1}}`, opt: streamDecoder.DisallowUnknownFields, mk: func() any { return new(struct{ A pair }) }},
		{name: "use-number", in: `{"a":1.50}`, opt: streamDecoder.UseNumber},
		{name: "read-error", in: `{"A":1`, mk: func() any { return new(pair) }, readErr: errors.New("boom")},
		{name: "read-unexpected-eof", in: `{"A":1`, mk: func() any { return new(pair) }, readErr: io.ErrUnexpectedEOF},
		{name: "read-eof-with-data", in: `{"A":1}`, mk: func() any { return new(pair) }, readErr: io.EOF, withLast: true},
		{name: "read-eof-with-number", in: `[]12`, readErr: io.EOF, withLast: true},
		{name: "read-error-with-data", in: `{"A":1}`, mk: func() any { return new(pair) }, readErr: errors.New("boom"), withLast: true},
		{name: "read-error-with-second", in: `{"A":1}{"A":2}`, mk: func() any { return new(pair) }, readErr: errors.New("boom"), withLast: true},
		{name: "read-unexpected-eof-with-data", in: `{"A":1`, mk: func() any { return new(pair) }, readErr: io.ErrUnexpectedEOF, withLast: true},
		// Go 1.27's Decoder, unlike the one before json/v2, drops an error
		// returned with the last bytes: these give io.ErrUnexpectedEOF and
		// a complete number, not the reader's error.
		{name: "read-error-with-truncated", in: `{"A":1`, mk: func() any { return new(pair) }, readErr: errors.New("boom"), withLast: true},
		{name: "read-error-with-number", in: `12`, readErr: errors.New("boom"), withLast: true},
		// InputOffset is the end of the last value, not counting the
		// whitespace after it (#109). One-byte reads (readErr io.EOF) mustn't
		// change that.
		{name: "offset/space-between", in: "1 2"},
		{name: "offset/space-between-one-byte", in: "1\t\n\r 2", readErr: io.EOF},
		{name: "offset/trailing-space", in: "1   "},
		{name: "offset/trailing-space-one-byte", in: "[1] [2]  ", readErr: io.EOF},
		{name: "offset/leading-space", in: "  1"},
		{name: "offset/objects", in: "{} {}"},
		{name: "offset/strings", in: `"a" "b"`},
		{name: "offset/literals", in: "true false"},
		{name: "offset/truncated", in: "1 {"},
		{name: "offset/truncated-array", in: "[1,2] ["},
		{name: "offset/truncated-second", in: `{"A":1} {"A"`, mk: func() any { return new(pair) }, readErr: errors.New("boom")},
		{name: "offset/unknown-field", in: `{"Z":1} {"A":1}`, opt: streamDecoder.DisallowUnknownFields, mk: func() any { return new(pair) }},
		{name: "offset/use-number", in: "1e400 1.0", opt: streamDecoder.UseNumber},
		{name: "offset/newline-at-buffer-end", in: `"` + strings.Repeat("a", decoderBufferSize-3) + "\"\n2"},
		{name: "offset/buffer-of-spaces", in: strings.Repeat(" ", decoderBufferSize) + "1"},
		{name: "offset/buffer-of-spaces-one-byte", in: strings.Repeat(" ", decoderBufferSize) + "1", readErr: io.EOF},
		// A number split by the end of the first buffer is one value.
		{name: "number-at-buffer-end", in: strings.Repeat(" ", decoderBufferSize-1) + "12 3"},
		{name: "number-at-buffer-end-last", in: strings.Repeat(" ", decoderBufferSize-2) + "-1.5"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mk := tc.mk
			if mk == nil {
				mk = newAny
			}
			reader := func() io.Reader {
				if tc.readErr != nil {
					return &failingReader{data: []byte(tc.in), err: tc.readErr, withLast: tc.withLast}
				}
				return strings.NewReader(tc.in)
			}
			wantDec, gotDec := streamDecoder(stdjson.NewDecoder(reader())), streamDecoder(jsoncolor.NewDecoder(reader()))
			if tc.opt != nil {
				tc.opt(wantDec)
				tc.opt(gotDec)
			}
			for i := range 4 {
				want, got := mk(), mk()
				wantErr, gotErr := wantDec.Decode(want), gotDec.Decode(got)
				requireSameError(t, wantErr, gotErr)
				// The type and message don't tell a sentinel error from a
				// copy, so check that each is the reader's own.
				for _, sentinel := range []error{io.EOF, io.ErrUnexpectedEOF, tc.readErr} {
					if sentinel != nil {
						require.Equal(t, errors.Is(wantErr, sentinel), errors.Is(gotErr, sentinel), "errors.Is(err, %v), value %d", sentinel, i)
					}
				}
				require.Equal(t, want, got, "value %d", i)
				require.Equal(t, wantDec.InputOffset(), gotDec.InputOffset(), "InputOffset after value %d", i)
				// How much input is buffered differs, but in both, Buffered
				// starts at InputOffset.
				for _, dec := range []streamDecoder{wantDec, gotDec} {
					buffered, err := io.ReadAll(dec.Buffered())
					require.NoError(t, err)
					require.True(t, strings.HasPrefix(tc.in[dec.InputOffset():], string(buffered)), "%T: Buffered doesn't start at InputOffset after value %d", dec, i)
				}
				if wantErr == io.EOF {
					break
				}
			}
		})
	}
}

// TestEncoder_WriteErrorMatchesStdlib checks that an Encoder returns a
// failed write's error from the call that failed, and from every later one
// without writing again, as encoding/json does (#109).
func TestEncoder_WriteErrorMatchesStdlib(t *testing.T) {
	wantW := &errWriter{err: errors.New("write failed")}
	gotW := &errWriter{err: wantW.err}
	wantEnc, gotEnc := stdjson.NewEncoder(wantW), jsoncolor.NewEncoder(gotW)
	for i := range 3 {
		wantErr, gotErr := wantEnc.Encode(i), gotEnc.Encode(i)
		require.ErrorIs(t, wantErr, wantW.err)
		require.ErrorIs(t, gotErr, gotW.err, "call %d", i)
		require.Equal(t, wantW.calls, gotW.calls, "writes after call %d", i)
	}
}

// TestValid_MatchesStdlib checks Valid against encoding/json.
func TestValid_MatchesStdlib(t *testing.T) {
	for _, in := range []string{
		``, ` `, `1`, `1 `, `1 2`, "\"\xff\"", `"\ud800"`, `{"a":1,"a":2}`, "\xef\xbb\xbf1", `[1,]`, `01`,
		`-0`, `1E+2`, "\"\x7f\"", "\"\x00\"", `{"a" : 1 }`, "\t\n\r1", "\v1", `1e1000000`, `"\u00"`,
	} {
		require.Equal(t, stdjson.Valid([]byte(in)), jsoncolor.Valid([]byte(in)), "%q", in)
	}
}
