//go:build goexperiment.jsonv2

package json

import (
	"bytes"
	"encoding/json/jsontext"
	stdjson2 "encoding/json/v2"

	"github.com/neilotoole/jsoncolor/internal/colorwriter"
)

// marshalColored uses the preview's buffered color pass while the shared
// encoder gains v2 semantics. The verified marks supply type-aware colors.
func marshalColored(in any, palette *Colors, opts []Options) ([]byte, error) {
	var plain bytes.Buffer
	enc := jsontext.NewEncoder(&plain, opts...)
	obs := newObserver(enc, palette)
	if err := stdjson2.MarshalEncode(enc, in, obs.options()); err != nil {
		return nil, err
	}
	// jsontext.Encoder ends a top-level value with a newline; Marshal does not.
	b := bytes.TrimSuffix(plain.Bytes(), []byte("\n"))
	var out bytes.Buffer
	out.Grow(len(b) + len(b)/2)
	if err := colorwriter.WriteMarked(colorwriter.New(&out, palette.writerPalette()), b, obs.verify(b)); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
