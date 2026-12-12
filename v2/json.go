//go:build goexperiment.jsonv2

// Package json provides the encoding/json/v2 API with terminal colors.
//
// The package-level functions forward to encoding/json/v2 and write plain
// JSON. For colored output, use a [ColorMarshaler], which chooses colors from
// each value's Go type as jsoncolor v1 does. A [ColorWriter] colors JSON that
// another producer writes, such as encoding/json/v2 or a jsontext.Encoder, by
// JSON token alone.
package json

import (
	"encoding/json/jsontext"
	stdjson "encoding/json/v2"
	"io"
)

// Marshaler is an interface for producing a JSON value as bytes.
type Marshaler = stdjson.Marshaler

// MarshalerTo is an interface for encoding a JSON value to a jsontext.Encoder.
type MarshalerTo = stdjson.MarshalerTo

// Marshalers contains type-specific marshal functions.
type Marshalers = stdjson.Marshalers

// Unmarshaler is an interface for decoding a JSON value from bytes.
type Unmarshaler = stdjson.Unmarshaler

// UnmarshalerFrom is an interface for decoding a JSON value from a jsontext.Decoder.
type UnmarshalerFrom = stdjson.UnmarshalerFrom

// Unmarshalers contains type-specific unmarshal functions.
type Unmarshalers = stdjson.Unmarshalers

// SemanticError describes an error converting between a Go value and JSON.
type SemanticError = stdjson.SemanticError

// ErrUnknownName indicates that decoding encountered an unknown object member.
var ErrUnknownName = stdjson.ErrUnknownName

// Marshal returns the JSON encoding of in. See [stdjson.Marshal].
func Marshal(in any, opts ...Options) ([]byte, error) {
	return stdjson.Marshal(in, opts...)
}

// MarshalWrite encodes in as a JSON value and writes it to out.
// See [stdjson.MarshalWrite].
func MarshalWrite(out io.Writer, in any, opts ...Options) error {
	return stdjson.MarshalWrite(out, in, opts...)
}

// MarshalEncode encodes in as a JSON value on out. Its options apply
// for the duration of this call. See [stdjson.MarshalEncode].
func MarshalEncode(out *jsontext.Encoder, in any, opts ...Options) error {
	return stdjson.MarshalEncode(out, in, opts...)
}

// Unmarshal decodes a JSON value from in into out. See [stdjson.Unmarshal].
func Unmarshal(in []byte, out any, opts ...Options) error {
	return stdjson.Unmarshal(in, out, opts...)
}

// UnmarshalRead decodes a JSON value from in into out, consuming the reader
// until EOF. See [stdjson.UnmarshalRead].
func UnmarshalRead(in io.Reader, out any, opts ...Options) error {
	return stdjson.UnmarshalRead(in, out, opts...)
}

// UnmarshalDecode decodes the next JSON value from in into out.
// Its options apply for the duration of this call. See [stdjson.UnmarshalDecode].
func UnmarshalDecode(in *jsontext.Decoder, out any, opts ...Options) error {
	return stdjson.UnmarshalDecode(in, out, opts...)
}

// JoinMarshalers combines type-specific marshal functions in the given order.
func JoinMarshalers(ms ...*Marshalers) *Marshalers { return stdjson.JoinMarshalers(ms...) }

// MarshalFunc constructs a marshaler that calls fn to produce JSON bytes.
func MarshalFunc[T any](fn func(T) ([]byte, error)) *Marshalers {
	return stdjson.MarshalFunc(fn)
}

// MarshalToFunc constructs a marshaler that calls fn to encode to a jsontext.Encoder.
func MarshalToFunc[T any](fn func(*jsontext.Encoder, T) error) *Marshalers {
	return stdjson.MarshalToFunc(fn)
}

// JoinUnmarshalers combines type-specific unmarshal functions in the given order.
func JoinUnmarshalers(us ...*Unmarshalers) *Unmarshalers { return stdjson.JoinUnmarshalers(us...) }

// UnmarshalFunc constructs an unmarshaler that calls fn with JSON bytes.
func UnmarshalFunc[T any](fn func([]byte, T) error) *Unmarshalers {
	return stdjson.UnmarshalFunc(fn)
}

// UnmarshalFromFunc constructs an unmarshaler that calls fn to decode from a jsontext.Decoder.
func UnmarshalFromFunc[T any](fn func(*jsontext.Decoder, T) error) *Unmarshalers {
	return stdjson.UnmarshalFromFunc(fn)
}
