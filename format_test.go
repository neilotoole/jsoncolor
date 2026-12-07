package jsoncolor_test

import (
	"bytes"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// TestFormatOptionFails checks, whatever the jsonv2 experiment setting,
// that a struct with a field tagged with json/v2's format option fails to
// encode and to decode from an object, as in Go 1.27's encoding/json by
// default (#104), and that null still decodes.
func TestFormatOptionFails(t *testing.T) {
	type inner struct {
		Y int `json:"y,omitempty,format:RFC3339"`
	}
	type outer struct {
		X int
		inner
	}
	const msg = "Go struct field Y has unsupported `format` tag option"

	b, err := jsoncolor.Marshal(outer{})
	require.Nil(t, b)
	var uve *jsoncolor.UnsupportedValueError
	require.ErrorAs(t, err, &uve)
	require.Equal(t, msg, uve.Str)
	require.EqualError(t, err, "json: unsupported value: "+msg)

	var buf bytes.Buffer
	enc := jsoncolor.NewEncoder(&buf)
	enc.SetColors(jsoncolor.DefaultColors())
	enc.SetIndent("", "  ")
	require.ErrorAs(t, enc.Encode([]any{1, outer{}}), &uve)
	require.Empty(t, buf.String())

	var v outer
	err = jsoncolor.Unmarshal([]byte(`{"X":1}`), &v)
	var ute *jsoncolor.UnmarshalTypeError
	require.ErrorAs(t, err, &ute)
	require.Equal(t, "object", ute.Value)
	require.Equal(t, reflect.TypeFor[inner](), ute.Type)
	require.EqualError(t, err, "json: cannot unmarshal object into Go value of type jsoncolor_test.inner: "+msg)
	require.Equal(t, outer{}, v)

	// The decoder skips the object, so the next value is read.
	dec := jsoncolor.NewDecoder(bytes.NewReader([]byte(`{"X":{"a":[1]}} 7`)))
	require.ErrorAs(t, dec.Decode(&v), &ute)
	var n int
	require.NoError(t, dec.Decode(&n))
	require.Equal(t, 7, n)

	p := &outer{}
	require.NoError(t, jsoncolor.Unmarshal([]byte(`null`), &p))
	require.Nil(t, p)

	// An empty format, or one on a field with embed and no name, is
	// discarded.
	type discarded struct {
		A int `json:"a,format:"`
		B int `json:",format:x,embed"`
	}
	b, err = jsoncolor.Marshal(discarded{A: 1, B: 2})
	require.NoError(t, err)
	require.Equal(t, `{"a":1,"B":2}`, string(b))
}
