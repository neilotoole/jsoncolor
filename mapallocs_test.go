package jsoncolor_test

import (
	"encoding"
	"math"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// maNaN is a float key type with MarshalText, so that a map may hold NaN
// keys, which aren't equal to themselves.
type maNaN float64

func (k maNaN) MarshalText() ([]byte, error) {
	return strconv.AppendFloat(nil, float64(k), 'g', -1, 64), nil
}

var _ encoding.TextMarshaler = maNaN(0)

// TestAppend_MapAllocs checks that encoding a map outside the encoder's
// fast paths allocates a few times per map, not per entry: its entries are
// read into slices made once for the map, rather than copied one by one by
// reflect (#100). A key named through MarshalText still costs its name.
func TestAppend_MapAllocs(t *testing.T) {
	type small struct {
		A int
		B string
	}
	const n = 64
	ms := map[string]int{}
	mi := map[int]int{}
	mp := map[string]*small{}
	mst := map[string]small{}
	mu := map[uint8]float64{}
	for i := range n {
		ms["k"+strconv.Itoa(i)] = i
		mi[i] = i
		mp["k"+strconv.Itoa(i)] = &small{A: i}
		mst["k"+strconv.Itoa(i)] = small{A: i, B: "b"}
		mu[uint8(i)] = float64(i)
	}
	mnan := map[maNaN]int{maNaN(math.NaN()): 1, maNaN(math.NaN()): 2, 3: 3}

	tests := []struct {
		name string
		v    any
		// max is the most allocations allowed, sorted or not.
		max float64
	}{
		{"map[string]int", ms, 7},
		{"map[int]int", mi, 7},
		{"map[string]*struct", mp, 7},
		{"map[string]struct", mst, 7},
		{"map[uint8]float64", mu, 7},
		// Each key's MarshalText output and name are memory of their own,
		// and the key is boxed to call the method: three per key, which
		// the 3 keys here keep small.
		{"map[MarshalText]int", mnan, 8 + 3*3},
	}
	for _, tc := range tests {
		for _, flags := range []jsoncolor.AppendFlags{0, jsoncolor.SortMapKeys} {
			t.Run(tc.name+"/"+strconv.Itoa(int(flags)), func(t *testing.T) {
				buf := make([]byte, 0, 1<<16)
				allocs := testing.AllocsPerRun(20, func() {
					if _, err := jsoncolor.Append(buf[:0], tc.v, flags, nil, nil); err != nil {
						t.Fatal(err)
					}
				})
				require.LessOrEqual(t, allocs, tc.max)
			})
		}
	}
}

// BenchmarkEncodeMap measures encoding maps outside the encoder's fast
// paths, of 64 entries, sorted and not, into a reused buffer.
func BenchmarkEncodeMap(b *testing.B) {
	type small struct {
		A int
		B string
	}
	const n = 64
	ms := map[string]int{}
	mi := map[int]int{}
	mp := map[string]*small{}
	mst := map[string]small{}
	for i := range n {
		ms["k"+strconv.Itoa(i)] = i
		mi[i*7919] = i
		mp["k"+strconv.Itoa(i)] = &small{A: i}
		mst["k"+strconv.Itoa(i)] = small{A: i, B: "b"}
	}
	inputs := []struct {
		name string
		v    any
	}{{"string-int", ms}, {"int-int", mi}, {"string-ptr", mp}, {"string-struct", mst}}
	for _, in := range inputs {
		for _, f := range []struct {
			name  string
			flags jsoncolor.AppendFlags
		}{{"unsorted", 0}, {"sorted", jsoncolor.SortMapKeys}} {
			b.Run(in.name+"/"+f.name, func(b *testing.B) {
				b.ReportAllocs()
				buf := make([]byte, 0, 8192)
				for b.Loop() {
					var err error
					buf, err = jsoncolor.Append(buf[:0], in.v, f.flags, nil, nil)
					if err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
