package jsoncolor_test

import (
	stdjson "encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// decoderBufferSize is the size of the Decoder's first read.
const decoderBufferSize = 32 * 1024

// TestDecoder_NumberAtBufferEnd checks that a number at the top level that
// the end of the Decoder's read buffer splits is decoded whole, as with
// encoding/json. v0.10.1 took the part read so far as a value, and the
// rest as the next: 12345 was decoded as 123, then 45 (#109).
func TestDecoder_NumberAtBufferEnd(t *testing.T) {
	for _, num := range []string{"12345", "-12.5e+3", "0", "1.5", "-0.25E-7", "123456789012345678901234567890"} {
		for split := 1; split <= len(num); split++ {
			for _, after := range []string{"", " 6", "\n[7]", " "} {
				pad := strings.Repeat(" ", decoderBufferSize-split)
				in := pad + num + after

				dec := jsoncolor.NewDecoder(strings.NewReader(in))
				std := stdjson.NewDecoder(strings.NewReader(in))
				for i := 0; ; i++ {
					var got, want any
					err := dec.Decode(&got)
					stdErr := std.Decode(&want)
					if errors.Is(stdErr, io.EOF) {
						require.ErrorIs(t, err, io.EOF, "%q split at %d, value %d", num, split, i)
						break
					}
					require.NoError(t, stdErr)
					require.NoError(t, err, "%q split at %d, value %d", num, split, i)
					require.Equal(t, want, got, "%q split at %d, value %d", num, split, i)
					if i == 0 {
						// As in v0.10.1, the offset is past the whitespace
						// after the value, unless nothing follows it.
						wantOffset := len(pad) + len(num)
						if rest := strings.TrimLeft(after, " \n"); rest != "" {
							wantOffset += len(after) - len(rest)
						}
						require.Equal(t, int64(wantOffset), dec.InputOffset(), "%q split at %d", num, split)
					}
				}
			}
		}
	}
}

// TestDecoder_NumberAtEnd checks that a number that ends the input, read
// in pieces or whole, is decoded, as in v0.10.1.
func TestDecoder_NumberAtEnd(t *testing.T) {
	for _, in := range []string{"1", "123", " 1 2", "[1] 2", "-1.5"} {
		for _, r := range []io.Reader{strings.NewReader(in), &oneByteReader{s: in}} {
			dec := jsoncolor.NewDecoder(r)
			std := stdjson.NewDecoder(strings.NewReader(in))
			for {
				var got, want any
				err := dec.Decode(&got)
				if errors.Is(std.Decode(&want), io.EOF) {
					require.ErrorIs(t, err, io.EOF, in)
					break
				}
				require.NoError(t, err, in)
				require.Equal(t, want, got, in)
			}
		}
	}
}

// oneByteReader returns s a byte at a time.
type oneByteReader struct{ s string }

func (r *oneByteReader) Read(p []byte) (int, error) {
	if r.s == "" {
		return 0, io.EOF
	}
	if len(p) == 0 {
		return 0, nil
	}
	p[0] = r.s[0]
	r.s = r.s[1:]
	return 1, nil
}
