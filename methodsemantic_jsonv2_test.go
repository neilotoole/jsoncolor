//go:build goexperiment.jsonv2

package jsoncolor_test

import (
	stdjson "encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// msJSON's UnmarshalJSON decodes its value into an int with json/v2, and
// so returns json/v2's error for a value that isn't a number.
type msJSON struct{ N int }

func (m *msJSON) UnmarshalJSON(b []byte) error { return jsonv2.Unmarshal(b, &m.N) }

// msText is as msJSON, for UnmarshalText.
type msText struct{ N int }

func (m *msText) UnmarshalText(b []byte) error { return jsonv2.Unmarshal(b, &m.N) }

// msUnknown's UnmarshalJSON decodes its value into a struct with json/v2,
// rejecting unknown members.
type msUnknown struct{ A int }

func (m *msUnknown) UnmarshalJSON(b []byte) error {
	var v struct{ A int }
	err := jsonv2.Unmarshal(b, &v, jsonv2.RejectUnknownMembers(true))
	m.A = v.A
	return err
}

// msStruct's UnmarshalJSON decodes its value into a struct with json/v2,
// whose error for a member has a JSON pointer, which encoding/json makes
// the path from the value decoded into.
type msStruct struct{ In struct{ V int } }

func (m *msStruct) UnmarshalJSON(b []byte) error { return jsonv2.Unmarshal(b, &m.In) }

// msUnsupported's UnmarshalJSON returns errors.ErrUnsupported in a
// *jsonv2.SemanticError, for which encoding/json returns its own error.
type msUnsupported struct{}

func (*msUnsupported) UnmarshalJSON([]byte) error {
	return &jsonv2.SemanticError{Err: errors.ErrUnsupported}
}

// msSemanticReader is an io.Reader whose error is a *jsonv2.SemanticError.
type msSemanticReader struct{}

func (msSemanticReader) Read([]byte) (int, error) {
	return 0, &jsonv2.SemanticError{GoType: reflect.TypeFor[int](), JSONPointer: "/q", Err: jsonv2.ErrUnknownName}
}

// msReader's UnmarshalJSON returns the error of a jsontext.Decoder whose
// reader fails with a *jsonv2.SemanticError, which encoding/json returns
// as it is: it isn't the method's own.
type msReader struct{}

func (*msReader) UnmarshalJSON([]byte) error {
	_, err := jsontext.NewDecoder(msSemanticReader{}).ReadToken()
	return err
}

// msReadUnmarshal is as msReader, with the error of jsonv2.UnmarshalRead.
type msReadUnmarshal struct{}

func (*msReadUnmarshal) UnmarshalJSON([]byte) error {
	var v int
	return jsonv2.UnmarshalRead(msSemanticReader{}, &v)
}

// msNamed is a named struct type, which encoding/json names in an
// *UnmarshalTypeError's Struct.
type msNamed[T any] struct {
	A int
	X T
}

// msBuilt's UnmarshalJSON returns a *jsonv2.SemanticError it builds.
type msBuilt struct{}

func (*msBuilt) UnmarshalJSON([]byte) error {
	return &jsonv2.SemanticError{JSONKind: '"', GoType: reflect.TypeFor[int](), Err: errMethod}
}

// msWrapped's UnmarshalJSON returns json/v2's error wrapped, which
// encoding/json doesn't convert.
type msWrapped struct{ N int }

func (m *msWrapped) UnmarshalJSON(b []byte) error {
	if err := jsonv2.Unmarshal(b, &m.N); err != nil {
		return fmt.Errorf("msWrapped: %w", err)
	}
	return nil
}

// TestUnmarshal_MethodSemanticErrorMatchesStdlib: a *jsonv2.SemanticError
// that an UnmarshalJSON or UnmarshalText method returns is converted as
// encoding/json converts it, to an *UnmarshalTypeError or the error for an
// unknown field, as it already was from UnmarshalJSONFrom.
func TestUnmarshal_MethodSemanticErrorMatchesStdlib(t *testing.T) {
	type dst struct {
		name string
		in   func(v string) string
		new  func(v any) any
	}
	dsts := []dst{
		{"top", func(v string) string { return v }, func(v any) any { return v }},
		{"field", func(v string) string { return `{"X":` + v + `}` }, func(v any) any {
			return reflect.New(reflect.StructOf([]reflect.StructField{{Name: "X", Type: reflect.TypeOf(v).Elem()}})).Interface()
		}},
		{"slice", func(v string) string { return `[` + v + `,` + v + `]` }, func(v any) any {
			return reflect.New(reflect.SliceOf(reflect.TypeOf(v).Elem())).Interface()
		}},
		{"map", func(v string) string { return `{"k":` + v + `}` }, func(v any) any {
			return reflect.New(reflect.MapOf(reflect.TypeFor[string](), reflect.TypeOf(v).Elem())).Interface()
		}},
	}
	methods := []struct {
		name string
		in   string
		new  func() any
		// named returns a *msNamed of the method's type.
		named func() any
	}{
		{"json", `"x"`, func() any { return new(msJSON) }, func() any { return new(msNamed[msJSON]) }},
		{"text", `"\"x\""`, func() any { return new(msText) }, func() any { return new(msNamed[msText]) }},
		{"struct", `{"V":"x"}`, func() any { return new(msStruct) }, func() any { return new(msNamed[msStruct]) }},
		{"unknown", `{"B":1}`, func() any { return new(msUnknown) }, func() any { return new(msNamed[msUnknown]) }},
		{"built", `1`, func() any { return new(msBuilt) }, func() any { return new(msNamed[msBuilt]) }},
		{"wrapped", `"x"`, func() any { return new(msWrapped) }, func() any { return new(msNamed[msWrapped]) }},
		{"unsupported", `1`, func() any { return new(msUnsupported) }, func() any { return new(msNamed[msUnsupported]) }},
		{"reader", `1`, func() any { return new(msReader) }, func() any { return new(msNamed[msReader]) }},
		{"read-unmarshal", `1`, func() any { return new(msReadUnmarshal) }, func() any { return new(msNamed[msReadUnmarshal]) }},
	}
	for _, m := range methods {
		named := m.named
		dsts := append(dsts, dst{
			"named-field",
			func(v string) string { return `{"A":1,"X":` + v + `}` },
			func(any) any { return named() },
		})
		for _, d := range dsts {
			t.Run(m.name+"/"+d.name, func(t *testing.T) {
				in := d.in(m.in)
				want := stdjson.Unmarshal([]byte(in), d.new(m.new()))
				got := jsoncolor.Unmarshal([]byte(in), d.new(m.new()))
				require.Error(t, want)
				require.IsType(t, want, got, "%v", got)
				require.Equal(t, want.Error(), got.Error())
				requireSameFieldsIfTypeError(t, want, got)

				want = stdjson.NewDecoder(strings.NewReader(in)).Decode(d.new(m.new()))
				got = jsoncolor.NewDecoder(strings.NewReader(in)).Decode(d.new(m.new()))
				require.IsType(t, want, got, "Decoder: %v", got)
				require.Equal(t, want.Error(), got.Error(), "Decoder")
				requireSameFieldsIfTypeError(t, want, got)
			})
		}
	}
}

// requireSameFieldsIfTypeError requires got to have the fields of want if
// want is an *UnmarshalTypeError.
func requireSameFieldsIfTypeError(t *testing.T, want, got error) {
	t.Helper()
	var wantTE, gotTE *stdjson.UnmarshalTypeError
	if errorsAs(want, &wantTE) {
		require.True(t, errorsAs(got, &gotTE))
		require.Equal(t, *wantTE, *gotTE)
	}
}

// msLate's UnmarshalJSON returns its *jsonv2.SemanticError for 1, and for
// 2, having returned it, sets its Err to errors.ErrUnsupported, which
// encoding/json, having checked the error as the method returned it, keeps
// in the *UnmarshalTypeError it converts it to.
type msLate struct{ err jsonv2.SemanticError }

func (m *msLate) UnmarshalJSON(b []byte) error {
	if string(b) == "2" {
		m.err.Err = errors.ErrUnsupported
		return nil
	}
	m.err = jsonv2.SemanticError{JSONKind: '0', GoType: reflect.TypeFor[int]()}
	return &m.err
}

// msUnsupportedReader is an io.Reader whose error is a *jsonv2.SemanticError
// holding errors.ErrUnsupported.
type msUnsupportedReader struct{}

func (msUnsupportedReader) Read([]byte) (int, error) {
	return 0, &jsonv2.SemanticError{Err: errors.ErrUnsupported}
}

// msUnsupportedRead's UnmarshalJSON returns the error of a jsontext.Decoder
// whose reader fails with errors.ErrUnsupported. encoding/json replaces it
// as for any error that wraps errors.ErrUnsupported, and so doesn't stop
// for it, as it would for the reader's error.
type msUnsupportedRead struct{}

func (*msUnsupportedRead) UnmarshalJSON([]byte) error {
	_, err := jsontext.NewDecoder(msUnsupportedReader{}).ReadToken()
	return err
}

// TestUnmarshal_MethodErrorCasesMatchStdlib compares the error and the
// value decoded with encoding/json's for a method's *SemanticError changed
// after it was returned, and for a reader's error holding
// errors.ErrUnsupported, which doesn't stop the decoding, after an earlier
// error that is reported instead.
func TestUnmarshal_MethodErrorCasesMatchStdlib(t *testing.T) {
	type late struct{ X msLate }
	type reader struct {
		A    int
		X    msUnsupportedRead
		Tail int
	}
	tests := []struct {
		name string
		in   string
		new  func() any
	}{
		{"late", `{"X":1,"X":2}`, func() any { return new(late) }},
		{"unsupported-reader", `{"A":"bad","X":1,"Tail":2}`, func() any { return new(reader) }},
		{"unsupported-reader-alone", `{"X":1,"Tail":2}`, func() any { return new(reader) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			wantV, gotV := tc.new(), tc.new()
			want := stdjson.Unmarshal([]byte(tc.in), wantV)
			got := jsoncolor.Unmarshal([]byte(tc.in), gotV)
			require.Error(t, want)
			require.IsType(t, want, got, "%v", got)
			require.Equal(t, want.Error(), got.Error())
			requireSameFieldsIfTypeError(t, want, got)
			require.Equal(t, errors.Is(want, errors.ErrUnsupported), errors.Is(got, errors.ErrUnsupported))
			if _, ok := wantV.(*reader); ok {
				require.Equal(t, wantV, gotV)
			}
		})
	}
}

// msShared's UnmarshalJSON returns the same *jsonv2.SemanticError each
// time, one that encoding/json's conversion changes in place.
type msShared struct{}

var msSharedErr = &jsonv2.SemanticError{
	JSONKind: '"', JSONValue: jsontext.Value(`"1x"`), GoType: reflect.TypeFor[int](), Err: strconv.ErrSyntax,
}

func (*msShared) UnmarshalJSON([]byte) error { return msSharedErr }

// msSharedSyntax is as msShared, with a *SemanticError whose Err is a
// *jsontext.SyntacticError, which encoding/json's conversion changes too.
type msSharedSyntax struct{}

var msSharedSyntaxErr = &jsonv2.SemanticError{
	JSONKind: '0', GoType: reflect.TypeFor[int](), Err: &jsontext.SyntacticError{Err: io.ErrUnexpectedEOF},
}

func (*msSharedSyntax) UnmarshalJSON([]byte) error { return msSharedSyntaxErr }

// TestUnmarshal_MethodSemanticErrorShared: converting a *SemanticError a
// method returns doesn't change it, as encoding/json's conversion does, so
// that a method may return the same error again, or to other goroutines
// (#125). Each conversion gives the error encoding/json gives the first
// time, and concurrent decodes don't race.
func TestUnmarshal_MethodSemanticErrorShared(t *testing.T) {
	syntaxErr, _ := msSharedSyntaxErr.Err.(*jsontext.SyntacticError)
	tests := []struct {
		name string
		new  func() any
		// snapshot returns a copy of what the conversion may change.
		snapshot func() any
		restore  func(any)
	}{
		{"semantic", func() any { return new(msShared) },
			func() any { return *msSharedErr },
			func(v any) { *msSharedErr, _ = v.(jsonv2.SemanticError) }},
		{"nested-syntactic", func() any { return new(msSharedSyntax) },
			func() any { return [2]any{*msSharedSyntaxErr, *syntaxErr} },
			func(v any) {
				a, _ := v.([2]any)
				*msSharedSyntaxErr, _ = a[0].(jsonv2.SemanticError)
				*syntaxErr, _ = a[1].(jsontext.SyntacticError)
			}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			orig := tc.snapshot()
			var want error
			func() {
				defer tc.restore(orig)
				want = stdjson.Unmarshal([]byte(`0`), tc.new())
			}()
			require.IsType(t, &stdjson.UnmarshalTypeError{}, want)

			for range 2 {
				got := jsoncolor.Unmarshal([]byte(`0`), tc.new())
				require.Equal(t, want.Error(), got.Error())
				requireSameFieldsIfTypeError(t, want, got)
				require.Equal(t, orig, tc.snapshot(), "the method's error changed")
			}

			var wg sync.WaitGroup
			for range 8 {
				wg.Go(func() {
					got := jsoncolor.Unmarshal([]byte(`0`), tc.new())
					assert.Equal(t, want.Error(), got.Error())
				})
			}
			wg.Wait()
			require.Equal(t, orig, tc.snapshot(), "the method's error changed")
		})
	}
}
