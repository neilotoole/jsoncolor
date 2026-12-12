//go:build goexperiment.jsonv2

// Package json prototypes a color option for the encoding/json/v2 API.
package json

import (
	"encoding/json/jsontext"
	stdjson "encoding/json/v2"
	"errors"
	"io"
)

func Marshal(v any, opts ...Options) ([]byte, error) {
	plain, colors := splitOptions(opts)
	return marshal(v, plain, colors)
}

func marshal(v any, plain []Options, colors *colorOptions) ([]byte, error) {
	b, err := stdjson.Marshal(v, plain...)
	if err != nil || colors == nil || colors.palette == nil {
		return b, err
	}
	return colorize(b, colors.palette)
}

func MarshalWrite(w io.Writer, v any, opts ...Options) error {
	plain, colors := splitOptions(opts)
	if colors == nil || colors.palette == nil {
		return stdjson.MarshalWrite(w, v, plain...)
	}
	// Buffer colored writes for the API prototype.
	b, err := marshal(v, plain, colors)
	if err != nil {
		return err
	}
	n, err := w.Write(b)
	if err == nil && n != len(b) {
		return io.ErrShortWrite
	}
	return err
}

// MarshalEncode encodes to a caller-owned stdlib encoder. It returns an error
// if WithColors enables a palette on the call. The encoder's writer can add
// color to the output.
func MarshalEncode(enc *jsontext.Encoder, v any, opts ...Options) error {
	plain, colors := splitOptions(opts)
	if colors != nil && colors.palette != nil {
		return errors.New("json: WithColors cannot be used with MarshalEncode")
	}
	return stdjson.MarshalEncode(enc, v, plain...)
}

func Unmarshal(b []byte, v any, opts ...Options) error {
	plain, _ := splitOptions(opts)
	return stdjson.Unmarshal(b, v, plain...)
}

func UnmarshalRead(r io.Reader, v any, opts ...Options) error {
	plain, _ := splitOptions(opts)
	return stdjson.UnmarshalRead(r, v, plain...)
}

func UnmarshalDecode(dec *jsontext.Decoder, v any, opts ...Options) error {
	plain, _ := splitOptions(opts)
	return stdjson.UnmarshalDecode(dec, v, plain...)
}
