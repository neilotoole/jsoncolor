package json

import (
	"bytes"
	"encoding/json/jsontext"
	stdjson2 "encoding/json/v2"

	"github.com/neilotoole/jsoncolor/internal/colorwriter"
)

// marshalColored uses the preview's buffered color pass while the shared
// encoder gains v2 semantics. The verified marks supply type-aware colors.
func marshalColored(in any, palette *Palette, opts []Options) ([]byte, error) {
	var plain bytes.Buffer
	enc := jsontext.NewEncoder(&plain, opts...)
	// The observer is needed only if a color that follows the Go type
	// differs from String, which the token gets anyway. An unset Time or
	// Bytes means plain, but an unset TextMarshaler means String. Without the
	// observer, stdlib encodes exactly as it would for a plain call.
	var obs *observer
	var err error
	if palette.Time != palette.String || palette.Bytes != palette.String ||
		!palette.TextMarshaler.IsZero() && palette.TextMarshaler != palette.String {
		obs = newObserver(enc, palette)
		err = stdjson2.MarshalEncode(enc, in, obs.options())
	} else {
		err = stdjson2.MarshalEncode(enc, in)
	}
	if err != nil {
		return nil, err
	}
	// jsontext.Encoder ends a top-level value with a newline; Marshal does not.
	b := bytes.TrimSuffix(plain.Bytes(), []byte("\n"))
	var marks map[int]Color
	if obs != nil {
		marks = obs.verify(b)
	}
	var out bytes.Buffer
	out.Grow(len(b) + len(b)/2)
	if err := colorwriter.WriteMarked(colorwriter.New(&out, palette), b, marks); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
