package jsoncolor_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// TestUnmarshal_NullPointerToPointer checks that null sets a pointer to
// nil, even a non-nil one to another pointer, as in Go 1.27's
// encoding/json, in both experiment modes. Go's v1 decoder set the
// innermost pointer to nil instead.
func TestUnmarshal_NullPointerToPointer(t *testing.T) {
	newPP := func() **int {
		i := 1
		p := &i
		return &p
	}

	t.Run("field", func(t *testing.T) {
		v := struct{ X **int }{X: newPP()}
		require.NoError(t, jsoncolor.Unmarshal([]byte(`{"X":null}`), &v))
		require.Nil(t, v.X)
	})
	t.Run("field-set-then-null", func(t *testing.T) {
		var v struct{ X **int }
		require.NoError(t, jsoncolor.Unmarshal([]byte(`{"X":0,"X":null}`), &v))
		require.Nil(t, v.X)
	})
	t.Run("field-three-levels", func(t *testing.T) {
		pp := newPP()
		v := struct{ X ***int }{X: &pp}
		require.NoError(t, jsoncolor.Unmarshal([]byte(`{"X":null}`), &v))
		require.Nil(t, v.X)
	})
	t.Run("top", func(t *testing.T) {
		pp := newPP()
		require.NoError(t, jsoncolor.Unmarshal([]byte(`null`), &pp))
		require.Nil(t, pp)
	})
	t.Run("slice-element", func(t *testing.T) {
		v := []**int{newPP()}
		require.NoError(t, jsoncolor.Unmarshal([]byte(`[null]`), &v))
		require.Equal(t, []**int{nil}, v)
	})
	t.Run("interface", func(t *testing.T) {
		// An interface holding a non-nil pointer is decoded through it,
		// so the pointer it points to is set to nil.
		pp := newPP()
		ppp := &pp
		v := struct{ X any }{X: ppp}
		require.NoError(t, jsoncolor.Unmarshal([]byte(`{"X":null}`), &v))
		require.Same(t, ppp, v.X)
		require.Nil(t, *ppp)
	})
}

// TestUnmarshal_NullUnsupportedType checks that null leaves a channel, a
// function or a complex number as it is, as in encoding/json, where any
// other value is an *UnmarshalTypeError.
func TestUnmarshal_NullUnsupportedType(t *testing.T) {
	ch := make(chan int)
	fn := func() {}
	v := struct {
		A chan int
		B func()
		C complex128
		D int
	}{A: ch, B: fn, C: 1i}
	require.NoError(t, jsoncolor.Unmarshal([]byte(`{"A":null,"B":null,"C":null,"D":1}`), &v))
	require.Equal(t, ch, v.A)
	require.NotNil(t, v.B)
	require.Equal(t, 1i, v.C)
	require.Equal(t, 1, v.D)

	var c chan int
	require.NoError(t, jsoncolor.Unmarshal([]byte(`null`), &c))
	require.Nil(t, c)

	var fs []func()
	require.NoError(t, jsoncolor.Unmarshal([]byte(`[null]`), &fs))
	require.Len(t, fs, 1)

	var a [1]chan int
	require.NoError(t, jsoncolor.Unmarshal([]byte(`[null]`), &a))

	var ute *jsoncolor.UnmarshalTypeError
	require.ErrorAs(t, jsoncolor.Unmarshal([]byte(`{"A":1}`), &v), &ute)
}
