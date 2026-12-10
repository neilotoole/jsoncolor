//go:build goexperiment.jsonv2

package jsoncolor_test

import (
	"bytes"
	stdjson "encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// mtoValue and mtoPtr have json/v2's MarshalJSONTo method, with a value and
// a pointer receiver, which writes a small object.
type (
	mtoValue struct{ A, B int }
	mtoPtr   struct{ A, B int }
)

func (v mtoValue) MarshalJSONTo(enc *jsontext.Encoder) error {
	return mtoWrite(enc, v.A, v.B)
}

func (v *mtoPtr) MarshalJSONTo(enc *jsontext.Encoder) error {
	return mtoWrite(enc, v.A, v.B)
}

func mtoWrite(enc *jsontext.Encoder, a, b int) error {
	for _, t := range []jsontext.Token{
		jsontext.BeginObject, jsontext.String("a"), jsontext.Int(int64(a)),
		jsontext.String("b"), jsontext.Int(int64(b)), jsontext.EndObject,
	} {
		if err := enc.WriteToken(t); err != nil {
			return err
		}
	}
	return nil
}

// BenchmarkEncodeMarshalJSONTo measures encoding fields with json/v2's
// MarshalJSONTo method: a slice of 64 structs of two such fields.
func BenchmarkEncodeMarshalJSONTo(b *testing.B) {
	type rec struct {
		V mtoValue
		P mtoPtr
	}
	v := make([]rec, 64)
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

// mtoKind is how an mtoCase's MarshalJSONTo method, with a value receiver,
// behaves.
type mtoKind int

const (
	mtoObject   mtoKind = iota // writes {"a":1,"h":"<&>"}
	mtoFail                    // returns an error of its own
	mtoNothing                 // writes nothing
	mtoTwo                     // writes two values
	mtoBadToken                // writes '}' first, which jsontext rejects
	mtoDecline                 // declines with errors.ErrUnsupported
	mtoDeep                    // writes arrays nested 10,001 deep
)

// mtoCase has a MarshalJSONTo method with a value receiver, which behaves as
// K says.
type mtoCase struct {
	K mtoKind
	N int
}

var errMTO = errors.New("mto failed")

func (c mtoCase) MarshalJSONTo(enc *jsontext.Encoder) error {
	switch c.K {
	case mtoObject:
		return mtoWriteAll(enc, jsontext.BeginObject, jsontext.String("a"), jsontext.Int(int64(c.N)),
			jsontext.String("h"), jsontext.String("<&>"), jsontext.EndObject)
	case mtoFail:
		return errMTO
	case mtoNothing:
		return nil
	case mtoTwo:
		return mtoWriteAll(enc, jsontext.Int(1), jsontext.Int(2))
	case mtoBadToken:
		return enc.WriteToken(jsontext.EndObject)
	case mtoDecline:
		return errors.ErrUnsupported
	case mtoDeep:
		for range 10001 {
			if err := enc.WriteToken(jsontext.BeginArray); err != nil {
				return err
			}
		}
		for range 10001 {
			if err := enc.WriteToken(jsontext.EndArray); err != nil {
				return err
			}
		}
	}
	return nil
}

func mtoWriteAll(enc *jsontext.Encoder, toks ...jsontext.Token) error {
	for _, t := range toks {
		if err := enc.WriteToken(t); err != nil {
			return err
		}
	}
	return nil
}

// MtoEmbed embeds mtoCase, whose value-receiver MarshalJSONTo it promotes.
type MtoEmbed struct{ mtoCase }

// TestMarshal_MarshalJSONToValueMatchesStdlib: a value-receiver
// MarshalJSONTo method, which jsoncolor has encoding/json call through a
// pointer to the value (#162), gives the output and the error that
// encoding/json gives the value itself: at the top level, as a field,
// promoted from an embedded field, in a slice and in a map, with HTML
// escaping on and off. A method that writes the wrong amount or a stray
// token inside an object or array fails as it does for the value alone,
// as before (#90).
func TestMarshal_MarshalJSONToValueMatchesStdlib(t *testing.T) {
	for _, k := range []mtoKind{mtoObject, mtoFail, mtoNothing, mtoTwo, mtoBadToken, mtoDecline, mtoDeep} {
		c := mtoCase{K: k, N: 7}
		values := map[string]any{
			"top":      c,
			"field":    struct{ F mtoCase }{c},
			"pointer":  &struct{ F mtoCase }{c},
			"embedded": MtoEmbed{c},
			"slice":    []mtoCase{c, c},
			"map":      map[string]mtoCase{"k": c},
			"nested":   struct{ A []struct{ F mtoCase } }{[]struct{ F mtoCase }{{c}}},
		}
		for name, v := range values {
			for _, html := range []bool{true, false} {
				t.Run(fmt.Sprintf("%d/%s/html=%v", k, name, html), func(t *testing.T) {
					var want, got bytes.Buffer
					se := stdjson.NewEncoder(&want)
					se.SetEscapeHTML(html)
					wantErr := se.Encode(v)
					if name != "top" && name != "embedded" && (k == mtoTwo || k == mtoBadToken) {
						// jsoncolor runs the method as a value of its own,
						// not in the object or array it's in (#90), so a
						// method writing a wrong amount, or a '}', fails as
						// it does for the value alone.
						wantErr = stdjson.NewEncoder(&want).Encode(c)
					}
					je := jsoncolor.NewEncoder(&got)
					je.SetEscapeHTML(html)
					gotErr := je.Encode(v)
					if wantErr != nil {
						require.Error(t, gotErr)
						require.IsType(t, wantErr, gotErr)
						require.Equal(t, wantErr.Error(), gotErr.Error())
						return
					}
					require.NoError(t, gotErr)
					require.Equal(t, want.String(), got.String())
				})
			}
		}
	}
}

// TestAppend_MarshalJSONToAllocs: encoding a field with a MarshalJSONTo
// method allocates nothing of jsoncolor's own (#162): the standard
// library's output goes to a pooled buffer, with options made once, and a
// value-receiver method's value is passed by pointer, not boxed.
func TestAppend_MarshalJSONToAllocs(t *testing.T) {
	if raceEnabled {
		t.Skip("sync.Pool drops some of what is put in it under the race detector")
	}
	tests := []struct {
		name string
		v    any
	}{
		{"value", &struct{ F mtoValue }{}},
		{"pointer", &struct{ F mtoPtr }{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			buf := make([]byte, 0, 4096)
			allocs := testing.AllocsPerRun(100, func() {
				if _, err := jsoncolor.Append(buf[:0], tc.v, 0, nil, nil); err != nil {
					t.Fatal(err)
				}
			})
			require.Equal(t, 0.0, allocs)
		})
	}
}

// mtoDeclJSON's and mtoDeclText's MarshalJSONTo methods, with value
// receivers, decline, and they have a pointer-receiver MarshalJSON and
// MarshalText for encoding/json to go on to where the value is addressable.
type (
	mtoDeclJSON struct{ A int }
	mtoDeclText struct{ A int }
)

func (mtoDeclJSON) MarshalJSONTo(*jsontext.Encoder) error { return errors.ErrUnsupported }
func (*mtoDeclJSON) MarshalJSON() ([]byte, error)         { return []byte(`"ptr"`), nil }
func (mtoDeclText) MarshalJSONTo(*jsontext.Encoder) error { return errors.ErrUnsupported }
func (*mtoDeclText) MarshalText() ([]byte, error)         { return []byte("ptr-text"), nil }

// TestMarshal_MarshalJSONToDeclineAddressable: where a value-receiver
// MarshalJSONTo declines, encoding/json goes on to a pointer-receiver
// method only for an addressable value, such as one reached through a
// pointer or in a slice, and otherwise encodes the value itself. jsoncolor
// does the same (#162): it passes encoding/json a pointer to an addressable
// value, and the value itself otherwise. Previously it always passed the
// value, and so never called the pointer method.
func TestMarshal_MarshalJSONToDeclineAddressable(t *testing.T) {
	j, x := mtoDeclJSON{1}, mtoDeclText{1}
	values := map[string]any{
		"top value":           j,
		"top pointer":         &j,
		"field of value":      struct{ F mtoDeclJSON }{j},
		"field via pointer":   &struct{ F mtoDeclJSON }{j},
		"slice":               []mtoDeclJSON{j},
		"array via pointer":   &[1]mtoDeclJSON{j},
		"array of value":      [1]mtoDeclJSON{j},
		"map value":           map[string]mtoDeclJSON{"k": j},
		"any holding value":   []any{j},
		"any holding pointer": []any{&j},
		"nested via pointer":  &struct{ A []struct{ F mtoDeclJSON } }{[]struct{ F mtoDeclJSON }{{j}}},
		"text top value":      x,
		"text field via ptr":  &struct{ F mtoDeclText }{x},
		"text field of value": struct{ F mtoDeclText }{x},
		"text slice":          []mtoDeclText{x},
		"text map value":      map[string]mtoDeclText{"k": x},
	}
	for name, v := range values {
		t.Run(name, func(t *testing.T) {
			want, wantErr := stdjson.Marshal(v)
			got, gotErr := jsoncolor.Marshal(v)
			require.Equal(t, wantErr, gotErr)
			require.Equal(t, string(want), string(got))
		})
	}
}

// mtoSide's MarshalJSONTo writes, as a string, what an encoder made with
// the options of the one it's given writes for null.
type mtoSide struct{}

func (mtoSide) MarshalJSONTo(enc *jsontext.Encoder) error {
	var side bytes.Buffer
	if err := jsontext.NewEncoder(&side, enc.Options()).WriteToken(jsontext.Null); err != nil {
		return err
	}
	return enc.WriteToken(jsontext.String(side.String()))
}

// TestMarshal_MarshalJSONToOptions: a MarshalJSONTo method gets an encoder
// with the options encoding/json's Encoder gives it, which, unlike
// json/v2's MarshalWrite, don't leave out the newline after a top-level
// value (#162).
func TestMarshal_MarshalJSONToOptions(t *testing.T) {
	for _, v := range []any{mtoSide{}, []mtoSide{{}}, &struct{ F mtoSide }{}} {
		var want bytes.Buffer
		require.NoError(t, stdjson.NewEncoder(&want).Encode(v))
		got, err := jsoncolor.Marshal(v)
		require.NoError(t, err)
		require.Equal(t, strings.TrimSuffix(want.String(), "\n"), string(got))
	}
}

// mtoOffset's MarshalJSONTo writes null, then fails with the encoder's
// OutputOffset.
type mtoOffset struct{}

func (mtoOffset) MarshalJSONTo(enc *jsontext.Encoder) error {
	if err := enc.WriteToken(jsontext.Null); err != nil {
		return err
	}
	return fmt.Errorf("offset=%d", enc.OutputOffset())
}

// TestMarshal_MarshalJSONToEncoderState: the encoder a MarshalJSONTo method
// gets is encoding/json's Encoder's own, so that what it reports, such as
// OutputOffset, is what encoding/json's does (#162).
func TestMarshal_MarshalJSONToEncoderState(t *testing.T) {
	_, want := stdjson.Marshal(mtoOffset{})
	_, got := jsoncolor.Marshal(mtoOffset{})
	require.Error(t, want)
	require.Equal(t, want.Error(), got.Error())
}
