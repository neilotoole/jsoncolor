package json_test

import (
	"bytes"
	stdjson "encoding/json"
	"encoding/json/jsontext"
	stdjson2 "encoding/json/v2"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	jsoncolor2 "github.com/neilotoole/jsoncolor/v2"
)

// TestDifferentialStructs compares Marshal and MarshalWrite with stdlib for
// random struct types: fields of many types, some with methods, some
// interfaces or pointers, empty or not, with random options, nested,
// embedded, and with embedded fallbacks; under random options and caller
// marshalers. The type colors must not change what stdlib writes or
// reports.
func TestDifferentialStructs(t *testing.T) {
	g := &generator{r: rand.New(rand.NewPCG(345, 998))}
	palette := jsoncolor2.DefaultPalette()
	n := 3000
	if testing.Short() {
		n = 300
	}
	for i := range n {
		v := g.value(0)
		for k := range 6 {
			opts := []jsoncolor2.Options{jsoncolor2.Deterministic(true)}
			switch k {
			case 0:
			case 1:
				opts = append(opts, stdjson.DefaultOptionsV1())
			case 2:
				opts = append(opts, enableFormatTags{}, jsoncolor2.OmitZeroStructFields(true))
			default:
				for range 3 {
					opts = append(opts, differentialOptions[g.r.IntN(len(differentialOptions))])
				}
			}
			in := v.Interface()
			if k%2 == 1 {
				in = v.Addr().Interface()
			}
			want, wantErr := stdjson2.Marshal(in, opts...)
			got, gotErr := jsoncolor2.Marshal(in, append(opts, palette)...)
			if !reflect.DeepEqual(gotErr, wantErr) && (gotErr != nil && hasTaggedEmptyBytes(v) ||
				wantErr != nil && hasFloatOrBoolAnyKey(v)) {
				continue // The known differences of design section 3.
			}
			if !reflect.DeepEqual(gotErr, wantErr) {
				t.Fatalf("case %d.%d: %s\nerror = %v\nstdlib error = %v", i, k, v.Type(), gotErr, wantErr)
			}
			if wantErr != nil {
				continue
			}
			if stripped := ansi.ReplaceAll(got, nil); !bytes.Equal(stripped, want) {
				t.Fatalf("case %d.%d: %s\nMarshal = %s\n stdlib = %s", i, k, v.Type(), stripped, want)
			}
			var buf bytes.Buffer
			if err := jsoncolor2.MarshalWrite(&buf, in, append(opts, palette)...); err != nil || !bytes.Equal(buf.Bytes(), got) {
				t.Fatalf("case %d.%d: MarshalWrite = %q, %v, Marshal = %q", i, k, buf.Bytes(), err, got)
			}
		}
	}
}

// The types below have methods of the kinds that change how stdlib treats
// a value: text and JSON methods, decode methods only, and methods that
// decline, encode a nested value, or recover from a failure.

type genText string

func (v genText) MarshalText() ([]byte, error) { return []byte(v), nil }

type genDecode string

func (*genDecode) UnmarshalText([]byte) error { return nil }

type genDeclines string

func (v genDeclines) MarshalJSONTo(enc *jsontext.Encoder) error {
	if v == "" {
		return errors.ErrUnsupported
	}
	return enc.WriteToken(jsontext.String(string(v)))
}

type genQuoted struct {
	V int `json:",string"`
}

type genNests int

func (v genNests) MarshalJSONTo(enc *jsontext.Encoder) error {
	if v == 0 {
		return errors.ErrUnsupported
	}
	return stdjson2.MarshalEncode(enc, genQuoted{int(v)})
}

type genRecovers int

func (v genRecovers) MarshalJSONTo(enc *jsontext.Encoder) error {
	if err := stdjson2.MarshalEncode(enc, make(chan int)); err != nil {
		return stdjson2.MarshalEncode(enc, genQuoted{int(v)})
	}
	return nil
}

func genPtr[T any](v T) *T { return &v }

var genSamples = []any{
	0, 1, 1.9, false, true, "", "a", []byte(nil), []byte("abc"), [0]byte{}, [1]byte{1}, []int{}, []int{1},
	time.Time{}, stdjson.Number("0"), "a/b", genText(""), genText("1"), genDecode(""), genDecode("z"),
	genDeclines(""), genDeclines("ok"), genNests(1), genNests(0), genRecovers(1), genQuoted{3},
	map[string]int{}, map[string]string{"x": "x"}, genPtr(1), genPtr(false), genPtr(""), genPtr(genText("y")),
	jsontext.Value(`{"x":1}`), new(*int), new(*genText), new(any), []any{genText("one"), genQuoted{1}},
	int8(1), int64(5), uintptr(1), time.Duration(5), namedBytes("nb"),
	map[any]string{"k": "v"}, map[any]string{1: "v"}, map[any]string{1.5: "v"}, map[any]string{true: "v"},
	map[any]any{"k": map[any]int{2.5: 1}},
}

var genNames = []string{"x", "Y", "y", "X", "x", "q", "a~b/c", "", "u\u2028", "x<", "a b", "F0", "a/b", "~", "A"}

var genFormats = []string{"invalid", "hex", "base64", "base64url", "emitnull", "array", "'2006'", "nonfinite", "emitempty"}

var differentialOptions = []jsoncolor2.Options{
	nil, stdjson.DefaultOptionsV1(), stdjson.StringifyWithLegacySemantics(true),
	stdjson.OmitEmptyWithLegacySemantics(true), stdjson.ReportErrorsWithLegacySemantics(true),
	stdjson.CallMethodsWithLegacySemantics(true), stdjson.FormatBytesWithLegacySemantics(true),
	jsoncolor2.StringifyNumbers(true), jsoncolor2.OmitZeroStructFields(true), enableFormatTags{},
	jsoncolor2.FormatNilMapAsNull(true), jsoncolor2.FormatNilSliceAsNull(true),
	jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true), jsontext.WithIndent("  "),
	jsontext.WithIndentPrefix("\t"), jsontext.EscapeForHTML(true), jsontext.SpaceAfterColon(true),
	jsoncolor2.WithMarshalers(jsoncolor2.MarshalToFunc(func(enc *jsontext.Encoder, v *int) error {
		if *v == 0 {
			return enc.WriteToken(jsontext.String("0"))
		}
		return errors.ErrUnsupported
	})),
	jsoncolor2.WithMarshalers(jsoncolor2.MarshalToFunc(func(enc *jsontext.Encoder, _ genText) error {
		return enc.WriteToken(jsontext.String("custom"))
	})),
	jsoncolor2.WithMarshalers(jsoncolor2.MarshalToFunc(func(enc *jsontext.Encoder, _ *bool) error {
		return stdjson2.MarshalEncode(enc, genQuoted{5})
	})),
	jsoncolor2.WithMarshalers(jsoncolor2.MarshalToFunc(func(enc *jsontext.Encoder, v string) error {
		if v == "" {
			return enc.WriteToken(jsontext.String("nonempty"))
		}
		return errors.ErrUnsupported
	})),
}

type generator struct{ r *rand.Rand }

func (g *generator) chance(n int) bool { return g.r.IntN(n) == 0 }

func (g *generator) sample() reflect.Value {
	return reflect.ValueOf(genSamples[g.r.IntN(len(genSamples))])
}

// value returns a value of a new struct type.
func (g *generator) value(depth int) reflect.Value {
	var fields []reflect.StructField
	var values []reflect.Value
	var fallback bool
	for i := range 1 + g.r.IntN(5) {
		name := genNames[g.r.IntN(len(genNames))]
		tag := name
		for _, opt := range []string{",omitempty", ",omitzero", ",string", ",case:ignore"} {
			if g.chance(2 + 2*len(opt)/10) {
				tag += opt
			}
		}
		if g.chance(6) {
			tag += ",format:" + genFormats[g.r.IntN(len(genFormats))]
		}
		v := g.sample()
		switch {
		case depth < 2 && g.chance(5):
			v = g.value(depth + 1)
			if g.chance(2) {
				tag = ",embed"
			}
		case !fallback && g.chance(5):
			fallback = true
			tag = ",embed"
			key := genNames[g.r.IntN(5)]
			v = reflect.ValueOf([]any{
				map[string]string{key: ""}, map[string]any{key: g.sample().Interface()},
				map[string]genText{key: "1"}, map[string]int{key: 1}, jsontext.Value(`{"x":"1","y":"a"}`),
			}[g.r.IntN(5)])
		case g.chance(5):
			// An interface, nil or holding a value that implements it.
			types := []reflect.Type{reflect.TypeFor[any](), reflect.TypeFor[interface{ MarshalText() ([]byte, error) }](), reflect.TypeFor[jsoncolor2.MarshalerTo]()}
			iface := reflect.New(types[g.r.IntN(len(types))]).Elem()
			if x := g.sample(); g.chance(2) && x.Type().Implements(iface.Type()) {
				iface.Set(x)
			}
			v = iface
		case g.chance(4):
			v = reflect.Zero(v.Type())
		}
		if g.chance(5) {
			p := reflect.New(v.Type())
			p.Elem().Set(v)
			v = p
		}
		if tag != ",embed" && g.chance(5) {
			a := reflect.New(reflect.TypeFor[any]()).Elem()
			a.Set(v)
			v = a
		}
		fields = append(fields, reflect.StructField{Name: fmt.Sprintf("F%d", i), Type: v.Type(), Tag: reflect.StructTag("json:" + strconv.Quote(tag))})
		values = append(values, v)
	}
	res := reflect.New(reflect.StructOf(fields)).Elem()
	for i, v := range values {
		res.Field(i).Set(v)
	}
	return res
}

// hasTaggedEmptyBytes reports whether v holds an empty []byte in an
// omitempty field with the string or format option. Stdlib omits it, but
// jsoncolor/v2 marshals it, which fails as it does when it isn't empty.
func hasTaggedEmptyBytes(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		return !v.IsNil() && hasTaggedEmptyBytes(v.Elem())
	case reflect.Map:
		for it := v.MapRange(); it.Next(); {
			if hasTaggedEmptyBytes(it.Value()) {
				return true
			}
		}
	case reflect.Slice, reflect.Array:
		if v.Type() == reflect.TypeFor[[]byte]() {
			return false
		}
		for i := range v.Len() {
			if hasTaggedEmptyBytes(v.Index(i)) {
				return true
			}
		}
	case reflect.Struct:
		for i := range v.NumField() {
			f, tag := v.Field(i), v.Type().Field(i).Tag.Get("json")
			if f.Type() == reflect.TypeFor[[]byte]() && f.Len() == 0 && strings.Contains(tag, ",omitempty") &&
				(strings.Contains(tag, ",string") || strings.Contains(tag, ",format:")) {
				return true
			}
			if v.Type().Field(i).IsExported() && hasTaggedEmptyBytes(f) {
				return true
			}
		}
	}
	return false
}

// hasFloatOrBoolAnyKey reports whether v holds a map with interface keys
// and a float64 or bool key. Stdlib rejects one, but not under jsoncolor/v2,
// whose functions for float64 and bool turn off stdlib's fast path for
// interface values, which is stricter than its usual one.
func hasFloatOrBoolAnyKey(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		return !v.IsNil() && hasFloatOrBoolAnyKey(v.Elem())
	case reflect.Map:
		for it := v.MapRange(); it.Next(); {
			if v.Type().Key().Kind() == reflect.Interface {
				switch it.Key().Elem().Kind() {
				case reflect.Float64, reflect.Bool:
					return true
				}
			}
			if hasFloatOrBoolAnyKey(it.Value()) {
				return true
			}
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			if hasFloatOrBoolAnyKey(v.Index(i)) {
				return true
			}
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if hasFloatOrBoolAnyKey(v.Field(i)) {
				return true
			}
		}
	}
	return false
}
