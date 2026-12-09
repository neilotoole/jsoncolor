package jsoncolor_test

import (
	"bytes"
	stdjson "encoding/json"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// Types whose IsZero method the omitzero option calls.
type (
	zeroVal  struct{ N int }
	zeroPtr  struct{ N int }
	zeroIfc  interface{ IsZero() bool }
	zeroOdd  int // zero when odd, to tell IsZero from the zero value
	zeroNone struct {
		A int
		B string
	}
)

func (z zeroVal) IsZero() bool  { return z.N == 1 }
func (z *zeroPtr) IsZero() bool { return z.N == 1 }
func (z zeroOdd) IsZero() bool  { return z%2 == 1 }

type omitZeroAll struct {
	Int     int                `json:",omitzero"`
	Str     string             `json:",omitzero"`
	Float   float64            `json:",omitzero"`
	Ptr     *int               `json:",omitzero"`
	Slice   []int              `json:",omitzero"`
	Map     map[string]int     `json:",omitzero"`
	Struct  zeroNone           `json:",omitzero"`
	Empty   struct{}           `json:",omitzero"`
	Array   [2]int             `json:",omitzero"`
	Any     any                `json:",omitzero"`
	Time    time.Time          `json:",omitzero"`
	Val     zeroVal            `json:",omitzero"`
	PtrRecv zeroPtr            `json:",omitzero"`
	ValPtr  *zeroVal           `json:",omitzero"`
	PtrPtr  *zeroPtr           `json:",omitzero"`
	Ifc     zeroIfc            `json:",omitzero"`
	Odd     zeroOdd            `json:",omitzero"`
	Both    []int              `json:",omitempty,omitzero"`
	BothOdd zeroOdd            `json:",omitempty,omitzero"`
	Quoted  int                `json:",string,omitzero"`
	Raw     stdjson.RawMessage `json:",omitzero"`
	Plain   int
}

// TestMarshal_OmitZero checks the omitzero option against encoding/json,
// which has had it since Go 1.24. v0.10.1 ignored the option, and wrote
// every such field.
func TestMarshal_OmitZero(t *testing.T) {
	one, nilZeroVal, nilZeroPtr := 1, (*zeroVal)(nil), (*zeroPtr)(nil)
	loc := time.FixedZone("X", 3600)
	// The colored encoder escapes colors into a field with the string
	// option, as v0.10.1 does (#94), so these cases skip it.
	noColor := map[string]bool{"set": true}
	testCases := []struct {
		name string
		v    any
	}{
		{"zero", omitZeroAll{}},
		{"zero-pointer", &omitZeroAll{}},
		{"set", omitZeroAll{
			Int: 1, Str: "s", Float: 1.5, Ptr: &one, Slice: []int{}, Map: map[string]int{},
			Struct: zeroNone{A: 1}, Array: [2]int{0, 1}, Any: 0, Time: time.Unix(0, 0),
			Val: zeroVal{N: 2}, PtrRecv: zeroPtr{N: 2}, ValPtr: &zeroVal{N: 2}, PtrPtr: &zeroPtr{N: 2},
			Ifc: zeroVal{N: 2}, Odd: 2, Both: []int{1}, BothOdd: 2, Quoted: 5, Raw: stdjson.RawMessage(`[]`), Plain: 1,
		}},
		{"is-zero-methods", omitZeroAll{
			Val: zeroVal{N: 1}, PtrRecv: zeroPtr{N: 1}, ValPtr: &zeroVal{N: 1}, PtrPtr: &zeroPtr{N: 1},
			Ifc: zeroVal{N: 1}, Odd: 1, BothOdd: 1,
		}},
		{"zero-value-not-is-zero", omitZeroAll{Odd: 0, BothOdd: 0, Val: zeroVal{N: 0}}},
		{"empty-not-zero", omitZeroAll{Slice: []int{}, Map: map[string]int{}, Both: []int{}}},
		{"negative-zero-and-nan", omitZeroAll{Float: math.Copysign(0, -1)}},
		{"time-in-zone", omitZeroAll{Time: time.Time{}.In(loc)}},
		{"time-at-zero-in-zone", omitZeroAll{Time: time.Date(1, 1, 1, 0, 0, 0, 0, loc)}},
		{"interface-holding-nil-pointer", omitZeroAll{Ifc: nilZeroVal, Any: nilZeroPtr}},
		{"interface-holding-pointer", omitZeroAll{Ifc: &zeroVal{N: 1}, Any: &zeroVal{N: 1}}},
		{"in-map", map[string]omitZeroAll{"a": {PtrRecv: zeroPtr{N: 1}, Val: zeroVal{N: 1}}, "b": {Int: 1}}},
		{"in-slice", []omitZeroAll{{PtrRecv: zeroPtr{N: 1}}, {PtrRecv: zeroPtr{N: 2}}}},
		{"in-interface", []any{omitZeroAll{PtrRecv: zeroPtr{N: 1}}}},
		{"embedded", struct {
			omitZeroAll
			X int `json:",omitzero"`
		}{}},
		{"embedded-pointer", struct {
			*omitZeroAll
			X int `json:",omitzero"`
		}{omitZeroAll: &omitZeroAll{Int: 1}}},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			want, err := stdjson.Marshal(tc.v)
			require.NoError(t, err)
			got, err := jsoncolor.Marshal(tc.v)
			require.NoError(t, err)
			require.Equal(t, string(want), string(got))

			want, err = stdjson.MarshalIndent(tc.v, "", "  ")
			require.NoError(t, err)
			got, err = jsoncolor.MarshalIndent(tc.v, "", "  ")
			require.NoError(t, err)
			require.Equal(t, string(want), string(got))

			if noColor[tc.name] {
				return
			}
			var buf bytes.Buffer
			enc := jsoncolor.NewEncoder(&buf)
			enc.SetColors(jsoncolor.DefaultColors())
			require.NoError(t, enc.Encode(tc.v))
			var stdBuf bytes.Buffer
			require.NoError(t, stdjson.NewEncoder(&stdBuf).Encode(tc.v))
			require.Equal(t, stdBuf.String(), ansiRe.ReplaceAllString(buf.String(), ""))
		})
	}
}

// TestMarshal_OmitZeroNaN checks that NaN, which isn't zero, isn't omitted,
// and so fails, as in encoding/json.
func TestMarshal_OmitZeroNaN(t *testing.T) {
	v := omitZeroAll{Float: math.NaN()}
	_, err := stdjson.Marshal(v)
	require.Error(t, err)
	var uve *jsoncolor.UnsupportedValueError
	_, err = jsoncolor.Marshal(v)
	require.ErrorAs(t, err, &uve)
}

type embedZ struct{ Q int }

func (e embedZ) IsZero() bool { return e.Q == 0 }

// TestMarshal_OmitZeroUnexportedEmbedded checks an unexported embedded
// struct given a JSON name and tagged omitzero, whose type has IsZero.
// encoding/json panics before Go 1.27, as it can't call the method on an
// unexported field, and drops the field in Go 1.27. jsoncolor calls the
// method, omits the field when it reports true, and otherwise writes it
// under its name, as v0.10.1 did.
func TestMarshal_OmitZeroUnexportedEmbedded(t *testing.T) {
	type S struct {
		embedZ `json:"e,omitzero"`
		R      int
	}
	got, err := jsoncolor.Marshal(S{R: 1})
	require.NoError(t, err)
	require.Equal(t, `{"R":1}`, string(got))

	got, err = jsoncolor.Marshal(S{embedZ: embedZ{Q: 2}, R: 1})
	require.NoError(t, err)
	require.Equal(t, `{"e":{"Q":2},"R":1}`, string(got))
}

// TestUnmarshal_OmitZero checks that the option changes nothing when
// decoding.
func TestUnmarshal_OmitZero(t *testing.T) {
	in := `{"Int":1,"Str":"s","Odd":3,"Quoted":"5","PtrRecv":{"N":1}}`
	var got, want omitZeroAll
	require.NoError(t, jsoncolor.Unmarshal([]byte(in), &got))
	require.NoError(t, stdjson.Unmarshal([]byte(in), &want))
	require.Equal(t, want, got)
}
