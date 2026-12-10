//go:build goexperiment.jsonv2

package jsoncolor_test

import (
	stdjson "encoding/json"
	"encoding/json/jsontext"
	"strconv"
	"strings"
	"testing"

	"github.com/neilotoole/jsoncolor"
)

// ubmFrom has json/v2's UnmarshalJSONFrom method, which only reads its
// value, so that a benchmark measures the call.
type ubmFrom struct{ N int }

func (u *ubmFrom) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	v, err := dec.ReadValue()
	u.N = len(v)
	return err
}

// BenchmarkUnmarshalJSONFrom measures values decoded through
// UnmarshalJSONFrom, against encoding/json: 100 slice elements, numbers,
// objects, or strings of 100 bytes.
func BenchmarkUnmarshalJSONFrom(b *testing.B) {
	var nums, objs, strs []string
	for i := range 100 {
		nums = append(nums, strconv.Itoa(i))
		objs = append(objs, `{"a":`+strconv.Itoa(i)+`,"b":"s`+strconv.Itoa(i)+`"}`)
		strs = append(strs, `"`+strings.Repeat("s", 98)+`"`)
	}
	inputs := []struct {
		name string
		in   []byte
	}{
		{"numbers", []byte("[" + strings.Join(nums, ",") + "]")},
		{"objects", []byte("[" + strings.Join(objs, ",") + "]")},
		{"long-strings", []byte("[" + strings.Join(strs, ",") + "]")},
	}
	for _, in := range inputs {
		for _, lib := range []struct {
			name      string
			unmarshal func([]byte, any) error
		}{
			{"jsoncolor", jsoncolor.Unmarshal},
			{"stdlib", stdjson.Unmarshal},
		} {
			b.Run(in.name+"/"+lib.name, func(b *testing.B) {
				b.ReportAllocs()
				var v []ubmFrom
				for b.Loop() {
					if err := lib.unmarshal(in.in, &v); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
