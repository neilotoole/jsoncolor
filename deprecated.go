package jsoncolor

// This file has the names that were replaced in v0.12.0. "go fix" replaces
// those with a go:fix directive in the code that uses them. DefaultColors
// doesn't have one, because Go 1.27's "go fix" changes nothing in a file where
// one such call is an argument of another, as in SetColors(DefaultColors()).

// Colors is the former name of [Palette].
//
// Deprecated: Use [Palette].
//
//go:fix inline
type Colors = Palette

// DefaultColors is the former name of [DefaultPalette].
//
// Deprecated: Use [DefaultPalette].
func DefaultColors() *Palette { return DefaultPalette() }

// SetColors is the former name of [Encoder.SetPalette].
//
// Deprecated: Use [Encoder.SetPalette].
//
//go:fix inline
func (enc *Encoder) SetColors(c *Palette) { enc.SetPalette(c) }
