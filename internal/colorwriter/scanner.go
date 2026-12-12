//go:build goexperiment.jsonv2

package colorwriter

import "fmt"

type tokenKind byte

const (
	whitespace tokenKind = iota
	keyToken
	stringToken
	numberToken
	boolToken
	nullToken
)

type container struct {
	close byte
	key   bool
}

// scanner identifies tokens and keys in JSON text. The producer validates the
// document. The scanner keeps enough state to color it across write boundaries.
type scanner struct {
	stack   []container
	partial tokenKind
	escaped bool
}

// span returns the first token fragment or whitespace run in a nonempty p.
func (s *scanner) span(p []byte) (int, tokenKind, error) {
	kind := s.partial
	switch kind {
	case keyToken, stringToken:
		return s.stringSpan(p, 0), kind, nil
	case numberToken, boolToken, nullToken:
		if n := s.scalarSpan(p); n > 0 {
			return n, kind, nil
		}
	}

	top := len(s.stack) - 1
	ch := p[0]
	switch ch {
	case ' ', '\t', '\r', '\n':
		return spaceSpan(p), whitespace, nil
	case '{':
		s.stack = append(s.stack, container{close: '}', key: true})
		return 1, tokenKind(ch), nil
	case '[':
		s.stack = append(s.stack, container{close: ']'})
		return 1, tokenKind(ch), nil
	case '}', ']':
		if top < 0 || s.stack[top].close != ch {
			return 0, whitespace, fmt.Errorf("json color writer: unexpected %q", ch)
		}
		s.stack = s.stack[:top]
		return 1, tokenKind(ch), nil
	case ',', ':':
		if top < 0 {
			return 0, whitespace, fmt.Errorf("json color writer: unexpected %q", ch)
		}
		s.stack[top].key = ch == ',' && s.stack[top].close == '}'
		return 1, tokenKind(ch), nil
	case '"':
		kind = stringToken
		if top >= 0 && s.stack[top].key {
			kind = keyToken
		}
		s.partial = kind
		return s.stringSpan(p, 1), kind, nil
	case 't', 'f':
		kind = boolToken
	case 'n':
		kind = nullToken
	case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		kind = numberToken
	default:
		return 0, whitespace, fmt.Errorf("json color writer: unexpected %q", ch)
	}
	s.partial = kind
	return s.scalarSpan(p), kind, nil
}

func (s *scanner) stringSpan(p []byte, start int) int {
	for i := start; i < len(p); i++ {
		if s.escaped {
			s.escaped = false
			continue
		}
		switch p[i] {
		case '\\':
			s.escaped = true
		case '"':
			s.partial = whitespace
			return i + 1
		}
	}
	return len(p)
}

func (s *scanner) scalarSpan(p []byte) int {
	for i, ch := range p {
		switch ch {
		case ' ', '\t', '\r', '\n', ',', ':', '[', ']', '{', '}', '"':
			s.partial = whitespace
			return i
		}
	}
	return len(p)
}

func spaceSpan(p []byte) int {
	for i, ch := range p {
		switch ch {
		case ' ', '\t', '\r', '\n':
		default:
			return i
		}
	}
	return len(p)
}
