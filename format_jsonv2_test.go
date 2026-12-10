//go:build goexperiment.jsonv2

package jsoncolor_test

// Go 1.27's encoding/json rejects json/v2's format option only with the
// jsonv2 experiment, which is the default; jsoncolor always does (#98).

import (
	"bytes"
	stdjson "encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

type (
	fmtPlain struct {
		X int `json:"x,format:foo"`
	}
	fmtInner struct {
		A int
		Y int `json:",format:bar"`
	}
	fmtOuter struct {
		Z int
		fmtInner
	}
	fmtOuterPtr struct {
		X int
		*fmtInner
	}
	fmtOrder struct {
		fmtInner
		P int `json:",format:p"`
	}
	fmtConflict struct {
		A int `json:"n,format:x"`
		B int `json:"n"`
	}
	fmtEmbedOption struct {
		X int
		N fmtInner `json:",format:x,embed"`
	}
	fmtEmbedScalar struct {
		N int `json:",format:x,embed"`
	}
	fmtDash struct {
		N int `json:"-,format:x"`
	}
	fmtIgnored struct {
		N int `json:"-"`
		n int `json:",format:x"` //nolint:unused // never read: unexported
	}
	fmtEmpty struct {
		N int `json:"n,format:"`
	}
	fmtEmptyQuoted struct {
		N int `json:"n,format:''"`
	}
	fmtQuoted struct {
		N int `json:"n,format:'a,b',omitempty"`
	}
	fmtLast struct {
		N int `json:"n,omitempty,format:RFC3339"`
	}
	fmtUnexported struct {
		Q int `json:",format:q"`
	}
	fmtUnexportedEmbed struct {
		fmtUnexported
	}
	fmtMethods struct {
		X int `json:"x,format:foo"`
	}
	fmtPtrMethod struct {
		X int `json:"x,format:foo"`
	}
)

func (*fmtPtrMethod) MarshalJSON() ([]byte, error) { return []byte(`"pm"`), nil }

func (fmtMethods) MarshalJSON() ([]byte, error) { return []byte(`1`), nil }
func (*fmtMethods) UnmarshalJSON([]byte) error  { return nil }

// TestMarshal_FormatOptionMatchesStdlib checks that a struct with a field
// tagged with json/v2's format option, or that inlines one, fails to
// encode and to decode from an object as in encoding/json, and that one
// whose option encoding/json discards does not.
func TestMarshal_FormatOptionMatchesStdlib(t *testing.T) {
	for _, v := range []any{
		fmtPlain{X: 1}, fmtOuter{}, fmtOuterPtr{}, fmtOrder{}, fmtConflict{},
		fmtEmbedOption{}, fmtEmbedScalar{N: 1}, fmtDash{}, fmtIgnored{}, fmtEmpty{N: 1},
		fmtEmptyQuoted{N: 1}, fmtQuoted{N: 1}, fmtLast{N: 1}, fmtUnexportedEmbed{}, fmtMethods{},
	} {
		typ := reflect.TypeOf(v)
		t.Run(typ.Name(), func(t *testing.T) {
			want, wantErr := stdjson.Marshal(v)
			got, gotErr := jsoncolor.Marshal(v)
			requireSameError(t, wantErr, gotErr)
			require.Equal(t, string(want), string(got))

			var wantBuf, gotBuf bytes.Buffer
			requireSameError(t, stdjson.NewEncoder(&wantBuf).Encode(v), jsoncolor.NewEncoder(&gotBuf).Encode(v))
			require.Equal(t, wantBuf.String(), gotBuf.String())

			for _, in := range []string{`{}`, `{"x":1,"n":2,"N":3,"Y":4}`, `null`} {
				wantV, gotV := reflect.New(typ), reflect.New(typ)
				wantErr := stdjson.Unmarshal([]byte(in), wantV.Interface())
				gotErr := jsoncolor.Unmarshal([]byte(in), gotV.Interface())
				requireSameError(t, wantErr, gotErr)
				require.Equal(t, wantV.Elem().Interface(), gotV.Elem().Interface(), "decoding %s", in)
			}
		})
	}
}

// TestMarshal_FormatOptionNestedMatchesStdlib checks a struct with a
// format option reached through other values, including one whose
// pointer-receiver MarshalJSON is used only where it is addressable. The
// error is the same, including where it is: Struct, Field and Offset.
func TestMarshal_FormatOptionNestedMatchesStdlib(t *testing.T) {
	type holder struct {
		A int
		B fmtPlain
		C int
	}
	type omitted struct {
		P *fmtPlain `json:",omitempty"`
	}
	for _, v := range []any{
		holder{A: 1, C: 3}, []fmtPlain{{}}, map[string]fmtPlain{"a": {}}, any(fmtPlain{}),
		&fmtPlain{}, (*fmtPlain)(nil), omitted{},
		fmtPtrMethod{}, &fmtPtrMethod{}, []fmtPtrMethod{{}}, map[string]fmtPtrMethod{"a": {}},
		// A struct map key is written with the struct's encoder, even if
		// it has MarshalJSON, unless it has a text method.
		map[fmtPlain]int{{}: 1}, map[*fmtPlain]int{{}: 1}, map[*fmtPlain]int{nil: 1},
		map[any]int{fmtPlain{}: 1}, map[fmtMethods]int{{}: 1}, map[fmtPtrMethod]int{{}: 1},
		map[[1]fmtPlain]int{{}: 1}, map[fmtOuter]int{{}: 1}, map[fmtPlain]int{},
	} {
		want, wantErr := stdjson.Marshal(v)
		got, gotErr := jsoncolor.Marshal(v)
		requireSameError(t, wantErr, gotErr)
		require.Equal(t, string(want), string(got), "%T", v)
	}

	// Decoding stops at the struct, in both: C is left unset.
	in := `{"A":1,"B":{"x":5},"C":3}`
	var want, got holder
	wantErr := stdjson.Unmarshal([]byte(in), &want)
	gotErr := jsoncolor.Unmarshal([]byte(in), &got)
	require.Equal(t, want, got)
	var wantTE, gotTE *stdjson.UnmarshalTypeError
	require.ErrorAs(t, wantErr, &wantTE)
	require.ErrorAs(t, gotErr, &gotTE)
	require.Equal(t, wantErr.Error(), gotErr.Error())
	require.Equal(t, wantTE.Value, gotTE.Value)
	require.Equal(t, wantTE.Type, gotTE.Type)
	require.Equal(t, wantTE.Offset, gotTE.Offset)
	require.Equal(t, wantTE.Struct, gotTE.Struct)
	require.Equal(t, wantTE.Field, gotTE.Field)
	require.Equal(t, wantTE.Err.Error(), gotTE.Err.Error())

	var o omitted
	require.NoError(t, jsoncolor.Unmarshal([]byte(`{"P":null}`), &o))
	require.Error(t, jsoncolor.Unmarshal([]byte(`{"P":{}}`), &o))
}

// requireSameError checks that got is nil exactly when want is, and
// otherwise of the same type, with the same message and, for an
// UnmarshalTypeError, the same Value, Type and Err.
func requireSameError(t *testing.T, want, got error) {
	t.Helper()
	if want == nil {
		require.NoError(t, got)
		return
	}
	require.Error(t, got, "encoding/json: %v", want)
	require.IsType(t, want, got)
	require.Equal(t, want.Error(), got.Error())
	var wantTE, gotTE *stdjson.UnmarshalTypeError
	if errors.As(want, &wantTE) && errors.As(got, &gotTE) {
		require.Equal(t, wantTE.Value, gotTE.Value)
		require.Equal(t, wantTE.Type, gotTE.Type)
		require.Equal(t, wantTE.Err == nil, gotTE.Err == nil, "Err")
		if wantTE.Err != nil {
			require.Equal(t, wantTE.Err.Error(), gotTE.Err.Error())
		}
	}
}
