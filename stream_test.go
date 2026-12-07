package jsoncolor_test

import (
	"errors"
	"io"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// The size of the Decoder's first read, a buffer boundary in its input.
const decoderBufferSize = 32768

// TestDecoder_InputOffsetAfterValue checks that InputOffset reports the
// offset just past the last value decoded, as encoding/json does (#109):
// not the whitespace after it, and not moved by an error. It also checks
// that Buffered starts there. The offsets are fixed here, taken from
// encoding/json in Go 1.27, which gives the same with one-byte reads;
// TestDecoder_StreamMatchesStdlib compares many of the same inputs with
// encoding/json directly, under the jsonv2 experiment.
func TestDecoder_InputOffsetAfterValue(t *testing.T) {
	type pair struct{ A int }
	spaces := strings.Repeat(" ", decoderBufferSize)
	for _, tc := range []struct {
		name string // if not the input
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
		// Whitespace at the end of the first buffer, or filling it.
		{
			name: "newline-at-buffer-end", in: `"` + strings.Repeat("a", decoderBufferSize-3) + "\"\n2",
			want: []int64{decoderBufferSize - 1, decoderBufferSize + 1, decoderBufferSize + 1}, typeErr: -1,
		},
		{
			name: "buffer-of-spaces", in: spaces + "1",
			want: []int64{decoderBufferSize + 1, decoderBufferSize + 1}, typeErr: -1,
		},
		{
			name: "spaces-past-buffers", in: "1" + spaces + spaces + "2",
			want: []int64{1, 2*decoderBufferSize + 2, 2*decoderBufferSize + 2}, typeErr: -1,
		},
	} {
		name := tc.name
		if name == "" {
			name = strconv.Quote(tc.in)
		}
		for _, oneByte := range []bool{false, true} {
			var r io.Reader = strings.NewReader(tc.in)
			if oneByte {
				r = iotest.OneByteReader(r)
			}
			dec := jsoncolor.NewDecoder(r)
			require.Zero(t, dec.InputOffset(), "%s before Decode", name)
			for i, want := range tc.want {
				msg := name + ", one-byte reads " + strconv.FormatBool(oneByte) + ", Decode " + strconv.Itoa(i)
				var v any = new(any)
				if tc.typeErr >= 0 {
					v = new(pair)
				}
				err := dec.Decode(v)
				last := i == len(tc.want)-1
				switch {
				case i == tc.typeErr:
					var typeErr *jsoncolor.UnmarshalTypeError
					require.ErrorAs(t, err, &typeErr, msg)
				case !last:
					require.NoError(t, err, msg)
				case tc.err:
					require.Error(t, err, msg)
					require.NotErrorIs(t, err, io.EOF, msg)
				default:
					require.ErrorIs(t, err, io.EOF, msg)
				}
				off := dec.InputOffset()
				require.Equal(t, want, off, msg)
				buffered, err := io.ReadAll(dec.Buffered())
				require.NoError(t, err, msg)
				require.True(t, strings.HasPrefix(tc.in[off:], string(buffered)), "%s: Buffered doesn't start at InputOffset", msg)
			}
		}
	}
}

// TestDecoder_NumberAtBufferEnd checks that a top-level number split by the
// end of the Decoder's buffer is decoded whole, as encoding/json does.
// Previously the part in the buffer was decoded as one value and the rest
// as the next.
func TestDecoder_NumberAtBufferEnd(t *testing.T) {
	for _, num := range []string{"12", "-12", "1.25", "1e5", "-0.5E-3", "123456789"} {
		want, err := strconv.ParseFloat(num, 64)
		require.NoError(t, err)
		// Split the number after each of its bytes but the last, with and
		// without a value after it.
		for split := 1; split < len(num); split++ {
			for _, after := range []string{"", " 7", "\n"} {
				in := strings.Repeat(" ", decoderBufferSize-split) + num + after
				for _, oneByte := range []bool{false, true} {
					msg := num + " split after " + strconv.Itoa(split) + ", then " + strconv.Quote(after) + ", one-byte reads " + strconv.FormatBool(oneByte)
					var r io.Reader = strings.NewReader(in)
					if oneByte {
						r = iotest.OneByteReader(r)
					}
					dec := jsoncolor.NewDecoder(r)
					var v any
					require.NoError(t, dec.Decode(&v), msg)
					require.Equal(t, want, v, msg)
					require.Equal(t, int64(len(in)-len(after)), dec.InputOffset(), msg)
					if after == " 7" {
						require.NoError(t, dec.Decode(&v), msg)
						require.Equal(t, 7.0, v, msg)
					}
					require.ErrorIs(t, dec.Decode(&v), io.EOF, msg)
				}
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

// spaceReader returns n spaces.
type spaceReader struct{ n int }

func (r *spaceReader) Read(p []byte) (int, error) {
	if r.n == 0 {
		return 0, io.EOF
	}
	k := min(len(p), r.n)
	for i := range k {
		p[i] = ' '
	}
	r.n -= k
	return k, nil
}

// TestDecoder_LongWhitespaceBoundedMemory checks that a long run of
// whitespace between values doesn't grow the Decoder's buffer, while
// InputOffset still counts it. (encoding/json buffers all of it.)
func TestDecoder_LongWhitespaceBoundedMemory(t *testing.T) {
	const run = 64 << 20
	dec := jsoncolor.NewDecoder(io.MultiReader(strings.NewReader("1"), &spaceReader{n: run}, strings.NewReader("2")))
	var v any
	require.NoError(t, dec.Decode(&v))
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	require.NoError(t, dec.Decode(&v))
	runtime.ReadMemStats(&after)
	require.Equal(t, 2.0, v)
	require.Equal(t, int64(1+run+1), dec.InputOffset())
	require.Less(t, after.TotalAlloc-before.TotalAlloc, uint64(run/8), "bytes allocated decoding past the whitespace")
}

// noRefillReader models an open stream whose next bytes have not arrived.
// Fail instead of blocking if Decode asks for them unnecessarily.
type noRefillReader struct {
	input string
	reads int
}

var errUnexpectedRefill = errors.New("unexpected read from an open stream")

func (r *noRefillReader) Read(p []byte) (int, error) {
	r.reads++
	if r.reads > 1 {
		return 0, errUnexpectedRefill
	}
	return copy(p, r.input), nil
}

func TestDecoder_ReturnsWithoutRefilling(t *testing.T) {
	for _, tc := range []struct {
		in     string
		want   any
		syntax bool
	}{
		{in: `{}`, want: map[string]any{}},
		{in: `[1,2]`, want: []any{float64(1), float64(2)}},
		{in: `"hello"`, want: "hello"},
		{in: `true`, want: true},
		{in: `false`, want: false},
		{in: `null`},
		{in: "12 ", want: float64(12)},
		{in: `[1 x`, syntax: true},
		{in: `{ 1`, syntax: true},
		{in: `{"a":1,2`, syntax: true},
	} {
		t.Run(strconv.Quote(tc.in), func(t *testing.T) {
			r := &noRefillReader{input: tc.in}
			dec := jsoncolor.NewDecoder(r)
			var v any
			err := dec.Decode(&v)
			if tc.syntax {
				var syntaxErr *jsoncolor.SyntaxError
				require.ErrorAs(t, err, &syntaxErr)
			} else {
				require.NoError(t, err)
				require.Equal(t, tc.want, v)
			}
			require.Equal(t, 1, r.reads)
		})
	}
}

func TestDecoder_InvalidObjectKeyAtEOF(t *testing.T) {
	for _, in := range []string{`{ 1`, `{"a":1,2`} {
		for _, oneByte := range []bool{false, true} {
			var r io.Reader = strings.NewReader(in)
			if oneByte {
				r = iotest.OneByteReader(r)
			}
			var v any
			var syntaxErr *jsoncolor.SyntaxError
			require.ErrorAs(t, jsoncolor.NewDecoder(r).Decode(&v), &syntaxErr, "%s, oneByte=%v", in, oneByte)
		}
	}
}

func TestDecoder_FragmentedValues(t *testing.T) {
	for _, in := range []string{`{"a":[true,false,null,"\u1234"]}`, `"escaped\"text"`, `-1.25e+3 `} {
		var readers []io.Reader
		for i := range in {
			readers = append(readers, strings.NewReader(in[i:i+1]))
		}
		var got, want any
		require.NoError(t, jsoncolor.NewDecoder(strings.NewReader(in)).Decode(&want))
		require.NoError(t, jsoncolor.NewDecoder(io.MultiReader(readers...)).Decode(&got))
		require.Equal(t, want, got)
	}
}
