package jsoncolor_test

import (
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// TestDecoder_InputOffsetAfterValue checks that InputOffset reports the
// offset just past the last value decoded, as encoding/json does (#109):
// not the whitespace after it, and not moved by an error. The offsets were
// taken from encoding/json in Go 1.27, which gives the same with one-byte
// reads.
func TestDecoder_InputOffsetAfterValue(t *testing.T) {
	type pair struct{ A int }
	for _, tc := range []struct {
		in   string
		want []int64 // after each Decode, the last returning an error
		err  bool    // the last error is other than io.EOF
		// typeErr is the index of a Decode that fails with a type error,
		// or -1 if none does.
		typeErr int
	}{
		{in: "", want: []int64{0}, typeErr: -1},
		{in: "  ", want: []int64{0}, typeErr: -1},
		{in: "1", want: []int64{1, 1}, typeErr: -1},
		{in: "1 2", want: []int64{1, 3, 3}, typeErr: -1},
		{in: "1   ", want: []int64{1, 1}, typeErr: -1},
		{in: "1\n\n", want: []int64{1, 1}, typeErr: -1},
		{in: "  1", want: []int64{3, 3}, typeErr: -1},
		{in: "1\t\n\r 2", want: []int64{1, 6, 6}, typeErr: -1},
		{in: "{} {}", want: []int64{2, 5, 5}, typeErr: -1},
		{in: `{"A":1} {"A":2}`, want: []int64{7, 15, 15}, typeErr: -1},
		{in: "1 x", want: []int64{1, 1}, err: true, typeErr: -1},
		{in: "1 {", want: []int64{1, 1}, err: true, typeErr: -1},
		{in: "{}  x", want: []int64{2, 2}, err: true, typeErr: -1},
		// A value that fails to decode into the target still counts.
		{in: `{"A":"x"} {"A":1}`, want: []int64{9, 17, 17}, typeErr: 0},
	} {
		for _, oneByte := range []bool{false, true} {
			var r io.Reader = strings.NewReader(tc.in)
			if oneByte {
				r = iotest.OneByteReader(r)
			}
			dec := jsoncolor.NewDecoder(r)
			require.Zero(t, dec.InputOffset(), "%q before Decode", tc.in)
			for i, want := range tc.want {
				var v any = new(any)
				if tc.typeErr >= 0 {
					v = new(pair)
				}
				err := dec.Decode(v)
				last := i == len(tc.want)-1
				switch {
				case i == tc.typeErr:
					var typeErr *jsoncolor.UnmarshalTypeError
					require.ErrorAs(t, err, &typeErr, "%q, Decode %d", tc.in, i)
				case !last:
					require.NoError(t, err, "%q, Decode %d", tc.in, i)
				case tc.err:
					require.Error(t, err, "%q, Decode %d", tc.in, i)
					require.NotErrorIs(t, err, io.EOF)
				default:
					require.ErrorIs(t, err, io.EOF, "%q, Decode %d", tc.in, i)
				}
				require.Equal(t, want, dec.InputOffset(), "%q, one-byte reads %v, after Decode %d", tc.in, oneByte, i)
			}
		}
	}
}

// errWriter fails every write with err, counting the calls.
type errWriter struct {
	err   error
	calls int
}

func (w *errWriter) Write([]byte) (int, error) {
	w.calls++
	return 0, w.err
}

// TestEncoder_ReturnsWriteError checks that Encode returns a failed write's
// error from the call that failed, and from every later call without
// writing again, as encoding/json does (#109). It used to return nil from
// the call that failed.
func TestEncoder_ReturnsWriteError(t *testing.T) {
	w := &errWriter{err: errors.New("write failed")}
	enc := jsoncolor.NewEncoder(w)
	for i := range 3 {
		require.ErrorIs(t, enc.Encode(i), w.err, "call %d", i)
		require.Equal(t, 1, w.calls, "writes after call %d", i)
	}
}
