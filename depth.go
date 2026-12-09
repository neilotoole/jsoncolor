package jsoncolor

// maxDepth is the most JSON objects and arrays that decoding allows nested
// in each other, as in encoding/json. Without a limit, the recursion of
// parsing and decoding follows the nesting of the input, and input nested
// deeply enough overflows the stack, which ends the process.
const maxDepth = 10000

// maxDepthMessage is the message of the *SyntaxError for input nested more
// than maxDepth deep, as in encoding/json.
const maxDepthMessage = "exceeded max depth"

// depthError returns the *SyntaxError for input nested too deeply, where b
// starts with the '{' or '[' that is one too many. It isn't inlined, so
// that enter, on the decoders' hot path, is.
//
//go:noinline
func depthError(b []byte) error {
	return syntaxError(b, maxDepthMessage)
}

// The decoder's depth, the number of JSON objects and arrays open around
// the value being decoded, is kept in bits of its flags that ParseFlags
// doesn't use, so that the decoder, which is passed by value to every
// decodeFunc, stays one word. The 14 bits hold depths up to 16383, past
// maxDepth+1, the most enter allows.
const (
	decodeDepthShift            = 16
	decodeDepthUnit  ParseFlags = 1 << decodeDepthShift
	decodeDepthMask  ParseFlags = (1<<14 - 1) << decodeDepthShift
)

// decodeReparsed is set in a decoder's flags, after enter, for the members
// of a JSON object or array whose decoder, on an error, parses it again to
// find the input after it and any syntax error in it (see afterError). Each
// of the objects and arrays nested in it that would do the same doesn't:
// the outermost finds the same syntax error, if there is one, since they
// are part of it, and the input it returns replaces theirs. Parsing again
// at every level took time quadratic in the depth.
const decodeReparsed ParseFlags = 1 << 15

// decodeChecked is set in a decoder's flags while decodeInterface decodes a
// value it has parsed, and so checked: the objects and arrays nested in it
// aren't parsed again, neither by decodeInterface nor on an error (see
// afterError). Parsing each nested value again took time quadratic in the
// depth.
const decodeChecked ParseFlags = 1 << 30

// decodeInternalFlags are the bits of a decoder's flags that are its own
// state, which callers of Parse cannot set.
const decodeInternalFlags = decodeDepthMask | decodeReparsed | decodeChecked

// depth returns the number of JSON objects and arrays open around the value
// being decoded.
func (d decoder) depth() int { return int(d.flags&decodeDepthMask) >> decodeDepthShift }

// enter returns the decoder for the members of the JSON object or array
// that b starts, one level deeper than d, failing with the *SyntaxError of
// depthError if that is past maxDepth.
func (d decoder) enter(b []byte) (decoder, error) {
	if d.flags += decodeDepthUnit; d.flags&decodeDepthMask > maxDepth<<decodeDepthShift {
		return d, depthError(b)
	}
	return d, nil
}

// afterError returns the input to return with an error from decoding a
// member of the JSON object or array at the start of input, where b is the
// input where decoding stopped, or a syntax error to return instead.
//
// As jsoncolor always has, the object or array parses itself, to return the
// input after it, or the first syntax error in it, which is returned
// instead of the error from decoding. It doesn't if an object or array
// around it does the same, as it finds the same syntax error (see
// decodeReparsed), or if the value was parsed already (see decodeChecked):
// then it returns b.
func (d decoder) afterError(input, b []byte) ([]byte, error) {
	if d.flags&(decodeReparsed|decodeChecked) != 0 {
		return b, nil
	}
	_, r, err := parseValueAt(input, d.depth())
	return r, err
}
