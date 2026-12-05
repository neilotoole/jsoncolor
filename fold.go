// Portions of this file are adapted from Go's encoding/json/v2 (fold.go):
//
// Copyright 2020 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE-GO file.

package jsoncolor

import (
	"unicode"
	"unicode/utf8"
)

// appendFoldedName appends in, folded so that two names fold to the same
// bytes exactly when strings.EqualFold reports them equal. The decoder
// matches an object member to a field in another case by its folded name,
// as Go 1.27's encoding/json does with json/v2's foldName, which also drops
// '_' and '-' but then requires strings.EqualFold, so that, for the old
// API, they must match too.
func appendFoldedName(out, in []byte) []byte {
	for i := 0; i < len(in); {
		if c := in[i]; c < utf8.RuneSelf {
			if 'a' <= c && c <= 'z' {
				c -= 'a' - 'A'
			}
			out = append(out, c)
			i++
			continue
		}
		r, n := utf8.DecodeRune(in[i:])
		out = utf8.AppendRune(out, foldRune(r))
		i += n
	}
	return out
}

// foldRune is a variation on unicode.SimpleFold that returns the same rune
// for all runes in the same fold set: the smallest.
//
// Invariant:
//
//	foldRune(x) == foldRune(y) ⇔ strings.EqualFold(string(x), string(y))
func foldRune(r rune) rune {
	for {
		r2 := unicode.SimpleFold(r)
		if r2 <= r {
			return r2
		}
		r = r2
	}
}
