//go:build goexperiment.jsonv2

package json

import (
	"bytes"
	"encoding/json/jsontext"
	stdjson "encoding/json/v2"
	"io"

	"github.com/neilotoole/jsoncolor/internal/colorwriter"
)

// ColorMarshaler encodes Go values as colored JSON. It chooses each value's
// color from its Go type as well as from its JSON token, as jsoncolor v1
// does:
//
//   - a time.Time takes the Time color,
//   - a byte slice takes the Bytes color, and
//   - a value encoded through its MarshalText or AppendText method takes the
//     TextMarshaler color, or the String color when TextMarshaler is unset.
//
// Object names take the Key color whatever their Go type. An unset Time or
// Bytes color leaves those values plain, as in v1.
//
// The colors do not depend on the destination, so a ColorMarshaler can write
// to any io.Writer, including a buffered or multi-writer. A nil
// *ColorMarshaler, or one made with a nil palette, writes plain JSON,
// identical to encoding/json/v2's.
//
// A ColorMarshaler is safe for concurrent use. Its methods may be used as
// function values in place of the package-level functions of the same name.
type ColorMarshaler struct {
	palette *Colors
}

// NewColorMarshaler returns a ColorMarshaler that uses a copy of palette.
// Later changes to palette do not affect it. A nil palette writes plain JSON.
func NewColorMarshaler(palette *Colors) *ColorMarshaler {
	if palette == nil {
		return &ColorMarshaler{}
	}
	p := *palette
	return &ColorMarshaler{palette: &p}
}

// Marshal returns the colored JSON encoding of in. The options are those of
// encoding/json/v2 and jsontext, such as jsontext.WithIndent.
// See [stdjson.Marshal].
func (m *ColorMarshaler) Marshal(in any, opts ...Options) ([]byte, error) {
	if m == nil || m.palette == nil {
		return stdjson.Marshal(in, opts...)
	}
	return m.marshal(in, opts)
}

// MarshalWrite encodes in as colored JSON and writes it to out. As with
// encoding/json/v2's MarshalWrite, it writes no trailing newline, and out
// may hold part of the value if encoding fails. (This prototype buffers
// each value and writes nothing on failure.) See [stdjson.MarshalWrite].
func (m *ColorMarshaler) MarshalWrite(out io.Writer, in any, opts ...Options) error {
	if m == nil || m.palette == nil {
		return stdjson.MarshalWrite(out, in, opts...)
	}
	b, err := m.marshal(in, opts)
	if err != nil {
		return err
	}
	n, err := out.Write(b)
	if err == nil && n != len(b) {
		err = io.ErrShortWrite
	}
	return err
}

// marshal encodes in with stdlib while observing the Go types of the values
// it encodes, then colors the result, giving verified marks their type's
// color.
func (m *ColorMarshaler) marshal(in any, opts []Options) ([]byte, error) {
	var plain bytes.Buffer
	enc := jsontext.NewEncoder(&plain, opts...)
	obs := newObserver(enc, m.palette)
	if err := stdjson.MarshalEncode(enc, in, obs.options()); err != nil {
		return nil, err
	}
	// jsontext.Encoder ends a top-level value with a newline; Marshal does not.
	b := bytes.TrimSuffix(plain.Bytes(), []byte("\n"))
	var out bytes.Buffer
	out.Grow(len(b) + len(b)/2)
	if err := colorwriter.WriteMarked(colorwriter.New(&out, m.palette), b, obs.verify(b)); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
