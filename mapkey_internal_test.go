package jsoncolor

import (
	"reflect"
	"testing"
)

// TestMayBeUnequal checks which map key types may hold a key that isn't
// equal to itself, so that the encoder reads their values with the keys
// rather than by lookup.
func TestMayBeUnequal(t *testing.T) {
	type (
		blankFloat struct {
			ID int
			_  float64
		}
		emptyArray struct {
			ID     int
			Marker [0]float64
		}
		withFloat  struct{ F float32 }
		nested     struct{ W withFloat }
		withAny    struct{ A any }
		withString struct{ S string }
	)
	for _, tt := range []struct {
		v    any
		want bool
	}{
		{float64(0), true},
		{float32(0), true},
		{complex64(0), true},
		{[1]float64{}, true},
		{withFloat{}, true},
		{nested{}, true},
		{withAny{}, true},
		{"", false},
		{0, false},
		{true, false},
		{new(float64), false},
		{[0]float64{}, false},
		{[2]int{}, false},
		{withString{}, false},
		{blankFloat{}, false},
		{emptyArray{}, false},
	} {
		if got := mayBeUnequal(reflect.TypeOf(tt.v)); got != tt.want {
			t.Errorf("mayBeUnequal(%T) = %v, want %v", tt.v, got, tt.want)
		}
	}
	if !mayBeUnequal(reflect.TypeFor[any]()) {
		t.Error("mayBeUnequal(any) = false, want true")
	}
}
