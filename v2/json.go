// Package json provides the encoding/json/v2 API with terminal colors.
//
// Pass [WithPalette] to [Marshal] or [MarshalWrite] to select terminal
// colors. A palette can distinguish time values, bytes, and values encoded
// by their text method, as in jsoncolor v1.
//
// This package is a development preview: colored output is buffered, and
// its API may change.
package json

import (
	stdjson "encoding/json"
	"encoding/json/jsontext"
	stdjson2 "encoding/json/v2"
	"io"
)

// Marshaler is an interface for producing a JSON value as bytes.
type Marshaler = stdjson2.Marshaler

// MarshalerTo is an interface for encoding a JSON value to a jsontext.Encoder.
type MarshalerTo = stdjson2.MarshalerTo

// Marshalers contains type-specific marshal functions.
type Marshalers = stdjson2.Marshalers

// Unmarshaler is an interface for decoding a JSON value from bytes.
type Unmarshaler = stdjson2.Unmarshaler

// UnmarshalerFrom is an interface for decoding a JSON value from a jsontext.Decoder.
type UnmarshalerFrom = stdjson2.UnmarshalerFrom

// Unmarshalers contains type-specific unmarshal functions.
type Unmarshalers = stdjson2.Unmarshalers

// SemanticError describes an error converting between a Go value and JSON.
type SemanticError = stdjson2.SemanticError

// ErrUnknownName indicates that decoding encountered an unknown object member.
var ErrUnknownName = stdjson2.ErrUnknownName

// Marshal returns the JSON encoding of in, with terminal colors if
// [WithPalette] supplies a palette. See [stdjson2.Marshal].
func Marshal(in any, opts ...Options) ([]byte, error) {
	forwarded, palette := splitOptions(opts)
	if !enabled(palette) {
		return stdjson2.Marshal(in, forwarded...)
	}
	return marshalColored(in, palette, forwarded)
}

// MarshalWrite encodes in as a JSON value and writes it to out, with terminal
// colors if [WithPalette] supplies a palette.
// See [stdjson2.MarshalWrite].
func MarshalWrite(out io.Writer, in any, opts ...Options) error {
	forwarded, palette := splitOptions(opts)
	if !enabled(palette) {
		return stdjson2.MarshalWrite(out, in, forwarded...)
	}
	b, err := marshalColored(in, palette, forwarded)
	if err != nil {
		return err
	}
	// As stdlib does, ignore a short write that reports no error.
	if _, err := out.Write(b); err != nil {
		if legacy, _ := stdjson2.GetOption(stdjson2.JoinOptions(forwarded...), stdjson.ReportErrorsWithLegacySemantics); legacy {
			return err // As stdlib reports it under the legacy semantics.
		}
		return writeError(err)
	}
	return nil
}

// writeError wraps err as stdlib's MarshalWrite does, in jsontext's
// unexported I/O error type, by having a jsontext.Encoder meet it.
func writeError(err error) error {
	return jsontext.NewEncoder(errWriter{err}).WriteToken(jsontext.Null)
}

type errWriter struct{ err error }

func (w errWriter) Write([]byte) (int, error) { return 0, w.err }

// MarshalEncode encodes in as a JSON value on out. Its options apply
// for the duration of this call. Output is plain JSON. See [stdjson2.MarshalEncode].
func MarshalEncode(out *jsontext.Encoder, in any, opts ...Options) error {
	forwarded, _ := splitOptions(opts)
	return stdjson2.MarshalEncode(out, in, forwarded...)
}

// Unmarshal decodes a JSON value from in into out. See [stdjson2.Unmarshal].
func Unmarshal(in []byte, out any, opts ...Options) error {
	forwarded, _ := splitOptions(opts)
	return stdjson2.Unmarshal(in, out, forwarded...)
}

// UnmarshalRead decodes a JSON value from in into out, consuming the reader
// until EOF. See [stdjson2.UnmarshalRead].
func UnmarshalRead(in io.Reader, out any, opts ...Options) error {
	forwarded, _ := splitOptions(opts)
	return stdjson2.UnmarshalRead(in, out, forwarded...)
}

// UnmarshalDecode decodes the next JSON value from in into out.
// Its options apply for the duration of this call. See [stdjson2.UnmarshalDecode].
func UnmarshalDecode(in *jsontext.Decoder, out any, opts ...Options) error {
	forwarded, _ := splitOptions(opts)
	return stdjson2.UnmarshalDecode(in, out, forwarded...)
}

// JoinMarshalers combines type-specific marshal functions in the given order.
func JoinMarshalers(ms ...*Marshalers) *Marshalers { return stdjson2.JoinMarshalers(ms...) }

// MarshalFunc constructs a marshaler that calls fn to produce JSON bytes.
func MarshalFunc[T any](fn func(T) ([]byte, error)) *Marshalers {
	return stdjson2.MarshalFunc(fn)
}

// MarshalToFunc constructs a marshaler that calls fn to encode to a jsontext.Encoder.
func MarshalToFunc[T any](fn func(*jsontext.Encoder, T) error) *Marshalers {
	return stdjson2.MarshalToFunc(fn)
}

// JoinUnmarshalers combines type-specific unmarshal functions in the given order.
func JoinUnmarshalers(us ...*Unmarshalers) *Unmarshalers { return stdjson2.JoinUnmarshalers(us...) }

// UnmarshalFunc constructs an unmarshaler that calls fn with JSON bytes.
func UnmarshalFunc[T any](fn func([]byte, T) error) *Unmarshalers {
	return stdjson2.UnmarshalFunc(fn)
}

// UnmarshalFromFunc constructs an unmarshaler that calls fn to decode from a jsontext.Decoder.
func UnmarshalFromFunc[T any](fn func(*jsontext.Decoder, T) error) *Unmarshalers {
	return stdjson2.UnmarshalFromFunc(fn)
}
