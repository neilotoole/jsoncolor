package jsoncolor_test

import (
	stdjson "encoding/json"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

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
// as before. Go 1.27.4's encoding/json calls it through the pointer, and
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
