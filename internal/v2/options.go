//go:build goexperiment.jsonv2

package json

import (
	stdjson "encoding/json/v2"

	"github.com/neilotoole/jsoncolor"
)

type Options = stdjson.Options

// colorOptions embeds Options to inherit its method with a stdlib internal
// parameter type. The embedded value holds any stdlib options joined with the
// palette. Only that embedded value can be passed to stdlib.
type colorOptions struct {
	Options
	palette *jsoncolor.Colors
}

// WithColors selects the palette for Marshal and MarshalWrite. A nil palette
// disables coloring. Stdlib functions panic if passed this option or an option
// set joined with it.
func WithColors(palette *jsoncolor.Colors) Options {
	return &colorOptions{palette: palette}
}

func Deterministic(v bool) Options { return stdjson.Deterministic(v) }

// JoinOptions combines options in order. A later setting overrides an earlier
// one, including a nil palette overriding an earlier WithColors.
func JoinOptions(opts ...Options) Options {
	plain, colors := splitOptions(opts)
	joined := stdjson.JoinOptions(plain...)
	if colors == nil {
		return joined
	}
	return &colorOptions{Options: joined, palette: colors.palette}
}

// GetOption looks up a setting, including one set with WithColors.
func GetOption[T any](opts Options, setter func(T) Options) (T, bool) {
	var zero T
	setting := setter(zero)
	colors, hasColors := opts.(*colorOptions)
	if _, wantColors := setting.(*colorOptions); wantColors {
		if !hasColors {
			return zero, false
		}
		return any(colors.palette).(T), true
	}
	if hasColors {
		opts = colors.Options
	}
	return stdjson.GetOption(opts, func(T) Options { return setting })
}

func splitOptions(opts []Options) (plain []Options, colors *colorOptions) {
	for _, opt := range opts {
		if color, ok := opt.(*colorOptions); ok {
			colors = color
			opt = color.Options
		}
		if opt != nil {
			plain = append(plain, opt)
		}
	}
	return plain, colors
}
