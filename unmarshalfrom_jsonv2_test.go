//go:build goexperiment.jsonv2

package jsoncolor_test

import (
	"bytes"
	stdjson "encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unsafe"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// Types with UnmarshalJSONFrom for TestUnmarshal_UnmarshalJSONFromMatchesStdlib.
type (
	// ufValue stores the value it reads, prefixed by "F:".
	ufValue struct{ S string }
	// ufErr fails without reading.
	ufErr struct{ S string }
	// ufUnsupported declines, without reading, so its UnmarshalJSON is used.
	ufUnsupported struct{ S string }
	// ufUnsupportedPlain declines, without reading, so it decodes as a
	// struct.
	ufUnsupportedPlain struct{ A int }
	// ufAll has every unmarshaling method: UnmarshalJSONFrom is used.
	ufAll struct{ S string }
	// ufAny decodes the value into an any, through json/v2, with the
	// options it is called with.
	ufAny struct{ V any }
	// ufNone reads nothing, which json/v2 reports.
	ufNone struct{ S string }
	// ufInt is an integer type with UnmarshalJSONFrom.
	ufInt int
	// ufByte is a byte type with UnmarshalJSONFrom.
	ufByte byte
	// ufDeclineInt declines, without reading, so it decodes as an int.
	ufDeclineInt int
	// ufOpts records options it is called with, and reads the value.
	ufOpts struct{ Stringify, RejectUnknown bool }
	// ufMutate reads a token, and then declines, which json/v2 reports.
	ufMutate struct{ S string }
	// ufPartial reads only the first token of the value.
	ufPartial struct{ S string }
	// ufEOF returns io.EOF, without reading.
	ufEOF struct{ S string }
	// ufStrictV2 decodes the value with json/v2's own error reporting and
	// rejecting unknown members.
	ufStrictV2 struct{ A int }
	// ufNilDest decodes the value into nil, with json/v2's own error
	// reporting.
	ufNilDest struct{ S string }
	// ufOuter has ufValue's method, promoted from its embedded field.
	ufOuter struct {
		ufValue
		B int
	}
)

func (u *ufValue) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	v, err := dec.ReadValue()
	if err != nil {
		return err
	}
	u.S = "F:" + string(v)
	return nil
}

func (u *ufErr) UnmarshalJSONFrom(*jsontext.Decoder) error { return errors.New("ufErr: refused") }

func (u *ufUnsupported) UnmarshalJSONFrom(*jsontext.Decoder) error { return errors.ErrUnsupported }

func (u *ufUnsupported) UnmarshalJSON(b []byte) error {
	u.S = "J:" + string(b)
	return nil
}

func (u *ufUnsupportedPlain) UnmarshalJSONFrom(*jsontext.Decoder) error {
	return errors.ErrUnsupported
}

func (u *ufAll) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	v, err := dec.ReadValue()
	if err != nil {
		return err
	}
	u.S = "F:" + string(v)
	return nil
}

func (u *ufAll) UnmarshalJSON(b []byte) error {
	u.S = "J:" + string(b)
	return nil
}

func (u *ufAll) UnmarshalText(b []byte) error {
	u.S = "T:" + string(b)
	return nil
}

func (u *ufAny) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	return jsonv2.UnmarshalDecode(dec, &u.V)
}

func (u *ufNone) UnmarshalJSONFrom(*jsontext.Decoder) error { return nil }

func (u *ufDeclineInt) UnmarshalJSONFrom(*jsontext.Decoder) error { return errors.ErrUnsupported }

func (u *ufOpts) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	u.Stringify, _ = jsonv2.GetOption(dec.Options(), jsonv2.StringifyNumbers)
	u.RejectUnknown, _ = jsonv2.GetOption(dec.Options(), jsonv2.RejectUnknownMembers)
	return dec.SkipValue()
}

func (u *ufMutate) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if _, err := dec.ReadToken(); err != nil {
		return err
	}
	return errors.ErrUnsupported
}

func (u *ufEOF) UnmarshalJSONFrom(*jsontext.Decoder) error { return io.EOF }

func (u *ufStrictV2) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	var v struct{ A int }
	err := jsonv2.UnmarshalDecode(dec, &v, jsonv2.RejectUnknownMembers(true), stdjson.ReportErrorsWithLegacySemantics(false))
	u.A = v.A
	return err
}

func (u *ufNilDest) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	return jsonv2.UnmarshalDecode(dec, nil, stdjson.ReportErrorsWithLegacySemantics(false))
}

func (u *ufPartial) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	tok, err := dec.ReadToken()
	u.S = tok.String()
	return err
}

func (u *ufInt) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	v, err := dec.ReadValue()
	if err != nil {
		return err
	}
	*u = ufInt(len(v))
	return nil
}

func (u *ufByte) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	v, err := dec.ReadValue()
	if err != nil {
		return err
	}
	*u = ufByte('a' + len(v))
	return nil
}

// unmarshalFromInputs are the JSON values decoded into each destination.
var unmarshalFromInputs = []string{
	`"x"`, `"YWJj"`, `1`, `-2.5`, `true`, `null`, `{}`, `{"A":1,"S":"s"}`, `[]`, `[1,"a"]`,
	` "padded" `, `{"A":{"B":[1,2,{"C":null}]}}`, `12345678901234567890`,
}

// TestUnmarshal_UnmarshalJSONFromMatchesStdlib decodes each of
// unmarshalFromInputs, alone and as a field, element or map value, into
// types with UnmarshalJSONFrom, and requires what encoding/json gives: the
// same value and the same error, by type and message.
func TestUnmarshal_UnmarshalJSONFromMatchesStdlib(t *testing.T) {
	ip := func(v ufValue) *ufValue { return &v }
	dests := []struct {
		name string
		mk   func() any
		wrap func(in string) string // the document holding the input
	}{
		{"value", func() any { return &ufValue{S: "orig"} }, nil},
		{"pointer", func() any { var p *ufValue; return &p }, nil},
		{"pointer-set", func() any { return func() any { p := ip(ufValue{S: "orig"}); return &p }() }, nil},
		{"err", func() any { return &ufErr{} }, nil},
		{"unsupported", func() any { return &ufUnsupported{} }, nil},
		{"unsupported-plain", func() any { return &ufUnsupportedPlain{A: 7} }, nil},
		{"all", func() any { return &ufAll{} }, nil},
		{"any", func() any { return &ufAny{} }, nil},
		{"none", func() any { return &ufNone{} }, nil},
		{"int", func() any { var n ufInt; return &n }, nil},
		{"outer", func() any { return &ufOuter{B: 3} }, nil},
		{"field", func() any {
			return &struct {
				A int
				X ufValue
			}{}
		}, func(in string) string { return `{"A":1,"X":` + in + `}` }},
		{"field-pointer", func() any {
			return &struct{ X *ufValue }{}
		}, func(in string) string { return `{"X":` + in + `}` }},
		{"field-err", func() any {
			return &struct{ X ufErr }{}
		}, func(in string) string { return `{"X":` + in + `}` }},
		{"field-unsupported-plain", func() any {
			return &struct{ X ufUnsupportedPlain }{}
		}, func(in string) string { return `{"X":` + in + `}` }},
		{"field-string-option", func() any {
			return &struct {
				X ufInt `json:",string"`
			}{}
		}, func(in string) string { return `{"X":` + in + `}` }},
		{"slice", func() any { return &[]ufValue{} }, func(in string) string { return `[` + in + `,` + in + `]` }},
		{"array", func() any { return &[2]ufValue{} }, func(in string) string { return `[` + in + `]` }},
		{"map-value", func() any { return &map[string]ufValue{} }, func(in string) string { return `{"k":` + in + `}` }},
		{"map-key", func() any { return &map[ufInt]int{} }, func(in string) string {
			if strings.HasPrefix(strings.TrimSpace(in), `"`) {
				return `{` + in + `:1}`
			}
			return `{"` + strings.TrimSpace(in) + `":1}`
		}},
		{"opts", func() any { return &ufOpts{} }, nil},
		{"field-opts", func() any {
			return &struct{ X ufOpts }{}
		}, func(in string) string { return `{"X":` + in + `}` }},
		{"field-opts-string-option", func() any {
			return &struct {
				X ufOpts `json:",string"`
			}{}
		}, func(in string) string { return `{"X":` + in + `}` }},
		{"field-decline-string-option", func() any {
			return &struct {
				X ufDeclineInt `json:",string"`
			}{X: 7}
		}, func(in string) string { return `{"X":` + in + `}` }},
		{"field-decline-string-option-pointer", func() any {
			n := ufDeclineInt(7)
			return &struct {
				X *ufDeclineInt `json:",string"`
			}{X: &n}
		}, func(in string) string { return `{"X":` + in + `}` }},
		{"mutate", func() any { return &ufMutate{} }, nil},
		{"eof", func() any { return &ufEOF{} }, nil},
		{"field-eof", func() any {
			return &struct{ X ufEOF }{}
		}, func(in string) string { return `{"X":` + in + `}` }},
		{"strict-v2", func() any { return &ufStrictV2{} }, nil},
		{"nil-dest", func() any { return &ufNilDest{} }, nil},
		{"partial", func() any { return &ufPartial{} }, nil},
		{"embeds-number", func() any { return &struct{ stdjson.Number }{} }, nil},
		{"field-number-string-option", func() any {
			return &struct {
				N stdjson.Number `json:",string"`
			}{}
		}, func(in string) string { return `{"N":` + in + `}` }},
		{"any-holding-pointer", func() any { var x any = &ufValue{}; return &x }, nil},
		{"bytes-of-method-byte", func() any { return &[]ufByte{} }, nil},
	}
	// The inputs used, where not all are. Into a slice or a struct, a value
	// of another kind gives an *UnmarshalTypeError whose Value differs from
	// encoding/json's, for every slice and struct type (#90); a struct
	// whose method declines is decoded as a struct. As a map key, an input
	// with a string inside isn't valid JSON.
	objectOrNull := func(in string) bool { return in == `{}` || in == `{"A":1,"S":"s"}` || in == `null` }
	only := map[string]func(in string) bool{
		"bytes-of-method-byte":    func(in string) bool { return strings.IndexAny(in[:1], `["n`) == 0 },
		"unsupported-plain":       objectOrNull,
		"field-unsupported-plain": objectOrNull,
		"map-key":                 func(in string) bool { return !strings.Contains(strings.Trim(in, ` "`), `"`) },
	}
	for _, dst := range dests {
		for _, in := range unmarshalFromInputs {
			if f := only[dst.name]; f != nil && !f(in) {
				continue
			}
			doc := in
			if dst.wrap != nil {
				doc = dst.wrap(in)
			}
			t.Run(dst.name+"/"+in, func(t *testing.T) {
				want, got := dst.mk(), dst.mk()
				wantErr := stdjson.Unmarshal([]byte(doc), want)
				gotErr := jsoncolor.Unmarshal([]byte(doc), got)
				require.Equal(t, showDeep(reflect.ValueOf(want).Elem()), showDeep(reflect.ValueOf(got).Elem()), "value; doc %s", doc)
				requireSameUnmarshalFromError(t, wantErr, gotErr)
			})
		}
	}
}

// TestDecoder_UnmarshalJSONFromOptions checks that a Decoder's UseNumber
// and DisallowUnknownFields reach what UnmarshalJSONFrom decodes, as in
// encoding/json.
func TestDecoder_UnmarshalJSONFromOptions(t *testing.T) {
	const doc = `{"V":{"N":1.5,"M":{"X":1}}}`
	for _, useNumber := range []bool{false, true} {
		std := stdjson.NewDecoder(bytes.NewReader([]byte(doc)))
		jc := jsoncolor.NewDecoder(bytes.NewReader([]byte(doc)))
		if useNumber {
			std.UseNumber()
			jc.UseNumber()
		}
		var want, got struct{ V ufAny }
		require.NoError(t, std.Decode(&want))
		require.NoError(t, jc.Decode(&got))
		require.Equal(t, fmt.Sprintf("%#v", want), fmt.Sprintf("%#v", got), "UseNumber %v", useNumber)
	}

	type inner struct{ A int }
	type wrapped struct{ X ufStrict }
	_ = inner{}
	for _, in := range []string{`{"X":{"A":1}}`, `{"X":{"A":1,"B":2}}`} {
		std := stdjson.NewDecoder(bytes.NewReader([]byte(in)))
		jc := jsoncolor.NewDecoder(bytes.NewReader([]byte(in)))
		std.DisallowUnknownFields()
		jc.DisallowUnknownFields()
		var want, got wrapped
		wantErr := std.Decode(&want)
		gotErr := jc.Decode(&got)
		require.Equal(t, want, got, in)
		require.Equal(t, fmt.Sprint(wantErr), fmt.Sprint(gotErr), in)
	}
}

// ufStrict decodes the value into a struct through json/v2, with the
// options it is called with.
type ufStrict struct{ A int }

func (u *ufStrict) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	var v struct{ A int }
	if err := jsonv2.UnmarshalDecode(dec, &v); err != nil {
		return err
	}
	u.A = v.A
	return nil
}

// showDeep formats v, following pointers and interfaces, so that values
// that hold equal pointers compare equal.
func showDeep(v reflect.Value) string {
	switch v.Kind() { //nolint:exhaustive // the rest are formatted as they are
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return "nil"
		}
		if v.Kind() == reflect.Interface {
			return "(" + v.Elem().Type().String() + ")" + showDeep(v.Elem())
		}
		return "&" + showDeep(v.Elem())
	case reflect.Struct:
		parts := make([]string, v.NumField())
		for i := range parts {
			parts[i] = v.Type().Field(i).Name + ":" + showDeep(v.Field(i))
		}
		return v.Type().String() + "{" + strings.Join(parts, " ") + "}"
	case reflect.Slice, reflect.Array:
		if v.Kind() == reflect.Slice && v.IsNil() {
			return "nil"
		}
		parts := make([]string, v.Len())
		for i := range parts {
			parts[i] = showDeep(v.Index(i))
		}
		return "[" + strings.Join(parts, " ") + "]"
	case reflect.Map:
		if v.IsNil() {
			return "nil"
		}
		var parts []string
		for it := v.MapRange(); it.Next(); {
			parts = append(parts, showDeep(it.Key())+":"+showDeep(it.Value()))
		}
		slices.Sort(parts)
		return "map[" + strings.Join(parts, " ") + "]"
	}
	return fmt.Sprintf("%#v", v)
}

// requireSameUnmarshalFromError requires got to be the error want is: of
// the same type, and for an *UnmarshalTypeError with the same Value, Type
// and Err, or otherwise with the same message. As in
// TestUnmarshal_MapKeyMatchesStdlib, an *UnmarshalTypeError's Field and
// Struct, which jsoncolor names differently, aren't compared.
func requireSameUnmarshalFromError(t *testing.T, want, got error) {
	t.Helper()
	if want == nil {
		require.NoError(t, got)
		return
	}
	require.Error(t, got, "encoding/json: %v", want)
	require.IsType(t, want, got, "encoding/json: %v; jsoncolor: %v", want, got)
	var wantTE, gotTE *stdjson.UnmarshalTypeError
	if !errors.As(want, &wantTE) {
		require.Equal(t, want.Error(), got.Error())
		return
	}
	require.ErrorAs(t, got, &gotTE)
	require.Equal(t, wantTE.Value, gotTE.Value, "Value")
	require.Equal(t, wantTE.Type, gotTE.Type, "Type")
	require.Equal(t, fmt.Sprint(wantTE.Err), fmt.Sprint(gotTE.Err), "Err")
}

// ufPlain and ufDecline are the same struct, but ufDecline's
// UnmarshalJSONFrom declines.
type (
	ufPlain struct {
		A string
		B jsoncolor.RawMessage
		N jsoncolor.Number
	}
	ufDecline ufPlain
)

func (u *ufDecline) UnmarshalJSONFrom(*jsontext.Decoder) error { return errors.ErrUnsupported }

// TestParse_UnmarshalJSONFromDeclines checks that a value whose
// UnmarshalJSONFrom declines is decoded as it would be without the method,
// with Parse's flags, which encoding/json doesn't have: the same value,
// sharing the input's memory where it would, the same error, and the same
// rest of the input.
func TestParse_UnmarshalJSONFromDeclines(t *testing.T) {
	docs := []string{
		`{"a":"x","b":[1],"n":2} `, `{"A":"x","B":[1],"N":2}`, `{"A":"x\ty"}`,
		`null`, `1`, `[]`, `{"A":1}`,
	}
	flags := []jsoncolor.ParseFlags{
		0, jsoncolor.DontMatchCaseInsensitiveStructFields, jsoncolor.ZeroCopy,
		jsoncolor.ZeroCopy | jsoncolor.DontMatchCaseInsensitiveStructFields, jsoncolor.DisallowUnknownFields,
	}
	for _, doc := range docs {
		for _, f := range flags {
			in := []byte(doc)
			var plain ufPlain
			var decl ufDecline
			plainRest, plainErr := jsoncolor.Parse(in, &plain, f)
			declRest, declErr := jsoncolor.Parse(in, &decl, f)
			require.Equal(t, plain, ufPlain(decl), "%s %v", doc, f)
			require.Equal(t, fmt.Sprint(plainErr), strings.ReplaceAll(fmt.Sprint(declErr), "ufDecline", "ufPlain"), "%s %v", doc, f)
			require.Equal(t, string(plainRest), string(declRest), "%s %v", doc, f)
			require.Equal(t, sharesMemory(in, []byte(plain.A)), sharesMemory(in, []byte(decl.A)), "A: %s %v", doc, f)
			require.Equal(t, sharesMemory(in, plain.B), sharesMemory(in, decl.B), "B: %s %v", doc, f)
			require.Equal(t, sharesMemory(in, []byte(plain.N)), sharesMemory(in, []byte(decl.N)), "N: %s %v", doc, f)
		}
	}
}

// sharesMemory reports whether b, if not empty, is within in.
func sharesMemory(in, b []byte) bool {
	if len(b) == 0 {
		return false
	}
	start := uintptr(unsafe.Pointer(unsafe.SliceData(in)))
	p := uintptr(unsafe.Pointer(unsafe.SliceData(b)))
	return p >= start && p < start+uintptr(len(in))
}

// TestDecoder_UnmarshalJSONFromEOF checks that io.EOF from UnmarshalJSONFrom
// is an error about the value, not the end of the stream, as in
// encoding/json: the next value is still decoded, and only then does the
// stream end.
func TestDecoder_UnmarshalJSONFromEOF(t *testing.T) {
	const in = `{} 42`
	std := stdjson.NewDecoder(strings.NewReader(in))
	jc := jsoncolor.NewDecoder(strings.NewReader(in))

	var wantV, gotV ufEOF
	wantErr, gotErr := std.Decode(&wantV), jc.Decode(&gotV)
	require.IsType(t, wantErr, gotErr)
	require.Equal(t, wantErr.Error(), gotErr.Error())
	require.NotErrorIs(t, gotErr, io.EOF)

	var wantN, gotN int
	require.NoError(t, std.Decode(&wantN))
	require.NoError(t, jc.Decode(&gotN))
	require.Equal(t, wantN, gotN)

	require.ErrorIs(t, std.Decode(&wantN), io.EOF)
	require.ErrorIs(t, jc.Decode(&gotN), io.EOF)
}

// TestUnmarshal_UnmarshalJSONFromEOFTrailing checks that input after the
// value is reported in preference to io.EOF from UnmarshalJSONFrom, as in
// encoding/json, with the error jsoncolor gives for input after any value.
func TestUnmarshal_UnmarshalJSONFromEOFTrailing(t *testing.T) {
	for _, doc := range []string{`{} xyz`, `{"X":{}} xyz`} {
		var plain map[string]any
		want := jsoncolor.Unmarshal([]byte(doc), &plain)
		require.ErrorContains(t, want, "invalid character 'x' after top-level value", doc)

		var top ufEOF
		var field struct{ X ufEOF }
		for _, dst := range []any{&top, &field} {
			got := jsoncolor.Unmarshal([]byte(doc), dst)
			require.IsType(t, want, got, doc)
			require.Equal(t, want.Error(), got.Error(), doc)
		}
	}
}

// ufCompact compacts the value it reads, which jsontext.Value.Compact
// does in place.
type ufCompact struct{}

func (*ufCompact) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	v, err := dec.ReadValue()
	if err != nil {
		return err
	}
	return v.Compact()
}

var errUFRejected = errors.New("rejected")

// ufEditText overwrites the bytes it is given, then fails.
type ufEditText struct{}

func (*ufEditText) UnmarshalText(b []byte) error {
	b[0] = '\n'
	return errUFRejected
}

// ufNestedText decodes its value with ufEditText's UnmarshalText.
type ufNestedText struct{}

func (*ufNestedText) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	return jsonv2.UnmarshalDecode(dec, new(ufEditText))
}

// TestUnmarshal_UnmarshalJSONFromEditsValue: a method that changes the
// memory of the value it reads, as jsontext.Value.Compact does, or a
// method it calls, gets the error encoding/json gives, and leaves
// jsoncolor's input as it was. jsoncolor checks the input's syntax after
// an error, so a method changing the input made that check fail.
func TestUnmarshal_UnmarshalJSONFromEditsValue(t *testing.T) {
	type compactField struct {
		A ufCompact
		B int
	}
	tests := []struct {
		name string
		doc  string
		new  func() any
	}{
		{"field", `{"A": { "a" : 1 }, "B": "x"}`, func() any { return new(compactField) }},
		{"element", `[{"A": { "a" : 1 }, "B": "x"}]`, func() any { return new([]compactField) }},
		// Over the 64 bytes held in the method's decoder.
		{"field-long", `{"A": { "a" : 1, "b" : "` + strings.Repeat("y", 80) + `" }, "B": "x"}`, func() any { return new(compactField) }},
		{"nested-text", `"x"`, func() any { return new(ufNestedText) }},
		{"nested-text-field", `{"X": "x", "Y": 1}`, func() any { return new(struct{ X ufNestedText }) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			want := stdjson.Unmarshal([]byte(tc.doc), tc.new())
			require.Error(t, want)

			in := []byte(tc.doc)
			got := jsoncolor.Unmarshal(in, tc.new())
			require.IsType(t, want, got)
			require.Equal(t, want.Error(), got.Error())
			require.Equal(t, tc.doc, string(in), "input changed")

			got = jsoncolor.NewDecoder(strings.NewReader(tc.doc)).Decode(tc.new())
			require.IsType(t, want, got)
			require.Equal(t, want.Error(), got.Error())
		})
	}
}

// ufDeclineEditText declines in UnmarshalJSONFrom, so that ufEditText's
// UnmarshalText decodes it.
type ufDeclineEditText struct{ ufEditText }

func (*ufDeclineEditText) UnmarshalJSONFrom(*jsontext.Decoder) error {
	return errors.ErrUnsupported
}

// TestUnmarshal_UnmarshalJSONFromDeclinedEdits: when an UnmarshalJSONFrom
// method declines, the UnmarshalText decoding falls back to gets a copy of
// its bytes, which the document decoder reads (#139), so changing them
// doesn't change the input, and jsoncolor returns the method's error, as
// encoding/json does, rather than a *SyntaxError about the changed bytes
// (#152).
func TestUnmarshal_UnmarshalJSONFromDeclinedEdits(t *testing.T) {
	const doc = `"x"`
	want := stdjson.Unmarshal([]byte(doc), new(ufDeclineEditText))
	require.ErrorIs(t, want, errUFRejected)

	in := []byte(doc)
	got := jsoncolor.Unmarshal(in, new(ufDeclineEditText))
	require.True(t, got == error(errUFRejected), "got %T: %v", got, got) //nolint:errorlint // the same error
	require.Equal(t, doc, string(in), "input changed")
}
