package json

import (
	stdjson2 "encoding/json/v2"
	"slices"
	"sync"
)

// Options configures JSON marshaling and unmarshaling.
type Options = stdjson2.Options

// JoinOptions combines options, with later settings overriding earlier ones.
// It is stdlib's, so on Go 1.27 it panics if given a palette, which stdlib
// doesn't know. Pass a palette to Marshal or MarshalWrite on its own.
func JoinOptions(srcs ...Options) Options { return stdjson2.JoinOptions(srcs...) }

// GetOption looks up an option using its setter. It is stdlib's, so on Go
// 1.27 it panics if opts holds a palette, or if setter is [WithPalette],
// even when opts is nil.
func GetOption[T any](opts Options, setter func(T) Options) (T, bool) {
	return stdjson2.GetOption(opts, setter)
}

// WithPalette selects the palette for Marshal and MarshalWrite. The last
// WithPalette wins, including WithPalette(nil), which disables coloring.
// The option is the palette pointer itself.
//
// On Go 1.27, stdlib panics on an option it doesn't know. So a palette can't
// be given to [JoinOptions], or looked up with [GetOption], and can't be
// passed to the encoding/json/v2 functions themselves. A palette can be
// joined with other options only on a Go toolchain that keeps third-party
// options.
func WithPalette(palette *Palette) Options { return palette }

// Probe the actual toolchain once, since stock Go panics on third-party
// options. The public JoinOptions and GetOption call stdlib directly.
var joinedPaletteLookup = sync.OnceValue(func() func(Options) (*Palette, bool) {
	defer func() { _ = recover() }()
	palette := new(Palette)
	joined := stdjson2.JoinOptions(WithPalette(palette))
	if got, ok := stdjson2.GetOption(joined, WithPalette); !ok || got != palette {
		return nil
	}
	return func(opts Options) (*Palette, bool) {
		return stdjson2.GetOption(opts, WithPalette)
	}
})

func splitOptions(opts []Options) ([]Options, *Palette) {
	if len(opts) == 0 {
		return opts, nil
	}
	return selectPalette(opts, joinedPaletteLookup())
}

// selectPalette reads direct and joined settings in argument order and
// prepares options that can be given to stdlib and user hooks.
func selectPalette(opts []Options, lookup func(Options) (*Palette, bool)) ([]Options, *Palette) {
	var forwarded []Options
	var palette *Palette
	var joinedPalette *Palette
	for i, opt := range opts {
		direct, isPalette := opt.(*Palette)
		if value, ok := opt.(Palette); ok {
			// The embedded Options makes a Palette value an option too.
			direct, isPalette = &value, true
		}
		if isPalette {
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
		forwarded = append(slices.Clip(forwarded), WithPalette(nil))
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
