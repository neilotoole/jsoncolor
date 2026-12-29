package json

import (
	"bytes"
	stdjson2 "encoding/json/v2"
	"reflect"
	"sync"

	"github.com/neilotoole/jsoncolor/internal/colorwriter"
)

// marshalColored uses the preview's buffered color pass while the shared
// encoder gains v2 semantics. The verified marks supply type-aware colors.
func marshalColored(in any, palette *Palette, opts []Options) ([]byte, error) {
	// The observer is needed only if a color that follows the Go type
	// differs from the token's own. An unset Time or Bytes means plain, but
	// an unset TextMarshaler means String. Without the observer, stdlib
	// encodes exactly as it would for a plain call.
	typeColors := palette.Time != palette.String || palette.Bytes != palette.String ||
		!palette.TextMarshaler.IsZero() && palette.TextMarshaler != palette.String
	var obs *observer
	if typeColors || palette.Number != palette.String || palette.Bool != palette.String {
		joined := stdjson2.JoinOptions(opts...)
		caller, _ := stdjson2.GetOption(joined, stdjson2.WithMarshalers)
		stringify, _ := stdjson2.GetOption(joined, stdjson2.StringifyNumbers)
		// A number or bool is quoted under the StringifyNumbers option or a
		// field's string option.
		numbers := (palette.Number != palette.String || palette.Bool != palette.String) &&
			(stringify || mayQuote(reflect.TypeOf(in)))
		if typeColors || numbers {
			obs = &observer{palette: palette, caller: caller, numbers: numbers}
			opts = append(opts[:len(opts):len(opts)], obs.options())
		}
	}

	// Stdlib's MarshalWrite, unlike an Encoder, doesn't end the value with a
	// newline, so the offsets in errors are Marshal's.
	var plain bytes.Buffer
	if err := stdjson2.MarshalWrite(&plain, in, opts...); err != nil {
		return nil, err
	}
	b := plain.Bytes()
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

var mayQuoteCache sync.Map // reflect.Type to bool.

// mayQuote reports whether a value of type t may hold a number or bool that
// a struct field's string option quotes. It reports true where it can't
// tell: an interface, or a type with a MarshalJSONTo method, which can
// encode anything.
func mayQuote(t reflect.Type) bool {
	if t == nil {
		return false
	}
	if v, ok := mayQuoteCache.Load(t); ok {
		return v.(bool) //nolint:forcetypeassert,errcheck // Only bools are stored.
	}
	result := mayQuoteWalk(t, map[reflect.Type]bool{})
	mayQuoteCache.Store(t, result)
	return result
}

func mayQuoteWalk(t reflect.Type, seen map[reflect.Type]bool) bool {
	if seen[t] {
		return false
	}
	seen[t] = true
	switch {
	case implementsAny(t, marshalerToType):
		return true
	case implementsAny(t, marshalerType, textAppenderType, textMarshalerType):
		return false // Its output is opaque.
	}
	switch t.Kind() {
	case reflect.Interface:
		return true
	case reflect.Pointer, reflect.Slice, reflect.Array:
		return mayQuoteWalk(t.Elem(), seen)
	case reflect.Map:
		return mayQuoteWalk(t.Key(), seen) || mayQuoteWalk(t.Elem(), seen)
	case reflect.Struct:
		for i := range t.NumField() {
			sf := t.Field(i)
			if c, ignored, ok := parseField(sf); !ok || !ignored && c.stringTag {
				return true
			}
			if mayQuoteWalk(sf.Type, seen) {
				return true
			}
		}
	}
	return false
}
