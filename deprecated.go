package jsoncolor

// This file has the names that were replaced in v0.12.0. Only SetColors has the
// directive that lets "go fix" replace calls to it. If the others had one too,
// Go 1.27's "go fix" would change nothing at all in a package that uses one
// inside a call to another, such as SetColors(DefaultColors()) or
// SetColors(&Colors{}).

// Colors is the former name of [Palette].
//
// Deprecated: Use [Palette].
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
