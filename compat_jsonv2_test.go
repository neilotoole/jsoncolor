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

	// v1cText has a pointer-receiver UnmarshalText.
	v1cText struct{ S string }

	// v1cJSON has a pointer-receiver UnmarshalJSON.
	v1cJSON struct{ S string }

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
)

func (b v1cMethodByte) MarshalJSON() ([]byte, error) { return fmt.Appendf(nil, `"m%d"`, b), nil }
func (u *v1cText) UnmarshalText(b []byte) error      { u.S = "text:" + string(b); return nil }
func (u *v1cJSON) UnmarshalJSON(b []byte) error      { u.S = "json:" + string(b); return nil }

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
		// UnmarshalArrayFromAnyLength: extra elements are skipped.
		{"array/longer", `[1,2,3,4]`, func() any { var x [2]int; return &x }},
		// FormatBytesWithLegacySemantics, FormatByteArrayAsArray and
		// ParseBytesWithLooseRFC4648.
		{"bytes/base64", `"AQI="`, func() any { var x []byte; return &x }},
		{"bytes/base64-crlf", `"AQ\r\nI="`, func() any { var x []byte; return &x }},
		{"bytes/array", `[1,2]`, func() any { var x []byte; return &x }},
		{"bytes/null", `null`, func() any { x := []byte{1}; return &x }},
		{"bytes/named-base64", `"AQI="`, func() any { var x []v1cByte; return &x }},
		{"bytes/named-array", `[1,2]`, func() any { var x []v1cByte; return &x }},
		{"bytes/byte-array", `[1,2]`, func() any { var x [2]byte; return &x }},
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
	} {
		t.Run(tc.name, func(t *testing.T) {
			want, got := tc.mk(), tc.mk()
			wantErr := stdjson.Unmarshal([]byte(tc.in), want)
			gotErr := jsoncolor.Unmarshal([]byte(tc.in), got)
			requireSameError(t, wantErr, gotErr)
			require.Equal(t, want, got)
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
	DisallowUnknownFields()
	UseNumber()
}

// failingReader returns data one byte at a time, then err.
type failingReader struct {
	data []byte
	err  error
}

func (r *failingReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, r.err
	}
	p[0] = r.data[0]
	r.data = r.data[1:]
	return 1, nil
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
	} {
		t.Run(tc.name, func(t *testing.T) {
			mk := tc.mk
			if mk == nil {
				mk = newAny
			}
			reader := func() io.Reader {
				if tc.readErr != nil {
					return &failingReader{data: []byte(tc.in), err: tc.readErr}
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
				require.Equal(t, want, got, "value %d", i)
				require.Equal(t, wantDec.InputOffset(), gotDec.InputOffset(), "InputOffset after value %d", i)
				if wantErr == io.EOF {
					break
				}
			}
		})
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
