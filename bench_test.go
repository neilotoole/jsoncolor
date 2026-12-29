package jsoncolor_test

import (
	"bytes"
	stdj "encoding/json"
	"fmt"
	"io"
	"io/ioutil"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neilotoole/jsoncolor"
	"github.com/neilotoole/jsoncolor/colors"
	nwidgerj "github.com/nwidger/jsoncolor"
	segmentj "github.com/segmentio/encoding/json"
)

func BenchmarkEncode(b *testing.B) {
	recs := makeRecords(b, 10000)

	benchmarks := []struct {
		name   string
		indent bool
		color  bool
		fn     newEncoderFunc
	}{
		{name: "stdlib_NoIndent", fn: newEncStdlib},
		{name: "stdlib_Indent", fn: newEncStdlib, indent: true},
		{name: "segmentj_NoIndent", fn: newEncSegmentj},
		{name: "segmentj_Indent", fn: newEncSegmentj, indent: true},
		{name: "neilotoole_NoIndent_NoColor", fn: newEncNeilotoole},
		{name: "neilotoole_Indent_NoColor", fn: newEncNeilotoole, indent: true},
		{name: "neilotoole_NoIndent_Color", fn: newEncNeilotoole, color: true},
		{name: "neilotoole_Indent_Color", fn: newEncNeilotoole, indent: true, color: true},
		{name: "nwidger_NoIndent_NoColor", fn: newEncNwidger},
		{name: "nwidger_Indent_NoColor", fn: newEncNwidger, indent: true},
		{name: "nwidger_NoIndent_Color", fn: newEncNwidger, color: true},
		{name: "nwidger_Indent_Color", fn: newEncNwidger, indent: true, color: true},
	}

	for _, bm := range benchmarks {
		bm := bm
		b.Run(bm.name, func(b *testing.B) {
			b.ReportAllocs()

			b.ResetTimer()

			for n := 0; n < b.N; n++ {
				w := &bytes.Buffer{}
				enc := bm.fn(w, bm.indent, bm.color)

				for i := range recs {
					err := enc.Encode(recs[i])
					if err != nil {
						b.Error(err)
					}
				}
			}
		})
	}
}

func makeRecords(tb testing.TB, n int) [][]interface{} {
	recs := make([][]interface{}, 0, n)

	// add a bunch of data from a file, just to make the recs bigger
	data, err := ioutil.ReadFile("testdata/sakila_actor.json")
	if err != nil {
		tb.Fatal(err)
	}

	f := new(interface{})
	if err = stdj.Unmarshal(data, f); err != nil {
		tb.Fatal(err)
	}

	type someStruct struct {
		i int64
		a string
		f interface{} // x holds JSON loaded from file
	}

	for i := 0; i < n; i++ {
		rec := []interface{}{
			int(1),
			int64(2),
			float32(2.71),
			float64(3.14),
			"hello world",
			someStruct{i: 8, a: "goodbye world", f: f},
			map[string]interface{}{"a": 9, "b": "ca va"},
			true,
			false,
			time.Unix(1631659220, 0),
			time.Millisecond * 1631659220,
		}
		recs = append(recs, rec)
	}

	return recs
}

type newEncoderFunc func(w io.Writer, indent, color bool) encoder

var (
	_ newEncoderFunc = newEncStdlib
	_ newEncoderFunc = newEncSegmentj
	_ newEncoderFunc = newEncNeilotoole
	_ newEncoderFunc = newEncNwidger
)

type encoder interface {
	SetEscapeHTML(on bool)
	SetIndent(prefix, indent string)
	Encode(v interface{}) error
}

func newEncStdlib(w io.Writer, indent, color bool) encoder {
	enc := stdj.NewEncoder(w)
	if indent {
		enc.SetIndent("", "  ")
	}
	enc.SetEscapeHTML(true)
	return enc
}

func newEncSegmentj(w io.Writer, indent, color bool) encoder {
	enc := segmentj.NewEncoder(w)
	if indent {
		enc.SetIndent("", "  ")
	}
	enc.SetEscapeHTML(true)
	return enc
}

func newEncNeilotoole(w io.Writer, indent, color bool) encoder {
	enc := jsoncolor.NewEncoder(w)
	if indent {
		enc.SetIndent("", "  ")
	}
	enc.SetEscapeHTML(true)

	if color {
		clrs := jsoncolor.DefaultPalette()
		enc.SetPalette(clrs)
	}

	return enc
}

func newEncNwidger(w io.Writer, indent, color bool) encoder {
	if !color {
		enc := nwidgerj.NewEncoder(w)
		enc.SetEscapeHTML(false)
		if indent {
			enc.SetIndent("", "  ")
		}
		return enc
	}

	// It's color
	f := nwidgerj.NewFormatter()
	f.SpaceColor = nwidgerj.DefaultSpaceColor
	f.CommaColor = nwidgerj.DefaultCommaColor
	f.ColonColor = nwidgerj.DefaultColonColor
	f.ObjectColor = nwidgerj.DefaultObjectColor
	f.ArrayColor = nwidgerj.DefaultArrayColor
	f.FieldQuoteColor = nwidgerj.DefaultFieldQuoteColor
	f.FieldColor = nwidgerj.DefaultFieldColor
	f.StringQuoteColor = nwidgerj.DefaultStringQuoteColor
	f.StringColor = nwidgerj.DefaultStringColor
	f.TrueColor = nwidgerj.DefaultTrueColor
	f.FalseColor = nwidgerj.DefaultFalseColor
	f.NumberColor = nwidgerj.DefaultNumberColor
	f.NullColor = nwidgerj.DefaultNullColor

	enc := nwidgerj.NewEncoderWithFormatter(w, f)
	enc.SetEscapeHTML(false)

	if indent {
		enc.SetIndent("", "  ")
	}

	return enc
}

// embedPtrInner is embedded by pointer in embedPtrOuter. Its fields are
// promoted through the pointer, so each one pays the promotion overhead on
// every encode; the type has enough of them that that overhead dominates.
type embedPtrInner struct {
	F0 int
	F1 int
	F2 int
	F3 int
	F4 int
	F5 int
	F6 int
	F7 int
}

type embedPtrOuter struct {
	A int
	*embedPtrInner
	C int
}

// embedPtrFlat has the same fields as embedPtrOuter, declared directly. It is
// the control: the struct encoder's per-field checks run on every field, so
// a change to those checks shows up here even without an embedded pointer.
type embedPtrFlat struct {
	A  int
	F0 int
	F1 int
	F2 int
	F3 int
	F4 int
	F5 int
	F6 int
	F7 int
	C  int
}

// BenchmarkEncode_EmbeddedPointer measures the struct encoder on fields
// promoted through an embedded struct pointer, with the pointer set and nil,
// against a flat struct with the same fields. See issue #70.
func BenchmarkEncode_EmbeddedPointer(b *testing.B) {
	values := []struct {
		name string
		v    interface{}
	}{
		{name: "nonnil", v: embedPtrOuter{A: 1, embedPtrInner: &embedPtrInner{1, 2, 3, 4, 5, 6, 7, 8}, C: 2}},
		{name: "nil", v: embedPtrOuter{A: 1, C: 2}},
		{name: "flat", v: embedPtrFlat{1, 1, 2, 3, 4, 5, 6, 7, 8, 2}},
	}

	palettes := []struct {
		name string
		clrs *jsoncolor.Palette
	}{
		{name: "nocolor", clrs: nil},
		{name: "color", clrs: jsoncolor.DefaultPalette()},
	}

	for _, pal := range palettes {
		for _, val := range values {
			b.Run(pal.name+"/"+val.name, func(b *testing.B) {
				buf := &bytes.Buffer{}
				enc := jsoncolor.NewEncoder(buf)
				enc.SetPalette(pal.clrs)
				b.ReportAllocs()
				b.ResetTimer()
				for n := 0; n < b.N; n++ {
					buf.Reset()
					if err := enc.Encode(val.v); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

// BenchmarkMarshalIndent measures MarshalIndent on the decoded
// sakila_actor.json document and on a slice of synthetic records. Its
// purpose is the before/after comparison for #77, where MarshalIndent
// moved from a post-hoc re-indent to the inline Indenter.
func BenchmarkMarshalIndent(b *testing.B) {
	data, err := ioutil.ReadFile("testdata/sakila_actor.json")
	if err != nil {
		b.Fatal(err)
	}
	var doc interface{}
	if err = stdj.Unmarshal(data, &doc); err != nil {
		b.Fatal(err)
	}
	recs := makeRecords(b, 1000)

	inputs := []struct {
		name string
		v    interface{}
	}{
		{name: "sakila_actor", v: doc},
		{name: "records_1000", v: recs},
	}

	for _, in := range inputs {
		b.Run(in.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, err := jsoncolor.MarshalIndent(in.v, "", "  "); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// ubmJSON, ubmText, ubmKey and ubmByte decode through their unmarshaling
// methods, which do only enough to keep the call.
type (
	ubmJSON struct{ N int }
	ubmText struct{ N int }
	ubmKey  string
	ubmByte byte
)

func (u *ubmJSON) UnmarshalJSON(b []byte) error { u.N = len(b); return nil }
func (u *ubmText) UnmarshalText(b []byte) error { u.N = len(b); return nil }
func (k *ubmKey) UnmarshalText(b []byte) error  { *k = ubmKey(b); return nil }
func (ubmByte) UnmarshalJSON([]byte) error      { return nil }

// BenchmarkUnmarshalMethods measures values decoded through UnmarshalJSON
// and UnmarshalText: 100 slice elements or map keys each.
func BenchmarkUnmarshalMethods(b *testing.B) {
	var nums, strs, members []string
	for i := range 100 {
		nums = append(nums, strconv.Itoa(i))
		strs = append(strs, `"s`+strconv.Itoa(i)+`"`)
		members = append(members, `"k`+strconv.Itoa(i)+`":`+strconv.Itoa(i))
	}
	numArray := []byte("[" + strings.Join(nums, ",") + "]")
	strArray := []byte("[" + strings.Join(strs, ",") + "]")
	object := []byte("{" + strings.Join(members, ",") + "}")

	run := func(name string, in []byte, newV func() any) {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if err := jsoncolor.Unmarshal(in, newV()); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
	var j []ubmJSON
	run("json-elems", numArray, func() any { return &j })
	var t []ubmText
	run("text-elems", strArray, func() any { return &t })
	var by []ubmByte
	run("byte-value-json-elems", numArray, func() any { return &by })
	run("text-keys", object, func() any { m := map[ubmKey]int{}; return &m })
}

// cmpStruct is the struct shape for BenchmarkCmp: a mix of the common leaf
// types with one omitempty field.
type cmpStruct struct {
	ID       int64
	Name     string
	Email    string
	Active   bool
	Score    float64
	Count    int
	Tags     []string
	Created  time.Time
	Nickname string `json:",omitempty"`
}

// cmpShapes returns the values BenchmarkCmp encodes, one per shape: a
// decoded JSON document, integer and float slices, a slice of structs, rows
// of mixed interface values, string-keyed maps, and string slices that need
// no escaping, need escaping, are non-ASCII, or are very short.
func cmpShapes(tb testing.TB) []struct {
	name string
	v    interface{}
} {
	data, err := os.ReadFile("testdata/sakila_actor.json")
	if err != nil {
		tb.Fatal(err)
	}
	var sakila interface{}
	if err = stdj.Unmarshal(data, &sakila); err != nil {
		tb.Fatal(err)
	}

	ints := make([]int64, 1000)
	floats := make([]float64, 1000)
	for i := range ints {
		ints[i] = int64(i*7919-350000) * int64(i%13+1)
		floats[i] = float64(i)*3.14159/7 - 100
	}
	structs := make([]cmpStruct, 100)
	for i := range structs {
		structs[i] = cmpStruct{
			ID: int64(i), Name: "Alice Example", Email: "alice@example.com", Active: i%2 == 0,
			Score: float64(i) / 3, Count: i * 11, Tags: []string{"a", "bb", "ccc"}, Created: time.Unix(1631659220+int64(i), 0).UTC(),
		}
	}
	rows := make([][]interface{}, 100)
	for i := range rows {
		rows[i] = []interface{}{int64(i), "hello world", 3.14, true, nil, time.Unix(1631659220, 0).UTC(), "goodbye world"}
	}
	mapSS := map[string]string{}
	mapSI := map[string]interface{}{}
	for i := 0; i < 50; i++ {
		k := "key" + strings.Repeat("x", i%5) + string(rune('a'+i%26))
		mapSS[k] = "value " + k
		mapSI[k] = i
	}
	strs := make([]string, 200)
	for i := range strs {
		strs[i] = "The quick brown fox jumps over the lazy dog"
	}
	escs := make([]string, 200)
	for i := range escs {
		escs[i] = "She said \"hi\"\n\tand <left>"
	}
	unis := make([]string, 200)
	for i := range unis {
		unis[i] = "naïve café — 日本語テキスト"
	}
	shorts := make([]string, 500)
	for i := range shorts {
		shorts[i] = "abc"
	}

	return []struct {
		name string
		v    interface{}
	}{
		{"sakila", sakila},
		{"ints", ints},
		{"floats", floats},
		{"structs", structs},
		{"rows", rows},
		{"mapSS", mapSS},
		{"mapSI", mapSI},
		{"strs", strs},
		{"strs_esc", escs},
		{"strs_uni", unis},
		{"strs_short", shorts},
	}
}

// BenchmarkCmp encodes one value of each shape with the segmentio/encoding
// upstream, with jsoncolor and no colors, with jsoncolor and an empty
// palette (the colorized walk with nothing to color), and with jsoncolor and
// DefaultPalette. Reading the cells for one shape together separates the
// cost of the walk from the cost of the color bytes, and the upstream cell
// shows how far the fork has drifted. Each call appends into a reused
// buffer, so the numbers exclude output allocation.
func BenchmarkCmp(b *testing.B) {
	shapes := cmpShapes(b)
	clrs := jsoncolor.DefaultPalette()
	for _, sh := range shapes {
		b.Run(sh.name+"/segmentj", func(b *testing.B) {
			var buf []byte
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				var err error
				if buf, err = segmentj.Append(buf[:0], sh.v, segmentj.EscapeHTML); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(sh.name+"/jc_plain", func(b *testing.B) {
			var buf []byte
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				var err error
				if buf, err = jsoncolor.Append(buf[:0], sh.v, jsoncolor.EscapeHTML, nil, nil); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(sh.name+"/jc_empty", func(b *testing.B) {
			var buf []byte
			empty := &jsoncolor.Palette{}
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				var err error
				if buf, err = jsoncolor.Append(buf[:0], sh.v, jsoncolor.EscapeHTML, empty, nil); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(sh.name+"/jc_color", func(b *testing.B) {
			var buf []byte
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				var err error
				if buf, err = jsoncolor.Append(buf[:0], sh.v, jsoncolor.EscapeHTML, clrs, nil); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkEncodePunc encodes with a palette that colors punctuation, which
// the default one doesn't: a list of numbers, which is mostly punctuation,
// records, and a value so small that the setup for each call shows.
func BenchmarkEncodePunc(b *testing.B) {
	type record struct {
		ID   int      `json:"id"`
		Name string   `json:"name"`
		OK   bool     `json:"ok"`
		Tags []string `json:"tags"`
	}
	records := make([]record, 20)
	for i := range records {
		records[i] = record{ID: i, Name: "some name", OK: i%2 == 0, Tags: []string{"a", "b"}}
	}
	clrs := jsoncolor.DefaultPalette()
	clrs.Punc = colors.SGR(1)

	for _, bm := range []struct {
		name string
		v    any
	}{
		{"numbers", make([]int, 200)},
		{"records", records},
		{"small", []int{1}},
	} {
		for _, indent := range []string{"", "  "} {
			b.Run(fmt.Sprintf("%s/indent=%t", bm.name, indent != ""), func(b *testing.B) {
				enc := jsoncolor.NewEncoder(io.Discard)
				enc.SetPalette(clrs)
				enc.SetIndent("", indent)
				b.ReportAllocs()
				for b.Loop() {
					if err := enc.Encode(bm.v); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
