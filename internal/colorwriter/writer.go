// Package colorwriter prototypes adding terminal colors at the io.Writer boundary.
package colorwriter

import (
	"io"
	"unicode/utf8"

	"github.com/neilotoole/jsoncolor/colors"
)

// Writer colors a stream of JSON values as they are written. Its caller is
// responsible for producing valid JSON and separating successive values.
type Writer struct {
	dst     io.Writer
	palette *colors.Palette
	scanner scanner
	err     error
	rune    [utf8.UTFMax]byte
	runeLen int
}

// New wraps dst with a JSON color writer. A nil palette passes bytes through.
func New(dst io.Writer, palette *colors.Palette) *Writer {
	return &Writer{dst: dst, palette: palette}
}

// WriteMarked writes one complete JSON value through w. A string token that
// starts at a byte offset in marks takes that mark's color in place of the
// palette's String color. An empty mark color leaves the token plain. Marks
// are only honored at a value boundary, so w must not hold a split rune.
func WriteMarked(w *Writer, p []byte, marks map[int]colors.Color) error {
	if len(marks) == 0 || w.palette == nil || w.runeLen != 0 {
		_, err := w.Write(p)
		return err
	}
	if w.err != nil {
		return w.err
	}
	_, w.err = w.writeTokens(p, marks)
	return w.err
}

// Reset clears the scanner and any write error after an abandoned value.
// It leaves recovery of any bytes already written to the caller.
func (w *Writer) Reset() {
	w.scanner = scanner{stack: w.scanner.stack[:0]}
	w.err = nil
	w.runeLen = 0
}

// Write colors JSON token fragments, preserving the input bytes and whitespace.
// A successful write closes any style it opens. A split UTF-8 rune is held
// until complete so that escape codes cannot split the rune on output.
func (w *Writer) Write(p []byte) (int, error) {
	if w.err != nil {
		return 0, w.err
	}
	if len(p) == 0 {
		return 0, nil
	}
	n, err := w.write(p)
	w.err = err
	return n, err
}

func (w *Writer) write(p []byte) (int, error) {
	if w.palette == nil {
		return writeBytes(w.dst, p)
	}
	consumed := 0
	if w.runeLen != 0 {
		prior := w.runeLen
		for consumed < len(p) && !utf8.FullRune(w.rune[:w.runeLen]) {
			w.rune[w.runeLen] = p[consumed]
			w.runeLen++
			consumed++
		}
		if !utf8.FullRune(w.rune[:w.runeLen]) {
			return consumed, nil
		}
		if n, err := w.writeTokens(w.rune[:w.runeLen], nil); err != nil {
			return max(0, n-prior), err
		}
		w.runeLen = 0
		p = p[consumed:]
	}

	end := completeUTF8Prefix(p)
	n, err := w.writeTokens(p[:end], nil)
	if err != nil {
		return consumed + n, err
	}
	w.runeLen = copy(w.rune[:], p[end:])
	return consumed + len(p), nil
}

func completeUTF8Prefix(p []byte) int {
	for i := len(p) - 1; i >= max(0, len(p)-utf8.UTFMax); i-- {
		if utf8.RuneStart(p[i]) {
			if !utf8.FullRune(p[i:]) {
				return i
			}
			break
		}
	}
	return len(p)
}

func (w *Writer) writeTokens(p []byte, marks map[int]colors.Color) (int, error) {
	for offset := 0; offset < len(p); {
		length, kind, err := w.scanner.span(p[offset:])
		if err != nil {
			return offset, err
		}
		color := w.color(kind)
		if kind == stringToken {
			if marked, ok := marks[offset]; ok {
				color = marked
			}
		}
		n, err := w.writeSpan(p[offset:offset+length], color)
		offset += n
		if err != nil {
			return offset, err
		}
	}
	return len(p), nil
}

func (w *Writer) writeSpan(p []byte, color colors.Color) (int, error) {
	if color.IsZero() {
		return writeBytes(w.dst, p)
	}
	if err := writeString(w.dst, color.Prefix()); err != nil {
		return 0, err
	}
	n, err := writeBytes(w.dst, p)
	if err != nil {
		return n, err
	}
	err = writeString(w.dst, color.Suffix())
	return n, err
}

func writeString(w io.Writer, s string) error {
	if s == "" {
		return nil // an empty suffix writes nothing
	}
	_, err := writeBytes(w, []byte(s))
	return err
}

func writeBytes(w io.Writer, p []byte) (int, error) {
	n, err := w.Write(p)
	if err == nil && n != len(p) {
		return n, io.ErrShortWrite
	}
	return n, err
}

func (w *Writer) color(kind tokenKind) colors.Color {
	var punctuation colors.Color
	switch kind {
	case whitespace:
		return colors.Color{}
	case keyToken:
		return w.palette.Key
	case stringToken:
		return w.palette.String
	case numberToken:
		return w.palette.Number
	case boolToken:
		return w.palette.Bool
	case nullToken:
		return w.palette.Null
	case '[', ']':
		punctuation = w.palette.Brackets
	case '{', '}':
		punctuation = w.palette.Braces
	case ',':
		punctuation = w.palette.Comma
	case ':':
		punctuation = w.palette.Colon
	}
	if !punctuation.IsZero() {
		return punctuation
	}
	return w.palette.Punc
}
