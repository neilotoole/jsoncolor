// Portions of this file are adapted from Go's encoding/json/v2 (fields.go):
//
// Copyright 2021 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE-GO file.

package jsoncolor

import (
	"reflect"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// jsonTag is a struct field's json tag, parsed as Go 1.27's encoding/json
// parses it: with json/v2's parseFieldOptions, whose errors the old API
// ignores. Under GOEXPERIMENT=nojsonv2, encoding/json parses tags by its
// older rules, accepting fewer names and no case options, and also chooses
// among fields matching a member in another case in declaration order;
// jsoncolor keeps the default in both (#98).
type jsonTag struct {
	// name is the JSON name the tag gives, if hasName. A name is any text
	// up to the first comma without a backslash, quote or backtick. If
	// there is one of those, the name is the Go identifier that the
	// tag starts with (letters, digits and underscores, the first not a
	// digit), and there is none if the tag does not start with one.
	// Invalid UTF-8 in it is replaced with U+FFFD.
	name    string
	hasName bool

	// ignored reports that the tag is exactly "-".
	ignored bool

	omitEmpty, omitZero, stringify bool

	// caseStrict reports that the tag has case:strict, and not
	// case:ignore: the field is decoded only from a member whose name
	// matches its own exactly, not in another case.
	caseStrict bool

	// embed reports that the tag has json/v2's embed option; see
	// dropEmbedOptions.
	embed bool
}

// dropEmbedOptions applies json/v2's embed option, if the tag has it and
// no name, to a field of type t: like a Go embedded struct, the field
// takes no options. A struct is inlined (see structFieldCandidates), and a
// field of a type that is not inlined is a regular field. Go 1.27 also
// inlines a map with plain string keys or a RawMessage so tagged, as a
// catch-all for members no field matches, which jsoncolor does not do yet
// (#103); a field of such a type keeps its options until it does, so that,
// say, omitempty still leaves out an empty map, as the inlined map would
// add nothing.
func (t *jsonTag) dropEmbedOptions(typ reflect.Type) {
	if !t.embed || t.hasName {
		return
	}
	if typ.Kind() == reflect.Pointer && typ.Name() == "" {
		typ = typ.Elem()
	}
	switch {
	case typ == rawMessageType,
		typ.Kind() == reflect.Map && typ.Key().Kind() == reflect.String && !hasMarshalingMethods(typ.Key()):
		return
	}
	t.omitEmpty, t.omitZero, t.stringify, t.caseStrict = false, false, false, false
}

// parseJSONTag parses tag, the value of a struct field's json tag.
func parseJSONTag(tag string) (t jsonTag) {
	var caseIgnore bool
	defer func() { t.caseStrict = t.caseStrict && !caseIgnore }()

	if tag == "-" {
		t.ignored = true
		return t
	}

	if len(tag) > 0 && !strings.HasPrefix(tag, ",") {
		// Accept almost any unescaped name, reserving comma, backslash
		// and quotes.
		n := len(tag) - len(strings.TrimLeftFunc(tag, func(r rune) bool {
			return !strings.ContainsRune(",\\'\"`", r)
		}))
		name := tag[:n]

		// If the next character is not a comma, the name is malformed.
		ok := true
		if !strings.HasPrefix(tag[n:], ",") && len(name) != len(tag) {
			name, n, ok = consumeTagOption(tag, false)
		}
		if !utf8.ValidString(name) {
			name = string([]rune(name))
		}
		if ok {
			t.name, t.hasName = name, true
		}
		tag = tag[n:]
	}

	// Each option follows a comma; one that does not is consumed as well.
	for len(tag) > 0 {
		if tag[0] == ',' {
			tag = tag[len(","):]
			if len(tag) == 0 {
				break
			}
		}

		opt, n, _ := consumeTagOption(tag, false)
		tag = tag[n:]
		switch opt {
		case "omitempty":
			t.omitEmpty = true
		case "omitzero":
			t.omitZero = true
		case "string":
			t.stringify = true
		case "embed":
			t.embed = true
		case "case", "format":
			// These take a value, consumed here so that it is not taken
			// for an option. A format value is not used (#104).
			if !strings.HasPrefix(tag, ":") {
				break
			}
			tag = tag[len(":"):]
			isFormat := opt == "format"
			val, n, ok := consumeTagOption(tag, isFormat)
			if !ok || (isFormat && val == "") {
				break
			}
			tag = tag[n:]
			if !isFormat {
				switch val {
				case "ignore":
					caseIgnore = true
				case "strict":
					t.caseStrict = true
				}
			}
		}
	}
	return t
}

// consumeTagOption consumes the option at the start of in: a Go
// identifier, or if allowQuoted, a single-quoted string. It returns the
// option, how many bytes it took, and whether it was well formed; if not,
// it takes everything up to the next comma.
func consumeTagOption(in string, allowQuoted bool) (string, int, bool) {
	// Options are comma-separated.
	i := strings.IndexByte(in, ',')
	if i < 0 {
		i = len(in)
	}

	switch r, _ := utf8.DecodeRuneInString(in); {
	case r == '_' || unicode.IsLetter(r):
		n := len(in) - len(strings.TrimLeftFunc(in, isLetterOrDigit))
		return in[:n], n, true
	case r == '\'' && allowQuoted:
		// The grammar is that of a double-quoted Go string literal, but
		// with single quotes as the terminators, since neither backticks
		// nor double quotes can appear verbatim in a struct tag.
		var inEscape bool
		b := []byte{'"'}
		n := len(`'`)
		for len(in) > n {
			r, rn := utf8.DecodeRuneInString(in[n:])
			switch {
			case inEscape:
				if r == '\'' {
					b = b[:len(b)-1] // `\'` becomes `'`
				}
				inEscape = false
			case r == '\\':
				inEscape = true
			case r == '"':
				b = append(b, '\\') // `"` becomes `\"`
			case r == '\'':
				b = append(b, '"')
				n += len(`'`)
				out, err := strconv.Unquote(string(b))
				if err != nil {
					return in[:i], i, false
				}
				return out, n, true
			}
			b = append(b, in[n:][:rn]...)
			n += rn
		}
		return in[:i], i, false
	default:
		return in[:i], i, false
	}
}

func isLetterOrDigit(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r)
}
