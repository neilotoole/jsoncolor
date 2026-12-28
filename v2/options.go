//go:build goexperiment.jsonv2

package json

import (
	stdjson2 "encoding/json/v2"
	"slices"
	"sync"
)

// Options configures JSON marshaling and unmarshaling.
type Options = stdjson2.Options

// JoinOptions combines options, with later settings overriding earlier ones.
func JoinOptions(srcs ...Options) Options { return stdjson2.JoinOptions(srcs...) }

// GetOption looks up an option using its setter.
func GetOption[T any](opts Options, setter func(T) Options) (T, bool) {
	return stdjson2.GetOption(opts, setter)
}

// WithColors selects the palette for Marshal and MarshalWrite. The last
// WithColors wins, including WithColors(nil), which disables coloring.
// The option retains the palette pointer. A palette can be joined with
// other options on Go toolchains that support third-party options.
func WithColors(palette *Colors) Options { return palette }

// Probe the actual toolchain once, since stock Go panics on third-party
// options. The public JoinOptions and GetOption call stdlib directly.
var joinedColorsLookup = sync.OnceValue(func() func(Options) (*Colors, bool) {
	defer func() { _ = recover() }()
	palette := new(Colors)
	joined := stdjson2.JoinOptions(WithColors(palette))
	if got, ok := stdjson2.GetOption(joined, WithColors); !ok || got != palette {
		return nil
	}
	return func(opts Options) (*Colors, bool) {
		return stdjson2.GetOption(opts, WithColors)
	}
})

func splitOptions(opts []Options) ([]Options, *Colors) {
	if len(opts) == 0 {
		return opts, nil
	}
	return selectColors(opts, joinedColorsLookup())
}

// selectColors reads direct and joined settings in argument order and
// prepares options that can be given to stdlib and user hooks.
func selectColors(opts []Options, lookup func(Options) (*Colors, bool)) ([]Options, *Colors) {
	var forwarded []Options
	var palette *Colors
	var joinedPalette *Colors
	for i, opt := range opts {
		if direct, ok := opt.(*Colors); ok {
			if forwarded == nil {
				forwarded = make([]Options, 0, len(opts)-1)
				forwarded = append(forwarded, opts[:i]...)
			}
			palette = direct
			continue
		}
		if forwarded != nil {
			forwarded = append(forwarded, opt)
		}
		if lookup != nil && opt != nil {
			if joined, ok := lookup(opt); ok {
				palette = joined
				joinedPalette = joined
			}
		}
	}
	if forwarded == nil {
		forwarded = opts
	}
	if joinedPalette != nil {
		// Mask the joined palette for hooks. Clip keeps append from writing
		// into the caller's backing array if forwarded still aliases opts.
		forwarded = append(slices.Clip(forwarded), WithColors(nil))
	}
	return forwarded, palette
}

// DefaultOptionsV2 returns the options for the default v2 behavior.
func DefaultOptionsV2() Options { return stdjson2.DefaultOptionsV2() }

// Deterministic requests deterministic marshaling.
func Deterministic(v bool) Options { return stdjson2.Deterministic(v) }

// FormatNilMapAsNull controls whether a nil map encodes as JSON null.
func FormatNilMapAsNull(v bool) Options { return stdjson2.FormatNilMapAsNull(v) }

// FormatNilSliceAsNull controls whether a nil slice encodes as JSON null.
func FormatNilSliceAsNull(v bool) Options { return stdjson2.FormatNilSliceAsNull(v) }

// MatchCaseInsensitiveNames controls relaxed matching of JSON names to struct fields.
func MatchCaseInsensitiveNames(v bool) Options { return stdjson2.MatchCaseInsensitiveNames(v) }

// OmitZeroStructFields controls whether zero struct fields are omitted.
func OmitZeroStructFields(v bool) Options { return stdjson2.OmitZeroStructFields(v) }

// RejectUnknownMembers controls whether decoding rejects unknown object members.
func RejectUnknownMembers(v bool) Options { return stdjson2.RejectUnknownMembers(v) }

// StringifyNumbers controls whether numeric Go values use JSON strings.
func StringifyNumbers(v bool) Options { return stdjson2.StringifyNumbers(v) }

// WithMarshalers specifies type-specific marshal functions.
func WithMarshalers(v *Marshalers) Options { return stdjson2.WithMarshalers(v) }

// WithUnmarshalers specifies type-specific unmarshal functions.
func WithUnmarshalers(v *Unmarshalers) Options { return stdjson2.WithUnmarshalers(v) }
