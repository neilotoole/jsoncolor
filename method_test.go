package jsoncolor_test

import (
	"bytes"
	"encoding/json"
	stdjson "encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/neilotoole/jsoncolor"
	"github.com/stretchr/testify/require"
)

var errEditRejected = errors.New("rejected")

// editText's UnmarshalText overwrites the bytes it gets if edit is set, then
// fails if fail is set.
type editText struct{ edit, fail bool }

func (m *editText) UnmarshalText(b []byte) error {
	if m.edit {
		b[0] = '\n'
	}
	if m.fail {
		return errEditRejected
	}
	return nil
}

// editJSON is as editText, for UnmarshalJSON.
type editJSON struct{ edit, fail bool }

func (m *editJSON) UnmarshalJSON(b []byte) error {
	if m.edit {
		b[1] = '\n'
	}
	if m.fail {
		return errEditRejected
	}
	return nil
}

// TestUnmarshal_MethodEditsInput pins a difference from encoding/json
// (#152). An UnmarshalJSON or UnmarshalText method gets a slice of the
// input, which it can change. jsoncolor checks the input's syntax after
// decoding fails, so after a method changed it, it reports a *SyntaxError
// about the changed bytes, where encoding/json, which checks the input
// first, returns the method's error, or a later value's. A method that
// leaves the bytes as they are gets encoding/json's error.
func TestUnmarshal_MethodEditsInput(t *testing.T) {
	type pair struct {
		A any
		B int
	}
	tests := []struct {
		name string
		doc  string
		new  func(edit, fail bool) any
		// later is set if a later value fails, rather than the method.
		later bool
		// offset is that of the *SyntaxError for the changed bytes: past
		// the newline the method writes.
		offset int64
	}{
		{"text", `"x"`, func(edit, fail bool) any { return &editText{edit, fail} }, false, 2},
		{"json", `"x"`, func(edit, fail bool) any { return &editJSON{edit, fail} }, false, 2},
		// The method succeeds, and the next value fails.
		{"text-later", `{"A":"x","B":"y"}`, func(edit, _ bool) any {
			return &pair{A: &editText{edit: edit}}
		}, true, 7},
		{"json-later", `{"A":"x","B":"y"}`, func(edit, _ bool) any {
			return &pair{A: &editJSON{edit: edit}}
		}, true, 7},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in := []byte(tc.doc)
			want := stdjson.Unmarshal(in, tc.new(true, true))
			require.NotEqual(t, tc.doc, string(in), "the method wasn't called")
			if tc.later {
				var typeErr *stdjson.UnmarshalTypeError
				require.ErrorAs(t, want, &typeErr)
				require.Equal(t, "B", typeErr.Field)
			} else {
				require.ErrorIs(t, want, errEditRejected)
			}

			got := jsoncolor.Unmarshal([]byte(tc.doc), tc.new(false, true))
			require.IsType(t, want, got, "without the edit")
			require.Equal(t, want.Error(), got.Error(), "without the edit")

			got = jsoncolor.Unmarshal([]byte(tc.doc), tc.new(true, true))
			var syntaxErr *stdjson.SyntaxError
			require.ErrorAs(t, got, &syntaxErr, "with the edit")
			require.Equal(t, "invalid character '\\n' in string", syntaxErr.Error())
			require.Equal(t, tc.offset, syntaxErr.Offset)
		})
	}
}

// appendJSON's UnmarshalJSON appends to the slice it gets, which, if its
// capacity reached the input after the value, would write over that input.
type appendJSON struct{ N int }

func (a *appendJSON) UnmarshalJSON(b []byte) error {
	if cap(b) != len(b) {
		return fmt.Errorf("cap %d, len %d", cap(b), len(b))
	}
	a.N = len(b)
	_ = append(b, `,"B":9`...)
	return nil
}

// appendText is as appendJSON, for UnmarshalText, also as a map key.
type appendText string

func (a *appendText) UnmarshalText(b []byte) error {
	if cap(b) != len(b) {
		return fmt.Errorf("cap %d, len %d", cap(b), len(b))
	}
	*a = appendText(b)
	_ = append(b, `ZZZ"`...)
	return nil
}

// TestUnmarshal_MethodAppends: an UnmarshalJSON or UnmarshalText method
// that appends to the slice it gets doesn't change the input that follows
// its value, since the slice's capacity is its length. In Go 1.27's
// encoding/json, too, appending can't reach that input. With GOEXPERIMENT=nojsonv2, encoding/json's older
// implementation doesn't cap it, and decodes these differently, or panics.
func TestUnmarshal_MethodAppends(t *testing.T) {
	type jsonField struct {
		A appendJSON
		B int
	}
	type textField struct {
		A appendText
		B string
	}
	tests := []struct {
		name string
		doc  string
		new  func() any
		want any
	}{
		{"json-field", `{"A":1,"B":2}`, func() any { return new(jsonField) },
			&jsonField{A: appendJSON{1}, B: 2}},
		{"text-field", `{"A":"abc","B":"def"}`, func() any { return new(textField) },
			&textField{A: "abc", B: "def"}},
		{"json-elems", `[1,22,3]`, func() any { return new([]appendJSON) },
			&[]appendJSON{{1}, {2}, {1}}},
		{"text-elems", `["a","bc"]`, func() any { return new([]appendText) },
			&[]appendText{"a", "bc"}},
		{"text-keys", `{"a":1,"bc":2}`, func() any { return new(map[appendText]int) },
			&map[appendText]int{"a": 1, "bc": 2}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.new()
			require.NoError(t, jsoncolor.Unmarshal([]byte(tc.doc), got))
			require.Equal(t, tc.want, got)

			got = tc.new()
			require.NoError(t, jsoncolor.NewDecoder(strings.NewReader(tc.doc)).Decode(got))
			require.Equal(t, tc.want, got)
		})
	}
}

// The output of maJSON's and maText's methods, shared, so that the methods
// themselves don't allocate.
var (
	maJSONOut = []byte(`{"a":[1,2],"b":"c"}`)
	maTextOut = []byte("text")
)

// maJSON, maText and maPtrJSON are small structs with marshaling methods,
// with value receivers but for maPtrJSON's.
type (
	maJSON    struct{ A, B int }
	maText    struct{ A, B int }
	maPtrJSON struct{ A, B int }
)

func (maJSON) MarshalJSON() ([]byte, error)     { return maJSONOut, nil }
func (maText) MarshalText() ([]byte, error)     { return maTextOut, nil }
func (*maPtrJSON) MarshalJSON() ([]byte, error) { return maJSONOut, nil }

// TestAppend_MethodAllocs checks that encoding a field with a marshaling
// method, or a RawMessage, allocates nothing of its own (#99): the method
// is called through a pointer to its receiver, rather than boxing a copy of
// it, its output is read with a pooled Tokenizer, and a RawMessage isn't
// boxed for an error that doesn't happen.
func TestAppend_MethodAllocs(t *testing.T) {
	if raceEnabled {
		t.Skip("sync.Pool drops some of what is put in it under the race detector")
	}
	tests := []struct {
		name string
		v    any
	}{
		{"value MarshalJSON", &struct{ F maJSON }{}},
		{"value MarshalText", &struct{ F maText }{}},
		{"pointer MarshalJSON", &struct{ F maPtrJSON }{}},
		{"RawMessage", &struct{ F stdjson.RawMessage }{F: maJSONOut}},
		{"slice of value MarshalJSON", &[]maJSON{{}, {}, {}}},
		{"map value MarshalText", &map[string]maText{"a": {}, "b": {}}},
	}
	for _, tc := range tests {
		for _, f := range []struct {
			name  string
			flags jsoncolor.AppendFlags
			clrs  *jsoncolor.Colors
			ind   bool
		}{
			{"plain", 0, nil, false},
			{"color", 0, jsoncolor.DefaultColors(), false},
			{"indent", 0, nil, true},
			{"trusted", jsoncolor.TrustRawMessage, nil, false},
		} {
			t.Run(tc.name+"/"+f.name, func(t *testing.T) {
				var ind *jsoncolor.Indenter
				if f.ind {
					ind = jsoncolor.NewIndenter("", "  ")
				}
				buf := make([]byte, 0, 4096)
				// The map's unsorted entries cost two allocations of
				// their own (#100).
				want := 0.0
				if _, ok := tc.v.(*map[string]maText); ok {
					want = 2
				}
				allocs := testing.AllocsPerRun(100, func() {
					if _, err := jsoncolor.Append(buf[:0], tc.v, f.flags, f.clrs, ind); err != nil {
						t.Fatal(err)
					}
				})
				require.Equal(t, want, allocs)
			})
		}
	}
}

// BenchmarkEncodeMethods measures encoding fields with value-receiver
// marshaling methods and RawMessages, as UUIDs, decimals and enums often
// are: a slice of 64 structs of four such fields.
func BenchmarkEncodeMethods(b *testing.B) {
	type rec struct {
		J   maJSON
		T   maText
		R   stdjson.RawMessage
		Ptr maPtrJSON
	}
	v := make([]rec, 64)
	for i := range v {
		v[i].R = maJSONOut
	}
	for _, f := range []struct {
		name string
		clrs *jsoncolor.Colors
	}{{"plain", nil}, {"color", jsoncolor.DefaultColors()}} {
		b.Run(f.name, func(b *testing.B) {
			b.ReportAllocs()
			buf := make([]byte, 0, 1<<16)
			for b.Loop() {
				var err error
				if buf, err = jsoncolor.Append(buf[:0], &v, 0, f.clrs, nil); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// MaEmbedJSON, MaEmbedText and MaEmbedAppend are types with value-receiver
// marshaling methods, which TestMarshal_MethodStructOf embeds in structs
// made by reflect.StructOf, which needs their names exported.
type (
	MaEmbedJSON   int
	MaEmbedText   int
	MaEmbedAppend int
)

func (MaEmbedJSON) MarshalJSON() ([]byte, error)          { return []byte("42"), nil }
func (MaEmbedText) MarshalText() ([]byte, error)          { return []byte("t"), nil }
func (MaEmbedAppend) AppendText(b []byte) ([]byte, error) { return append(b, 'a'), nil }

// TestMarshal_MethodStructOf: a struct made by reflect.StructOf can have a
// method promoted from an embedded field that its pointer doesn't, so the
// method is called on the value itself, not through a pointer to it (#99),
// as before. Go 1.27.5's encoding/json calls it through the pointer, and
// panics.
func TestMarshal_MethodStructOf(t *testing.T) {
	tests := []struct {
		typ  reflect.Type
		want string
	}{
		{reflect.TypeFor[MaEmbedJSON](), `42`},
		{reflect.TypeFor[MaEmbedText](), `"t"`},
		{reflect.TypeFor[MaEmbedAppend](), `"a"`},
	}
	for _, tc := range tests {
		t.Run(tc.typ.Name(), func(t *testing.T) {
			typ := reflect.StructOf([]reflect.StructField{{
				Name: tc.typ.Name(), Type: tc.typ, Anonymous: true, Tag: `x:"y"`,
			}})
			v := reflect.New(typ).Elem().Interface()
			got, err := jsoncolor.Marshal(v)
			require.NoError(t, err)
			require.Equal(t, tc.want, string(got))
		})
	}
}

// errMethod is the error the decoding methods of the me* types return, the
// same error each time, as a method may return a prebuilt error.
var errMethod = &jsoncolor.UnmarshalTypeError{Value: "method", Type: reflect.TypeFor[int]()}

type (
	meJSON    struct{}
	meText    struct{}
	meWrapped struct{}
	MeInner   struct{ X meJSON }
	// meAny is a named empty interface, decoded as interface{} is.
	meAny interface{}
)

func (*meJSON) UnmarshalJSON([]byte) error    { return errMethod }
func (*meText) UnmarshalText([]byte) error    { return errMethod }
func (*meWrapped) UnmarshalJSON([]byte) error { return fmt.Errorf("meWrapped: %w", errMethod) }

// methodErrorCase is a document whose decoding into dst fails with an error
// from a decoding method that returns errMethod.
type methodErrorCase struct {
	name string
	in   string
	dst  func() any
	// want is the error, if it isn't errMethod itself.
	want string
}

func methodErrorCases() []methodErrorCase {
	return []methodErrorCase{
		{name: "top", in: `1`, dst: func() any { return &meJSON{} }},
		{name: "field", in: `{"X":1}`, dst: func() any { return &struct{ X meJSON }{} }},
		{name: "nested-field", in: `{"A":{"X":1}}`, dst: func() any { return &struct{ A MeInner }{} }},
		{name: "pointer-field", in: `{"X":1}`, dst: func() any { return &struct{ X *meJSON }{} }},
		{name: "embedded-pointer", in: `{"X":1}`, dst: func() any { return &struct{ *MeInner }{} }},
		{name: "slice", in: `[1]`, dst: func() any { return &[]meJSON{} }},
		{name: "array", in: `[1]`, dst: func() any { return &[1]meJSON{} }},
		{name: "map-value", in: `{"k":1}`, dst: func() any { return &map[string]meJSON{} }},
		{name: "slice-field", in: `{"X":[1]}`, dst: func() any { return &struct{ X []meJSON }{} }},
		{name: "map-in-slice", in: `[{"k":1}]`, dst: func() any { return &[]map[string]meJSON{} }},
		{
			name: "interface-field", in: `{"X":1}`,
			dst: func() any { return &struct{ X json.Unmarshaler }{X: &meJSON{}} },
		},
		{
			name: "any-field", in: `{"X":1}`,
			dst: func() any { return &struct{ X any }{X: &meJSON{}} },
		},
		{
			name: "named-any-field", in: `{"X":1}`,
			dst: func() any { return &struct{ X meAny }{X: &meJSON{}} },
		},
		{
			name: "any-text-field", in: `{"X":"a"}`,
			dst: func() any { return &struct{ X any }{X: &meText{}} },
		},
		{
			name: "any-wrapped-field", in: `{"X":1}`, dst: func() any { return &struct{ X any }{X: &meWrapped{}} },
			want: "meWrapped: " + errMethod.Error(),
		},
		{name: "text-field", in: `{"X":"a"}`, dst: func() any { return &struct{ X meText }{} }},
		{name: "text-slice", in: `["a"]`, dst: func() any { return &[]meText{} }},
		{name: "text-key", in: `{"a":1}`, dst: func() any { return &map[meText]int{} }},
		{name: "text-key-field", in: `{"M":{"a":1}}`, dst: func() any { return &struct{ M map[meText]int }{} }},
		{
			name: "wrapped-field", in: `{"X":1}`, dst: func() any { return &struct{ X meWrapped }{} },
			want: "meWrapped: " + errMethod.Error(),
		},
	}
}

// TestUnmarshal_MethodErrorUntouched checks that an error from a value's
// UnmarshalJSON or UnmarshalText method is returned as it is, as in Go
// 1.27's encoding/json, in both experiment modes: not changed to add the
// path of a struct field, element or map key (#125). (Without the jsonv2
// experiment, encoding/json adds a struct field's path to it, in place;
// jsoncolor follows the default.) TestUnmarshal_MethodErrorMatchesStdlib
// compares with encoding/json, under the jsonv2 experiment.
func TestUnmarshal_MethodErrorUntouched(t *testing.T) {
	decoders := []struct {
		name   string
		decode func(in string, dst any) error
	}{
		{name: "Unmarshal", decode: func(in string, dst any) error {
			return jsoncolor.Unmarshal([]byte(in), dst)
		}},
		{name: "Parse", decode: func(in string, dst any) error {
			_, err := jsoncolor.Parse([]byte(in), dst, 0)
			return err
		}},
		{name: "Decoder", decode: func(in string, dst any) error {
			return jsoncolor.NewDecoder(bytes.NewReader([]byte(in))).Decode(dst)
		}},
	}
	for _, tc := range methodErrorCases() {
		for _, dc := range decoders {
			t.Run(tc.name+"/"+dc.name, func(t *testing.T) {
				// Twice, as a path added in place would grow each time.
				for range 2 {
					err := dc.decode(tc.in, tc.dst())
					if tc.want == "" {
						require.True(t, err == error(errMethod), "got %T: %v", err, err) //nolint:errorlint // the same error
					} else {
						require.ErrorIs(t, err, errMethod)
						require.EqualError(t, err, tc.want)
					}
					require.Empty(t, errMethod.Field)
					require.Empty(t, errMethod.Struct)
				}
			})
		}
	}
}

// TestUnmarshal_MethodErrorConcurrent decodes, at once, into independent
// values whose method returns the same error. With -race, that reports a
// data race if the error is changed (#125).
func TestUnmarshal_MethodErrorConcurrent(t *testing.T) {
	dsts := []func() any{
		func() any { return &struct{ A struct{ X []meJSON } }{} },
		// Through an interface holding a pointer.
		func() any { return &struct{ A struct{ X []any } }{A: struct{ X []any }{X: []any{&meJSON{}}}} },
	}
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Go(func() {
			for j := range 100 {
				err := jsoncolor.Unmarshal([]byte(`{"A":{"X":[1]}}`), dsts[j%len(dsts)]())
				if err != error(errMethod) { //nolint:errorlint // the same error
					errs[i] = err
					return
				}
			}
		})
	}
	wg.Wait()
	for _, err := range errs {
		require.NoError(t, err)
	}
	require.Empty(t, errMethod.Field)
	require.Empty(t, errMethod.Struct)
}

// muJSON's UnmarshalJSON returns err.
type muJSON struct{ err error }

func (m *muJSON) UnmarshalJSON([]byte) error { return m.err }

// muText's UnmarshalText returns err.
type muText struct{ err error }

func (m *muText) UnmarshalText([]byte) error { return m.err }

// TestUnmarshal_MethodErrUnsupported: an UnmarshalJSON or UnmarshalText
// method may not return errors.ErrUnsupported, or an error that wraps it,
// which only UnmarshalJSONFrom may decline with. jsoncolor returns Go
// 1.27's encoding/json's error for that in its place (#154), also with
// GOEXPERIMENT=nojsonv2, whose encoding/json returns the method's error.
// Other errors are returned as they are.
func TestUnmarshal_MethodErrUnsupported(t *testing.T) {
	wrapped := fmt.Errorf("declined: %w", errors.ErrUnsupported)
	other := errors.New("other")
	tests := []struct {
		name string
		v    any
		want string
	}{
		{"json", &muJSON{errors.ErrUnsupported}, "UnmarshalJSON method may not return errors.ErrUnsupported"},
		{"json-wrapped", &muJSON{wrapped}, "UnmarshalJSON method may not return errors.ErrUnsupported"},
		{"json-other", &muJSON{other}, "other"},
		{"text", &muText{errors.ErrUnsupported}, "UnmarshalText method may not return errors.ErrUnsupported"},
		{"text-wrapped", &muText{wrapped}, "UnmarshalText method may not return errors.ErrUnsupported"},
		{"text-other", &muText{other}, "other"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := jsoncolor.Unmarshal([]byte(`"x"`), tc.v)
			require.EqualError(t, err, tc.want)
			require.NotErrorIs(t, err, errors.ErrUnsupported)
			// A new error each time, as in encoding/json.
			again := jsoncolor.Unmarshal([]byte(`"x"`), tc.v)
			require.EqualError(t, again, tc.want)
			if tc.want != "other" {
				require.False(t, err == again, "the same error twice") //nolint:errorlint // its identity
			}
		})
	}
}
