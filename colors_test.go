package jsoncolor_test

import (
	"bytes"
	"encoding"
	stdjson "encoding/json"
	"encoding/json/jsontext"
	stdjson2 "encoding/json/v2"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
	"github.com/neilotoole/jsoncolor/colors"
)

type (
	wrapText   struct{ s string }
	wrapAppend struct{ s string }
	wrapJSON   struct{ s string }
	wrapJSONTo struct{ s string }
	wrapNil    struct{}
)

func (w wrapText) MarshalText() ([]byte, error)          { return []byte(w.s), nil }
func (w wrapAppend) AppendText(b []byte) ([]byte, error) { return append(b, w.s...), nil }
func (w wrapJSON) MarshalJSON() ([]byte, error)          { return []byte(w.s), nil }
func (wrapNil) MarshalJSON() ([]byte, error)             { return nil, nil }
func (w wrapJSONTo) MarshalJSONTo(enc *jsontext.Encoder) error {
	return enc.WriteValue(jsontext.Value(w.s))
}

const wrapRaw = `{"r<":[1,-2.5e3,"s<\u2028",true,false,null,{}],"o":{"p":"q"}}`

// wrapValues are values that between them reach each place in the encoder
// that writes a colored token.
func wrapValues() map[string]any {
	type embedMap struct {
		A int
		M map[string]any `json:",embed"`
	}
	type embedRaw struct {
		A int
		R stdjson.RawMessage `json:",embed"`
	}
	type stringTags struct {
		I  int              `json:",string"`
		U  uint8            `json:",string"`
		F  float64          `json:",string"`
		B  bool             `json:",string"`
		S  string           `json:",string"`
		N  jsoncolor.Number `json:",string"`
		P  *int             `json:",string"`
		To wrapJSONTo       `json:",string"`
	}
	i := 3
	return map[string]any{
		"null":     nil,
		"bools":    []bool{true, false},
		"ints":     []any{int(-1), int8(1), int16(2), int32(3), int64(4)},
		"uints":    []any{uint(1), uint8(1), uint16(2), uint32(3), uint64(4), uintptr(5)},
		"floats":   []any{float32(1.5), 2.5, 1e30},
		"number":   []jsoncolor.Number{"12", ""},
		"strings":  []string{"", "short", "a longer string", "esc\"\\\n<&>", "a longer esc\"\\\n<&>\u2028é"},
		"bytes":    [][]byte{[]byte("hi"), {}, nil},
		"time":     []time.Time{time.Date(2000, 1, 2, 3, 4, 5, 6, time.UTC)},
		"duration": time.Second,
		"pointers": []*int{&i, nil},
		"array":    [2]int{1, 2},
		"empty":    []any{[]int{}, map[string]int{}, struct{}{}, []int(nil), map[string]int(nil)},
		"nil_maps": []any{map[string]any(nil), map[string]jsoncolor.RawMessage(nil), map[string]string(nil)},
		"nil_marshalers": []any{
			[]jsoncolor.Marshaler{nil}, []*wrapJSON{nil},
			[]stdjson2.MarshalerTo{nil}, []*wrapJSONTo{nil},
			[]encoding.TextMarshaler{nil}, []*wrapText{nil},
			[]encoding.TextAppender{nil}, []*wrapAppend{nil},
		},
		"struct": struct{ A, B any }{1, "b"},
		"struct_html": struct {
			A int `json:"a<b"`
		}{1},
		"string_tags":    stringTags{1, 2, 3.5, true, "s", "7", nil, wrapJSONTo{`"x"`}},
		"map_any":        map[string]any{"a": 1, "b<": "c", "d": nil},
		"map_string":     map[string]string{"a": "b", "c": "d"},
		"map_int":        map[string]int{"a": 1, "b": 2},
		"map_raw":        map[string]jsoncolor.RawMessage{"a": jsoncolor.RawMessage(wrapRaw), "b": nil},
		"map_int_key":    map[int]bool{1: true, 2: false},
		"map_float_key":  map[float64]int{1.5: 1, 2.5: 2},
		"map_any_key":    map[any]int{"a": 1, 2: 2},
		"map_text_key":   map[wrapText]int{{"k1"}: 1, {"k2"}: 2},
		"map_append_key": map[wrapAppend]int{{"k1"}: 1, {"k2"}: 2},
		"embed_map":      embedMap{1, map[string]any{"x": "y", "z": 1}},
		"embed_raw":      embedRaw{1, stdjson.RawMessage(wrapRaw)},
		"raw":            jsoncolor.RawMessage(wrapRaw),
		"marshal_json":   wrapJSON{wrapRaw},
		"marshal_to":     wrapJSONTo{wrapRaw},
		"marshal_text":   []any{wrapText{"t<"}, wrapAppend{"a longer text"}},
	}
}

// markedPalette returns a palette in which each field's color is marked with
// the field's name: \x01Name\x02 before a token and \x03Name\x04 after it.
func markedPalette() *jsoncolor.Palette {
	palette := new(jsoncolor.Palette)
	v := reflect.ValueOf(palette).Elem()
	for i := range v.NumField() {
		if !v.Type().Field(i).IsExported() {
			continue // the embedded json/v2 Options
		}
		name := v.Type().Field(i).Name
		v.Field(i).Set(reflect.ValueOf(colors.Raw("\x01"+name+"\x02", "\x03"+name+"\x04")))
	}
	return palette
}

// coloredToken is a token in the output, and the field of Palette that it was
// written with.
type coloredToken struct {
	color, token string
	isKey        bool
}

// cutColored splits out, written with markedPalette, into its tokens, and
// returns it without color too. It fails if any token isn't colored, or
// isn't between the prefix and the suffix of one color.
func cutColored(t *testing.T, out string) (tokens []coloredToken, plain string) {
	t.Helper()
	var sb strings.Builder
	for rest := out; rest != ""; {
		space, marked, found := strings.Cut(rest, "\x01")
		require.Empty(t, strings.Trim(space, " \n"), "not colored, in %q", out)
		sb.WriteString(space)
		if !found {
			break
		}
		color, after, _ := strings.Cut(marked, "\x02")
		token, after, ok := strings.Cut(after, "\x03"+color+"\x04")
		require.True(t, ok, "%s has no suffix, in %q", color, out)
		require.NotContains(t, token, "\x01", "nested color, in %q", out)
		sb.WriteString(token)
		tokens = append(tokens, coloredToken{color, token, strings.HasPrefix(after, "\x01Colon\x02")})
		rest = after
	}
	return tokens, sb.String()
}

// encodeSettings are the settings of an Encoder, other than its palette.
type encodeSettings struct {
	html, sorted, trustRaw bool
	indent                 string
}

// encodeOpts returns v encoded with the given settings.
func encodeOpts(t *testing.T, clrs *jsoncolor.Palette, s encodeSettings, v any) string {
	t.Helper()
	var buf bytes.Buffer
	enc := jsoncolor.NewEncoder(&buf)
	enc.SetEscapeHTML(s.html)
	enc.SetSortMapKeys(s.sorted)
	enc.SetTrustRawMessage(s.trustRaw)
	enc.SetIndent("", s.indent)
	enc.SetPalette(clrs)
	require.NoError(t, enc.Encode(v))
	return buf.String()
}

// TestEncode_ColorWraps checks that every token is written between the
// prefix and the suffix of one color, the one for its kind, whichever way
// the encoder reaches it, and that the output is otherwise the same as
// without color.
func TestEncode_ColorWraps(t *testing.T) {
	var settings []encodeSettings
	for _, html := range []bool{true, false} {
		for _, sorted := range []bool{true, false} {
			for _, trustRaw := range []bool{true, false} {
				settings = append(settings,
					encodeSettings{html, sorted, trustRaw, ""}, encodeSettings{html, sorted, trustRaw, "  "})
			}
		}
	}

	for name, v := range wrapValues() {
		for _, s := range settings {
			t.Run(fmt.Sprintf("%s/%+v", name, s), func(t *testing.T) {
				tokens, plain := cutColored(t, encodeOpts(t, markedPalette(), s, v))
				want := encodeOpts(t, nil, s, v)
				if s.sorted {
					require.Equal(t, want, plain)
				} else {
					// The order of map keys can differ.
					require.JSONEq(t, want, plain)
					require.Len(t, plain, len(want))
					if s.indent != "" {
						require.ElementsMatch(t, linesNoComma(want), linesNoComma(plain))
					}
				}
				for _, tok := range tokens {
					require.Contains(t, wantColors(name, tok), tok.color, "%+v", tok)
				}
			})
		}
	}
}

// TestEncode_ColorWraps_TrustedNil checks the color of the null that is
// written for nil from a MarshalJSON method, which is an error if not trusted.
func TestEncode_ColorWraps_TrustedNil(t *testing.T) {
	out := encodeOpts(t, markedPalette(), encodeSettings{trustRaw: true}, wrapNil{})
	require.Equal(t, "\x01Null\x02null\x03Null\x04\n", out)
}

// TestEncode_Color_AfterEmptyObject checks that the values after an empty
// object, in JSON that is already encoded, don't get the color of a key.
func TestEncode_Color_AfterEmptyObject(t *testing.T) {
	clrs := &jsoncolor.Palette{
		Null:   colors.Raw("<null>", "</>"),
		Bool:   colors.Raw("<bool>", "</>"),
		Number: colors.Raw("<num>", "</>"),
		String: colors.Raw("<str>", "</>"),
		Key:    colors.Raw("<key>", "</>"),
	}

	testCases := []struct{ in, want string }{
		{`[{},"a",1,true,null]`, `[{},<str>"a"</>,<num>1</>,<bool>true</>,<null>null</>]`},
		{`[{"k":{}},"a"]`, `[{<key>"k"</>:{}},<str>"a"</>]`},
		{`[[{}],"a"]`, `[[{}],<str>"a"</>]`},
		{`{"k":[{},"a"],"l":{},"m":"b"}`, `{<key>"k"</>:[{},<str>"a"</>],<key>"l"</>:{},<key>"m"</>:<str>"b"</>}`},
	}

	for _, tc := range testCases {
		for name, v := range map[string]any{
			"RawMessage":    jsoncolor.RawMessage(tc.in),
			"MarshalJSON":   wrapJSON{tc.in},
			"MarshalJSONTo": wrapJSONTo{tc.in},
		} {
			t.Run(name+"/"+tc.in, func(t *testing.T) {
				require.Equal(t, tc.want+"\n", encodeOpts(t, clrs, encodeSettings{}, v))
			})
		}
	}
}

// encodesInside encodes [1] with its palette while it is being encoded.
type encodesInside struct{ clrs *jsoncolor.Palette }

func (e encodesInside) MarshalText() ([]byte, error) {
	return jsoncolor.Append(nil, []int{1}, 0, e.clrs, nil)
}

// TestEncode_Punc_PaletteChanges checks that punctuation gets the colors that
// the palette has at the time of the call, whatever an earlier call, a call
// made during this one, or one in another goroutine used.
func TestEncode_Punc_PaletteChanges(t *testing.T) {
	palette := func(name string) *jsoncolor.Palette {
		return &jsoncolor.Palette{Punc: colors.Raw("<"+name, ">")}
	}
	want := func(name string) string {
		return strings.ReplaceAll("<X[>1<X,>2<X]>", "X", name)
	}
	v := []int{1, 2}

	t.Run("same_encoder", func(t *testing.T) {
		buf := &bytes.Buffer{}
		enc := jsoncolor.NewEncoder(buf)
		clrs := palette("a")
		encode := func() string {
			buf.Reset()
			enc.SetPalette(clrs)
			require.NoError(t, enc.Encode(v))
			return strings.TrimSuffix(buf.String(), "\n")
		}
		require.Equal(t, want("a"), encode())
		clrs.Punc = colors.Raw("<bb", ">")
		require.Equal(t, want("bb"), encode())
		clrs.Comma = colors.Raw("(", ")")
		require.Equal(t, "<bb[>1(,)2<bb]>", encode())
		*clrs = jsoncolor.Palette{Number: colors.Raw("#", "")}
		require.Equal(t, "[#1,#2]", encode())
		clrs = nil
		require.Equal(t, "[1,2]", encode())
		clrs = palette("a")
		require.Equal(t, want("a"), encode())
	})

	t.Run("nested", func(t *testing.T) {
		b, err := jsoncolor.Append(nil, []any{1, encodesInside{palette("in")}, 2}, 0, palette("out"), nil)
		require.NoError(t, err)
		require.Equal(t, `<out[>1<out,>"<in[>1<in]>"<out,>2<out]>`, string(b))
	})

	t.Run("goroutines", func(t *testing.T) {
		var wg sync.WaitGroup
		for i := range 8 {
			wg.Go(func() {
				name := strconv.Itoa(i)
				for range 500 {
					b, err := jsoncolor.Append(nil, v, 0, palette(name), nil)
					if err != nil || string(b) != want(name) {
						t.Errorf("got %s, %v; want %s", b, err, want(name))
						return
					}
				}
			})
		}
		wg.Wait()
	})
}

// TestAppend_Punc_Allocs checks that Append returns the marks to their pool.
func TestAppend_Punc_Allocs(t *testing.T) {
	if raceEnabled {
		t.Skip("sync.Pool drops items at random under the race detector")
	}
	var v any = []int{1, 2}
	buf, clrs := make([]byte, 0, 256), &jsoncolor.Palette{Punc: colors.Raw("<", ">")}
	require.Zero(t, testing.AllocsPerRun(100, func() {
		if _, err := jsoncolor.Append(buf, v, 0, clrs, nil); err != nil {
			t.Error(err)
		}
	}))
}

// linesNoComma returns the lines of s, each without the comma it may end with.
func linesNoComma(s string) []string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], ",")
	}
	return lines
}

// TestEncode_ColorWraps_AllFields checks that wrapValues has a token for each
// field of Palette but Punc, which is only used in place of an unset field;
// see TestEncode_Punc_OnlyPunc.
func TestEncode_ColorWraps_AllFields(t *testing.T) {
	seen := map[string]bool{}
	for _, v := range wrapValues() {
		tokens, _ := cutColored(t, encodeOpts(t, markedPalette(), encodeSettings{html: true, sorted: true}, v))
		for _, tok := range tokens {
			seen[tok.color] = true
		}
	}
	fields := reflect.TypeFor[jsoncolor.Palette]()
	for i := range fields.NumField() {
		if !fields.Field(i).IsExported() {
			continue // the embedded json/v2 Options
		}
		name := fields.Field(i).Name
		require.Equal(t, name != "Punc", seen[name], name)
	}
}

// wantColors returns the fields of Palette that tok may have, in the entry
// name of wrapValues.
func wantColors(name string, tok coloredToken) []string {
	quoted := strings.HasPrefix(tok.token, `"`)
	switch {
	case tok.isKey:
		return []string{"Key"}
	case quoted && name == "bytes":
		return []string{"Bytes"}
	case quoted && name == "time":
		return []string{"Time"}
	case quoted && name == "marshal_text":
		return []string{"TextMarshaler"}
	}
	token := tok.token
	if quoted && name == "string_tags" {
		token = strings.Trim(token, `"`) // the string option quotes numbers and bools
	}
	switch token {
	case "null":
		return []string{"Null"}
	case "true", "false":
		return []string{"Bool"}
	case "[", "]":
		return []string{"Brackets"}
	case "{", "}":
		return []string{"Braces"}
	case ",":
		return []string{"Comma"}
	case ":":
		return []string{"Colon"}
	}
	if jsontext.Value(token).Kind() == '0' {
		return []string{"Number"}
	}
	return []string{"String"}
}

// TestEncode_ColorNoSuffix checks that a color without a suffix writes
// nothing after its token.
func TestEncode_ColorNoSuffix(t *testing.T) {
	clrs := &jsoncolor.Palette{Key: colors.Raw("K", ""), Number: colors.Raw("N", ""), String: colors.Raw("S", "")}
	require.Equal(t, "{K\"a\":[N1,S\"b\",S\"longer string\"]}\n",
		encodeWith(t, clrs, false, map[string]any{"a": []any{1, "b", "longer string"}}))
}

// TestEncode_ColorKeepsBackground checks that JSON in colors from SGR
// doesn't turn off the background it is written on (#75).
func TestEncode_ColorKeepsBackground(t *testing.T) {
	clrs := &jsoncolor.Palette{Key: colors.SGR(34, 1), Number: colors.SGR(36)}
	require.Equal(t, "{\x1b[34;1m\"a\"\x1b[39;22m:\x1b[36m1\x1b[39m}\n",
		encodeWith(t, clrs, false, map[string]int{"a": 1}))
}

// TestEncode_ColorErrorOffset checks that the offset in an error doesn't
// count what a color writes, also if that isn't an ANSI style sequence.
func TestEncode_ColorErrorOffset(t *testing.T) {
	v := []any{[]any{1}, "a", nil, map[bool]int{true: 1}}
	_, wantErr := jsoncolor.Append(nil, v, 0, nil, nil)
	require.ErrorContains(t, wantErr, "after offset")

	for name, clrs := range map[string]*jsoncolor.Palette{
		"default": jsoncolor.DefaultPalette(),
		"marked":  markedPalette(),
		"plain_text": {
			Number: colors.Raw("\x1b[36m", ">"), String: colors.Raw("<", ">>"), Null: colors.Raw("<<", ""),
		},
		"hyperlink": {Number: colors.Raw("\x1b]8;;https://example.com/\x1b\\", "\x1b]8;;\x1b\\")},
		// One prefix starts with another.
		"longest": {Number: colors.Raw("<", ">"), String: colors.Raw("<s:", ">"), Null: colors.Raw("<s:n:", ">")},
		// The number's suffix and the start of the bracket's prefix are
		// together the string's prefix.
		"overlap": {
			Number:   colors.Raw("\x1b[33m", colors.Reset),
			String:   colors.Raw("\x1b[0m\x1b[1m", colors.Reset),
			Brackets: colors.Raw("\x1b[1m\x1b[36m", colors.Reset),
		},
	} {
		for _, indentr := range []*jsoncolor.Indenter{nil, jsoncolor.NewIndenter("", "  ")} {
			_, err := jsoncolor.Append(nil, v, 0, clrs, indentr)
			require.EqualError(t, err, wantErr.Error(), name)
		}
	}

	// A trusted RawMessage may have color of its own.
	encode := func(raw string) error {
		_, err := jsoncolor.Append(nil, []any{jsoncolor.RawMessage(raw), map[bool]int{true: 1}}, jsoncolor.TrustRawMessage, nil, nil)
		return err
	}
	require.EqualError(t, encode("\x1b[36m1\x1b[0m"), encode("1").Error())
}
