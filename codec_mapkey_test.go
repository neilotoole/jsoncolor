package jsoncolor_test

import (
	"bytes"
	stdjson "encoding/json"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// ptrTextKey has a MarshalText method on its pointer, so a *ptrTextKey can
// be a map key.
type ptrTextKey struct{ s string }

func (k *ptrTextKey) MarshalText() ([]byte, error) { return []byte(k.s), nil }

// shapeTextKey is pointer-shaped: a struct of one pointer field.
type shapeTextKey struct{ p *string }

func (k shapeTextKey) MarshalText() ([]byte, error) { return []byte(*k.p), nil }

// TestMarshal_PointerShapedTextKey checks that a map whose key is
// pointer-shaped and has a MarshalText method encodes as with
// encoding/json. v0.10.1 read the key's pointer as the key's address,
// which read invalid memory: "fatal error: out of memory", or a nil
// pointer dereference for a nil key.
func TestMarshal_PointerShapedTextKey(t *testing.T) {
	a, b := "a", "b"
	for _, v := range []any{
		map[*ptrTextKey]int{{s: "b"}: 2, {s: "a"}: 1},
		map[*ptrTextKey]int{nil: 1, {s: "a"}: 2},
		map[*ptrTextKey]*ptrTextKey{{s: "a"}: {s: "x"}},
		map[shapeTextKey]int{{p: &b}: 2, {p: &a}: 1},
		struct{ M map[*ptrTextKey]int }{M: map[*ptrTextKey]int{{s: "a"}: 1}},
	} {
		want, err := stdjson.Marshal(v)
		require.NoError(t, err)
		got, err := jsoncolor.Marshal(v)
		require.NoError(t, err)
		require.Equal(t, string(want), string(got))

		// The colored path writes the same, with colors.
		var buf bytes.Buffer
		enc := jsoncolor.NewEncoder(&buf)
		enc.SetColors(jsoncolor.DefaultColors())
		require.NoError(t, enc.Encode(v))
		require.Equal(t, string(want)+"\n", ansiRe.ReplaceAllString(buf.String(), ""))

		want, err = stdjson.MarshalIndent(v, "", "  ")
		require.NoError(t, err)
		got, err = jsoncolor.MarshalIndent(v, "", "  ")
		require.NoError(t, err)
		require.Equal(t, string(want), string(got))
	}
}

// Key types with only one of the text methods.
type (
	marshalOnlyKey    string
	marshalOnlyInt    int
	marshalOnlyStruct struct{ A int }
	unmarshalOnlyKey  string
	unmarshalOnlyInt  int
	unmarshalOnlyObj  struct{ A int }
)

func (marshalOnlyKey) MarshalText() ([]byte, error)    { return []byte("x"), nil }
func (marshalOnlyInt) MarshalText() ([]byte, error)    { return []byte("i"), nil }
func (marshalOnlyStruct) MarshalText() ([]byte, error) { return []byte("s"), nil }
func (k *unmarshalOnlyKey) UnmarshalText(b []byte) error {
	*k = unmarshalOnlyKey("u" + string(b))
	return nil
}

func (k *unmarshalOnlyInt) UnmarshalText([]byte) error { *k = 7; return nil }
func (k *unmarshalOnlyObj) UnmarshalText([]byte) error { k.A = 7; return nil }

// TestMapKey_OneTextMethod checks maps whose key type has only one of
// MarshalText and UnmarshalText. v0.10.1 used both for such a key, and
// calling the missing one panicked with a nil pointer dereference: when
// decoding into a map whose key type has only MarshalText, and when
// encoding one whose key type has only UnmarshalText. Each direction now
// uses the method, if the key type has it, or else the key's kind, as
// encoding/json does. A key of a kind without an encoding of its own, such
// as a struct or a pointer, fails as the key of a map of a type without
// methods does, but, as in v0.10.1, for a map with members only.
func TestMapKey_OneTextMethod(t *testing.T) {
	t.Run("decode", func(t *testing.T) {
		requireDecodeAsStd(t, `{"a":1,"b":2}`, new(map[marshalOnlyKey]int))
		requireDecodeAsStd(t, `{"5":1,"-6":2}`, new(map[marshalOnlyInt]int))
		requireDecodeAsStd(t, `{"a":1}`, new(map[unmarshalOnlyKey]int))

		// A key that isn't a number fails as for a map[int]int.
		want := jsoncolor.Unmarshal([]byte(`{"a":1}`), new(map[int]int))
		require.Error(t, want)
		require.EqualError(t, jsoncolor.Unmarshal([]byte(`{"a":1}`), new(map[marshalOnlyInt]int)), want.Error())

		for _, v := range []any{new(map[marshalOnlyStruct]int), new(map[*ptrTextKey]int)} {
			var ute *jsoncolor.UnmarshalTypeError
			require.ErrorAs(t, jsoncolor.Unmarshal([]byte(`{"a":1}`), v), &ute)
			require.Equal(t, reflect.TypeOf(v).Elem(), ute.Type)
			require.NoError(t, jsoncolor.Unmarshal([]byte(` { } `), v))
			require.NotNil(t, reflect.ValueOf(v).Elem().Interface())
			require.NoError(t, jsoncolor.Unmarshal([]byte(`null`), v))
			require.True(t, reflect.ValueOf(v).Elem().IsNil())
		}

		// Map values are decoded as before.
		m := map[string]map[marshalOnlyKey]int{}
		require.NoError(t, jsoncolor.Unmarshal([]byte(`{"m":{"a":1}}`), &m))
		require.Equal(t, map[string]map[marshalOnlyKey]int{"m": {"a": 1}}, m)
	})

	t.Run("encode", func(t *testing.T) {
		for _, v := range []any{
			map[unmarshalOnlyKey]int{"b": 2, "a": 1},
			map[unmarshalOnlyInt]int{3: 1, 20: 2},
		} {
			want, err := stdjson.Marshal(v)
			require.NoError(t, err)
			got, err := jsoncolor.Marshal(v)
			require.NoError(t, err)
			require.Equal(t, string(want), string(got))
		}

		var ute *jsoncolor.UnsupportedTypeError
		_, err := jsoncolor.Marshal(map[unmarshalOnlyObj]int{{A: 1}: 1})
		require.ErrorAs(t, err, &ute)
		require.Equal(t, reflect.TypeFor[map[unmarshalOnlyObj]int](), ute.Type)
		got, err := jsoncolor.Marshal(map[unmarshalOnlyObj]int(nil))
		require.NoError(t, err)
		require.Equal(t, "null", string(got))
		got, err = jsoncolor.Marshal(map[unmarshalOnlyObj]int{})
		require.NoError(t, err)
		require.Equal(t, "{}", string(got))
	})

	// What v0.10.1 did without crashing doesn't change: a key with
	// MarshalText is written with it, even a key of string kind, which
	// encoding/json writes as its string.
	got, err := jsoncolor.Marshal(map[marshalOnlyKey]int{"a": 1})
	require.NoError(t, err)
	require.Equal(t, `{"x":1}`, string(got))
	got, err = jsoncolor.Marshal(map[marshalOnlyStruct]int{{A: 1}: 1})
	require.NoError(t, err)
	require.Equal(t, `{"s":1}`, string(got))
}

// requireDecodeAsStd requires in to decode into a new value of the type v
// points to as it does with encoding/json.
func requireDecodeAsStd(t *testing.T, in string, v any) {
	t.Helper()
	want := reflect.New(reflect.TypeOf(v).Elem()).Interface()
	require.NoError(t, stdjson.Unmarshal([]byte(in), want))
	require.NoError(t, jsoncolor.Unmarshal([]byte(in), v))
	require.Equal(t, want, v)
}
