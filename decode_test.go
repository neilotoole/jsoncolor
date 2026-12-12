package jsoncolor_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	stdjson "encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"
	"unsafe"

	"github.com/neilotoole/jsoncolor"
	"github.com/stretchr/testify/require"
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

// TestDecoder_LongWhitespaceAfterDelimBoundedMemory checks that a long run
// of whitespace after a comma or colon, within an array or object read with
// Token, doesn't grow the Decoder's buffer either (#144), while the next
// token or value, and InputOffset, are as without it.
func TestDecoder_LongWhitespaceAfterDelimBoundedMemory(t *testing.T) {
	const run = 64 << 20
	for _, tt := range []struct {
		before, after string
		calls         string // t for Token, m for More, d for Decode
		want          any
	}{
		{`[1,`, `2]`, "t", 2.0},
		{`[1,`, `2]`, "mt", 2.0},
		{`[1,`, `2]`, "d", 2.0},
		{`{"a":`, `1}`, "t", 1.0},
		{`{"a":`, `1}`, "md", 1.0},
	} {
		dec := jsoncolor.NewDecoder(io.MultiReader(strings.NewReader(tt.before), &spaceReader{n: run}, strings.NewReader(tt.after)))
		for range 2 {
			_, err := dec.Token()
			require.NoError(t, err)
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		var got any
		for _, call := range tt.calls {
			switch call {
			case 't':
				tok, err := dec.Token()
				require.NoError(t, err)
				got = tok
			case 'm':
				require.True(t, dec.More())
				require.Equal(t, int64(len(tt.before)-1), dec.InputOffset(), "%s: InputOffset after More", tt.calls)
			case 'd':
				require.NoError(t, dec.Decode(&got))
			}
		}
		runtime.ReadMemStats(&after)
		require.Equal(t, tt.want, got, tt.calls)
		require.Equal(t, int64(len(tt.before)+run+1), dec.InputOffset(), tt.calls)
		require.Less(t, after.TotalAlloc-before.TotalAlloc, uint64(run/8), "%s: bytes allocated reading past the whitespace", tt.calls)
	}
}

// TestDecoder_BufferedAfterDroppedDelim checks that Buffered still holds
// a comma or colon still to be read, when the whitespace after it has been
// dropped (#144), so that it and the rest of the input go on from where the
// Decoder is.
func TestDecoder_BufferedAfterDroppedDelim(t *testing.T) {
	const run = 70000
	for _, tt := range []struct{ before, after, want string }{
		{`[1,`, `2]`, `,2]`},
		{`{"a":`, `2}`, `:2}`},
	} {
		in := tt.before + strings.Repeat(" ", run) + tt.after
		dec := jsoncolor.NewDecoder(strings.NewReader(in))
		for range 2 {
			_, err := dec.Token()
			require.NoError(t, err)
		}
		require.True(t, dec.More())
		buffered, err := io.ReadAll(dec.Buffered())
		require.NoError(t, err)
		rest := in[dec.InputOffset():]
		require.True(t, strings.HasSuffix(rest, string(buffered[1:])), "Buffered isn't the end of the input")
		require.Equal(t, tt.want, strings.ReplaceAll(string(buffered), " ", ""))
		tok, err := dec.Token()
		require.NoError(t, err)
		require.Equal(t, 2.0, tok)
	}
}

// TestDecoder_BufferedAfterErrorAtDroppedDelim checks that Buffered holds a
// dropped comma still to be read after an error, io.EOF included, and at
// the top level, as encoding/json's does.
func TestDecoder_BufferedAfterErrorAtDroppedDelim(t *testing.T) {
	sp := strings.Repeat(" ", 70000)
	tokens := func(n int) func(*testing.T, *jsoncolor.Decoder) error {
		return func(t *testing.T, dec *jsoncolor.Decoder) error {
			for range n - 1 {
				_, err := dec.Token()
				require.NoError(t, err)
			}
			_, err := dec.Token()
			return err
		}
	}
	for _, tc := range []struct {
		name  string
		in    string
		calls func(*testing.T, *jsoncolor.Decoder) error
		want  error
		rest  string
	}{
		{name: "token error", in: `[1,` + sp + `]`, calls: tokens(3), rest: `,]`},
		{name: "token io.EOF", in: `[1,` + sp, calls: tokens(3), want: io.EOF, rest: `,`},
		{
			name: "top-level decode",
			in:   `1,` + sp + `2`,
			calls: func(t *testing.T, dec *jsoncolor.Decoder) error {
				var v any
				require.NoError(t, dec.Decode(&v))
				return dec.Decode(&v)
			},
			rest: `,2`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dec := jsoncolor.NewDecoder(strings.NewReader(tc.in))
			err := tc.calls(t, dec)
			if tc.want != nil {
				require.Equal(t, tc.want, err)
			} else {
				var serr *jsoncolor.SyntaxError
				require.ErrorAs(t, err, &serr)
			}
			buffered, err := io.ReadAll(dec.Buffered())
			require.NoError(t, err)
			require.Equal(t, tc.rest, strings.ReplaceAll(string(buffered), " ", ""))
		})
	}
}

// TestDecoder_BufferedKeepsDelimAfterLongRunBefore checks that when only the
// whitespace before a comma fills the Decoder's buffer, the comma isn't
// dropped with it: Buffered starts at it, as a *bytes.Reader.
func TestDecoder_BufferedKeepsDelimAfterLongRunBefore(t *testing.T) {
	for _, run := range []int{65535, 131071} {
		dec := jsoncolor.NewDecoder(strings.NewReader(`[1` + strings.Repeat(" ", run) + `,2]`))
		for range 2 {
			_, err := dec.Token()
			require.NoError(t, err)
		}
		require.True(t, dec.More())
		require.Equal(t, int64(2+run), dec.InputOffset())
		r := dec.Buffered()
		require.IsType(t, (*bytes.Reader)(nil), r, "run %d", run)
		buffered, err := io.ReadAll(r)
		require.NoError(t, err)
		require.Equal(t, `,2]`, strings.TrimLeft(string(buffered), " "), "run %d", run)
		tok, err := dec.Token()
		require.NoError(t, err)
		require.Equal(t, 2.0, tok)
	}
}

// A run before a comma or colon is dropped, though it doesn't fill the
// buffer itself, once it and the comma or colon and the run after them do
// and more must be read; the comma or colon is kept, as the run after it
// doesn't fill the buffer.
func TestDecoder_BufferedDropsShortRunBeforeDelim(t *testing.T) {
	for _, tc := range []struct {
		prefix        string
		before, after int
		delim, rest   string
		want          []any
	}{
		{prefix: `[1`, before: 30000, delim: ",", after: 10000, rest: `2]`, want: []any{2.0, jsoncolor.Delim(']')}},
		{prefix: `{"a"`, before: 16000, delim: ":", after: 30000, rest: `1}`, want: []any{1.0, jsoncolor.Delim('}')}},
	} {
		run := tc.prefix + strings.Repeat(" ", tc.before) + tc.delim + strings.Repeat(" ", tc.after)
		dec := jsoncolor.NewDecoder(io.MultiReader(strings.NewReader(run), strings.NewReader(tc.rest)))
		for range 2 {
			_, err := dec.Token()
			require.NoError(t, err)
		}
		require.True(t, dec.More())
		require.Equal(t, int64(len(tc.prefix)+tc.before), dec.InputOffset())
		r := dec.Buffered()
		require.IsType(t, (*bytes.Reader)(nil), r, tc.prefix)
		buffered, err := io.ReadAll(r)
		require.NoError(t, err)
		require.Equal(t, tc.delim+strings.Repeat(" ", tc.after)+tc.rest, string(buffered), tc.prefix)
		for _, want := range tc.want {
			tok, err := dec.Token()
			require.NoError(t, err)
			require.Equal(t, want, tok)
		}
	}
}

// At the 32 KiB boundaries: whitespace, with a comma in it, that fills the
// buffer exactly is dropped, the comma too if it and the run after it fill
// it; Buffered then starts with the comma, then the rest. Short of that,
// only the space before the comma is dropped, and the comma is kept.
func TestDecoder_BufferedAtBufferBoundary(t *testing.T) {
	for _, tc := range []struct {
		name   string
		pieces []string
		offset int64
		want   string
		kept   bool
	}{
		{
			name:   "comma first, it and the run after it fill it",
			pieces: []string{`[1,` + strings.Repeat(" ", 32765), "  ", `2]`},
			offset: 2,
			want:   `,2]`,
		},
		{
			name:   "space first, comma and the run after it fill it",
			pieces: []string{`[1` + strings.Repeat(" ", 100) + `,` + strings.Repeat(" ", 32665), strings.Repeat(" ", 102), `2]`},
			offset: 102,
			want:   `,2]`,
		},
		{
			name:   "space first, comma and the run after it one short",
			pieces: []string{`[1 ,` + strings.Repeat(" ", 32764), "  ", `2]`},
			offset: 3,
			want:   `,` + strings.Repeat(" ", 32766) + `2]`,
			kept:   true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var rs []io.Reader
			for _, p := range tc.pieces {
				rs = append(rs, strings.NewReader(p))
			}
			dec := jsoncolor.NewDecoder(io.MultiReader(rs...))
			for range 2 {
				_, err := dec.Token()
				require.NoError(t, err)
			}
			require.True(t, dec.More())
			require.Equal(t, tc.offset, dec.InputOffset())
			r := dec.Buffered()
			_, isBytesReader := r.(*bytes.Reader)
			require.Equal(t, tc.kept, isBytesReader, "a dropped comma comes first")
			buffered, err := io.ReadAll(r)
			require.NoError(t, err)
			require.Equal(t, tc.want, string(buffered))
			tok, err := dec.Token()
			require.NoError(t, err)
			require.Equal(t, 2.0, tok)
		})
	}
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
		// A bad last byte isn't mistaken for input cut short.
		{in: `tx`, syntax: true},
		{in: `[nx`, syntax: true},
		{in: `[fx`, syntax: true},
		{in: `[1ex`, syntax: true},
		{in: `[1e+x`, syntax: true},
		{in: `"\q`, syntax: true},
		{in: `"\ux`, syntax: true},
		{in: `["\u12x`, syntax: true},
		{in: "[\"a\x01", syntax: true},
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

// TestDecoder_InvalidLastByteAtEOF checks that input ending in a byte that
// can't be valid there is a syntax error, not io.ErrUnexpectedEOF, as in
// encoding/json, and that input that's merely cut short still is.
func TestDecoder_InvalidLastByteAtEOF(t *testing.T) {
	for _, in := range []string{`tx`, `[nx`, `[fx`, `[1ex`, `[1e+x`, `"\q`, `"\ux`, `["\u12x`, "[\"a\x01"} {
		for _, oneByte := range []bool{false, true} {
			var r io.Reader = strings.NewReader(in)
			if oneByte {
				r = iotest.OneByteReader(r)
			}
			var v any
			var syntaxErr *jsoncolor.SyntaxError
			require.ErrorAs(t, jsoncolor.NewDecoder(r).Decode(&v), &syntaxErr, "%s, oneByte=%v", in, oneByte)
			err := jsoncolor.Unmarshal([]byte(in), &v)
			require.ErrorAs(t, err, &syntaxErr, in)
			require.NotContains(t, err.Error(), "unexpected end", in)
		}
	}
	for _, in := range []string{`t`, `tru`, `[n`, `[fals`, `[1e`, `[1e+`, `"\`, `"\u`, `["\u12`, `"ab`} {
		for _, oneByte := range []bool{false, true} {
			var r io.Reader = strings.NewReader(in)
			if oneByte {
				r = iotest.OneByteReader(r)
			}
			var v any
			require.ErrorIs(t, jsoncolor.NewDecoder(r).Decode(&v), io.ErrUnexpectedEOF, "%s, oneByte=%v", in, oneByte)
		}
	}
}

// stalledReader models an open stream that has sent chunks, one per read,
// and nothing more yet. It fails instead of blocking if Decode asks for
// more, and records that it did: readValue parses what it has after a read
// error, so the error alone wouldn't show it.
type stalledReader struct {
	chunks   []string
	overread bool
}

func (r *stalledReader) Read(p []byte) (int, error) {
	if len(r.chunks) == 0 {
		r.overread = true
		return 0, errUnexpectedRefill
	}
	n := copy(p, r.chunks[0])
	r.chunks = r.chunks[1:]
	return n, nil
}

// TestDecoder_ReturnsWithoutRefillingAcrossReads checks that Decode returns
// a value, or a syntax error that a byte plainly invalid where it is shows,
// once the read that completes it arrives, without asking for more.
func TestDecoder_ReturnsWithoutRefillingAcrossReads(t *testing.T) {
	for _, tc := range []struct {
		chunks []string
		want   any
	}{
		{[]string{`{"a":`, `1}`}, map[string]any{"a": float64(1)}},
		{[]string{`[`, `"x`, `"]`}, []any{"x"}},
		{[]string{`["]`, `"]`}, []any{"]"}},
		{[]string{`"a\`, `"b`, `"`}, `a"b`},
		{[]string{`["a\`, `nb"`, `]`}, []any{"a\nb"}},
		{[]string{`["\u00`, `e9", "\/"`, `]`}, []any{"é", "/"}},
		{[]string{`["\\`, `"`, `]`}, []any{`\`}},
		{[]string{`[1,`, `[2,`, `[]]`, `]`}, []any{float64(1), []any{float64(2), []any{}}}},
		{[]string{`1`, `2 `}, float64(12)},
		{[]string{`tr`, `ue`, ` `}, true},
		{[]string{`[1`, ` x`}, nil},
		{[]string{`["a"`, `x`}, nil},
		{[]string{`[t`, `x`}, nil},
		{[]string{`[1e`, `x`}, nil},
		{[]string{`["a\`, `q"`}, nil},
		{[]string{`["\u12`, `x`}, nil},
		{[]string{`["\u`, `1`, `2`, `"`}, nil},
		{[]string{`["\u00`, `4`, `1"]`}, []any{"A"}},
		{[]string{`1`, `2.`, `x`}, nil},
		{[]string{strings.Repeat("7", 100), `1 `}, mustParseFloat(strings.Repeat("7", 100) + "1")},
		{[]string{strings.Repeat("7", 100), `.`, `x`}, nil},
		// A sign ends a long number unless it follows its e.
		{[]string{strings.Repeat("7", 100), `-2`}, mustParseFloat(strings.Repeat("7", 100))},
		{[]string{strings.Repeat("7", 100) + ".5", `-2`}, mustParseFloat(strings.Repeat("7", 100) + ".5")},
		{[]string{strings.Repeat("7", 100) + "e+1", `-2`}, mustParseFloat(strings.Repeat("7", 100) + "e+1")},
		{[]string{strings.Repeat("7", 100) + "e", `-`, `1`, ` `}, mustParseFloat(strings.Repeat("7", 100) + "e-1")},
		{[]string{strings.Repeat("7", 100) + "e-", `-`}, nil},
		{[]string{`["a`, "\x01"}, nil},
		// Errors that only the syntax around them shows.
		{[]string{`{ `, `1`}, nil},
		{[]string{`{"a":1,`, `2`}, nil},
		{[]string{`[1`, ` 2`}, nil},
		{[]string{`{"a"`, ` 1`}, nil},
		{[]string{`["a"`, `:`}, nil},
		{[]string{`[[`, `}`}, nil},
		{[]string{`[t`, `a`}, nil},
		{[]string{`{"a":`, `}`}, nil},
		{[]string{`[`, `,`}, nil},
		{[]string{`{"a":1}`, `}`}, map[string]any{"a": float64(1)}},
		{[]string{`[0`, `1]`}, nil},
		{[]string{`[1,`, `}`}, nil},
		{[]string{`{"a":1`, `]`}, nil},
	} {
		t.Run(strconv.Quote(strings.Join(tc.chunks, "|")), func(t *testing.T) {
			r := &stalledReader{chunks: tc.chunks}
			var v any
			err := jsoncolor.NewDecoder(r).Decode(&v)
			require.False(t, r.overread, "Decode asked for more input")
			if tc.want == nil {
				var syntaxErr *jsoncolor.SyntaxError
				require.ErrorAs(t, err, &syntaxErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, v)
		})
	}
}

// TestDecoder_RandomSplits checks that valid values split into chunks at
// random, as reads might return them, decode as from one read, and that
// Decode returns once the last chunk has arrived, without asking for more.
func TestDecoder_RandomSplits(t *testing.T) {
	vals := []string{
		`{"a":[1,2.5e-3,true,false,null,"x\"y\\z\u00e9\n"],"b":{"c":[]}}`,
		`"` + strings.Repeat(`ab\u0041\"`, 300) + `"`,
		`[` + strings.Repeat(`{"k":"v","n":-12.5E+2},`, 200) + `0]`,
		`[` + strings.Repeat(`"a\nb","c\td",{"e\/f":"g\u0041h"},"\"x",`, 100) + `0]`,
		`true`,
		`null`,
		`false`,
		strings.Repeat("9", 200) + ` `,
		`-1.5e+300 `,
	}
	rng := rand.New(rand.NewPCG(1, 2))
	for _, in := range vals {
		var want any
		require.NoError(t, jsoncolor.Unmarshal([]byte(in), &want), in)
		for range 300 {
			var chunks []string
			for rest := in; rest != ""; {
				n := 1 + rng.IntN(min(len(rest), 1+rng.IntN(400)))
				chunks = append(chunks, rest[:n])
				rest = rest[n:]
			}
			r := &stalledReader{chunks: chunks}
			var got any
			require.NoError(t, jsoncolor.NewDecoder(r).Decode(&got), "%q", chunks)
			require.False(t, r.overread, "%q", chunks)
			require.Equal(t, want, got)
		}
	}
}

// TestDecoder_SmallReadsMatchOneRead checks that a large value read in
// pieces of many sizes decodes the same as when read whole.
func TestDecoder_SmallReadsMatchOneRead(t *testing.T) {
	var sb strings.Builder
	sb.WriteString(`[`)
	for i := range 2000 {
		if i > 0 {
			sb.WriteString(`,`)
		}
		sb.WriteString(`{"s":"a\"]}\\","n":[-1.5e+3,true,null,{}],"u":"\u00e9"}`)
	}
	sb.WriteString(`] `)
	in := sb.String()

	var want any
	require.NoError(t, jsoncolor.Unmarshal([]byte(in), &want))
	for _, size := range []int{1, 2, 3, 7, 64, 1448, 4096, 40000} {
		var got any
		dec := jsoncolor.NewDecoder(&chunkReader{s: in, size: size})
		require.NoError(t, dec.Decode(&got), size)
		require.Equal(t, want, got, size)
		require.Equal(t, int64(len(in)-1), dec.InputOffset(), size)
	}
}

// chunkReader reads s at most size bytes at a time.
type chunkReader struct {
	s    string
	size int
}

func (r *chunkReader) Read(p []byte) (int, error) {
	if r.s == "" {
		return 0, io.EOF
	}
	n := copy(p[:min(len(p), r.size)], r.s)
	r.s = r.s[n:]
	return n, nil
}

func mustParseFloat(s string) float64 {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		panic(err)
	}
	return f
}

// readerSteps returns each of data with its error in turn, then io.EOF.
type readerSteps struct {
	data []string
	errs []error
}

func (r *readerSteps) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.data[0])
	err := r.errs[0]
	r.data, r.errs = r.data[1:], r.errs[1:]
	return n, err
}

// TestDecoder_ReaderUnexpectedEOF checks that io.ErrUnexpectedEOF from the
// reader, as it is or wrapped, is returned as it is, as encoding/json
// returns it. jsoncolor turned it into io.EOF, which a decode loop takes
// for the end of a stream that ended cleanly.
func TestDecoder_ReaderUnexpectedEOF(t *testing.T) {
	wrapped := fmt.Errorf("wrap: %w", io.ErrUnexpectedEOF)
	for _, tt := range []struct {
		name string
		data []string
		errs []error
		want error
	}{
		{"after-value", []string{`{"a":1}`, ``}, []error{nil, io.ErrUnexpectedEOF}, io.ErrUnexpectedEOF},
		{"wrapped", []string{`{"a":1}`, ``}, []error{nil, wrapped}, wrapped},
		{"empty", []string{``}, []error{io.ErrUnexpectedEOF}, io.ErrUnexpectedEOF},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dec := jsoncolor.NewDecoder(&readerSteps{data: tt.data, errs: tt.errs})
			var v any
			if len(tt.data) > 1 {
				require.NoError(t, dec.Decode(&v))
			}
			err := dec.Decode(&v)
			require.Same(t, tt.want, err)

			// As encoding/json does.
			std := stdjson.NewDecoder(&readerSteps{data: tt.data, errs: tt.errs})
			if len(tt.data) > 1 {
				require.NoError(t, std.Decode(&v))
			}
			require.Same(t, tt.want, std.Decode(&v))
		})
	}
}

// TestDecoder_ReaderErrorEndsNumber checks that a number at the end of the
// input read so far is taken as complete only when the reader returns
// io.EOF itself, as in encoding/json. With any other error the number may
// have been cut short: Decode returns the error, and decodes nothing. A
// value cut short by an error that wraps io.EOF returns that error, not
// io.ErrUnexpectedEOF.
func TestDecoder_ReaderErrorEndsNumber(t *testing.T) {
	errDisk := errors.New("disk on fire")
	wrappedEOF := fmt.Errorf("wrap: %w", io.EOF)
	wrappedUnexpected := fmt.Errorf("wrap: %w", io.ErrUnexpectedEOF)

	type result struct {
		v      any
		err    error
		offset int64
	}
	decode := func(dec interface {
		Decode(any) error
		InputOffset() int64
	},
	) result {
		var v any
		err := dec.Decode(&v)
		return result{v, err, dec.InputOffset()}
	}

	for _, tt := range []struct {
		name string
		data []string
		errs []error
	}{
		{"number-unexpected", []string{`42`, ``}, []error{nil, io.ErrUnexpectedEOF}},
		{"number-wrapped-unexpected", []string{`42`, ``}, []error{nil, wrappedUnexpected}},
		{"number-wrapped-eof", []string{`42`, ``}, []error{nil, wrappedEOF}},
		{"number-other", []string{`42`, ``}, []error{nil, errDisk}},
		{"number-eof", []string{`42`, ``}, []error{nil, io.EOF}},
		{"number-space-unexpected", []string{`42 `, ``}, []error{nil, io.ErrUnexpectedEOF}},
		{"array-wrapped-eof", []string{`[1,`, ``}, []error{nil, wrappedEOF}},
		{"array-eof", []string{`[1,`, ``}, []error{nil, io.EOF}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dec := jsoncolor.NewDecoder(&readerSteps{data: tt.data, errs: tt.errs})
			std := stdjson.NewDecoder(&readerSteps{data: tt.data, errs: tt.errs})
			for i := range 3 {
				got, want := decode(dec), decode(std)
				require.Equal(t, want.v, got.v, "Decode %d", i)
				if want.err == nil {
					require.NoError(t, got.err, "Decode %d", i)
				} else {
					require.Same(t, want.err, got.err, "Decode %d: %v", i, got.err)
				}
				require.Equal(t, want.offset, got.offset, "Decode %d InputOffset", i)
			}
		})
	}
}

// The tests below check that decoding goes on after an error that
// doesn't stop it, as in Go 1.27's encoding/json (#129): the error is
// recorded, the rest of the input is decoded, and the first such error is
// returned. The values expected are encoding/json's, with or without
// GOEXPERIMENT=nojsonv2 where the two agree, and its default otherwise.

type contT struct {
	A int
	B string
}

type contNested struct {
	A int
	B contT
	C int
}

var errContMethod = errors.New("method fails")

type contMethod struct{ V int }

func (m *contMethod) UnmarshalJSON(b []byte) error {
	switch string(b) {
	case `"bad"`:
		return errContMethod
	case `"syntax"`:
		return &jsoncolor.SyntaxError{}
	}
	m.V = 1
	return nil
}

type contText struct{ V string }

func (m *contText) UnmarshalText(b []byte) error {
	if string(b) == "bad" {
		return errContMethod
	}
	m.V = string(b)
	return nil
}

// contKey is a map key whose UnmarshalText rejects "x".
type contKey string

func (k *contKey) UnmarshalText(b []byte) error {
	if string(b) == "x" {
		return errContMethod
	}
	*k = contKey(b)
	return nil
}

// requireTypeError requires err to be an *UnmarshalTypeError whose message
// names field.
func requireTypeError(t *testing.T, err error, field string) {
	t.Helper()
	var te *jsoncolor.UnmarshalTypeError
	require.ErrorAs(t, err, &te)
	require.Contains(t, te.Field, field)
}

func TestUnmarshal_ContinueStruct(t *testing.T) {
	t.Run("type-mismatch", func(t *testing.T) {
		var v contT
		err := jsoncolor.Unmarshal([]byte(`{"A":"x","B":"y"}`), &v)
		requireTypeError(t, err, "A")
		require.Equal(t, contT{B: "y"}, v)
	})
	t.Run("first-error", func(t *testing.T) {
		var v contT
		err := jsoncolor.Unmarshal([]byte(`{"B":2,"A":"x"}`), &v)
		requireTypeError(t, err, "B")
		require.Equal(t, contT{}, v)
	})
	t.Run("kept", func(t *testing.T) {
		v := contT{A: 9}
		err := jsoncolor.Unmarshal([]byte(`{"A":"x","B":"y"}`), &v)
		requireTypeError(t, err, "A")
		require.Equal(t, contT{A: 9, B: "y"}, v)
	})
	t.Run("nested", func(t *testing.T) {
		var v contNested
		err := jsoncolor.Unmarshal([]byte(`{"A":1,"B":{"A":"x","B":"y"},"C":3}`), &v)
		requireTypeError(t, err, "B.A")
		require.Equal(t, contNested{A: 1, B: contT{B: "y"}, C: 3}, v)
	})
	t.Run("nil-pointer", func(t *testing.T) {
		// The pointer is allocated before the error, as in encoding/json.
		var v struct {
			N *contT
			B string
		}
		err := jsoncolor.Unmarshal([]byte(`{"N":"x","B":"y"}`), &v)
		requireTypeError(t, err, "N")
		require.Equal(t, &contT{}, v.N)
		require.Equal(t, "y", v.B)
	})
	t.Run("overflow", func(t *testing.T) {
		var v struct {
			A int
			B int8
			C uint
			D string
		}
		err := jsoncolor.Unmarshal([]byte(`{"A":9223372036854775808,"B":300,"C":-1,"D":"y"}`), &v)
		requireTypeError(t, err, "A")
		require.Equal(t, "y", v.D)
	})
	t.Run("string-option", func(t *testing.T) {
		var v struct {
			Q int `json:",string"`
			B string
		}
		err := jsoncolor.Unmarshal([]byte(`{"Q":"zz","B":"y"}`), &v)
		requireTypeError(t, err, "Q")
		require.Equal(t, "y", v.B)
	})
	t.Run("bytes", func(t *testing.T) {
		var v struct {
			Z []byte
			B string
		}
		err := jsoncolor.Unmarshal([]byte(`{"Z":"!!","B":"y"}`), &v)
		var te *jsoncolor.UnmarshalTypeError
		require.ErrorAs(t, err, &te)
		require.Equal(t, "y", v.B)
	})
	t.Run("interface-with-methods", func(t *testing.T) {
		var v struct {
			X interface{ M() }
			Y int
		}
		err := jsoncolor.Unmarshal([]byte(`{"X":1,"Y":2}`), &v)
		requireTypeError(t, err, "X")
		require.Equal(t, 2, v.Y)
	})
}

func TestUnmarshal_ContinueMethodError(t *testing.T) {
	t.Run("UnmarshalJSON", func(t *testing.T) {
		var v struct {
			M contMethod
			B string
			S []int
		}
		err := jsoncolor.Unmarshal([]byte(`{"M":"bad","B":"y","S":[1,"x",3]}`), &v)
		require.Same(t, errContMethod, err)
		require.Equal(t, "y", v.B)
		require.Equal(t, []int{1, 0, 3}, v.S)
	})
	t.Run("syntax-error", func(t *testing.T) {
		// A method's *SyntaxError is its own, not one in the input.
		var v map[string]contMethod
		err := jsoncolor.Unmarshal([]byte(`{"m":"syntax","n":2}`), &v)
		var se *jsoncolor.SyntaxError
		require.ErrorAs(t, err, &se)
		require.Equal(t, map[string]contMethod{"m": {}, "n": {V: 1}}, v)
	})
	t.Run("UnmarshalText", func(t *testing.T) {
		var v struct {
			T contText
			Y int
		}
		err := jsoncolor.Unmarshal([]byte(`{"T":"bad","Y":2}`), &v)
		require.Same(t, errContMethod, err)
		require.Equal(t, 2, v.Y)
	})
}

func TestUnmarshal_ContinueArray(t *testing.T) {
	t.Run("slice", func(t *testing.T) {
		var v []int
		err := jsoncolor.Unmarshal([]byte(`[1,"x",3]`), &v)
		requireTypeError(t, err, "1")
		require.Equal(t, []int{1, 0, 3}, v)
	})
	t.Run("slice-reused", func(t *testing.T) {
		// The element that fails keeps what the slice held there.
		v := []int{7, 8, 9, 10}
		err := jsoncolor.Unmarshal([]byte(`[1,"x",3]`), &v)
		requireTypeError(t, err, "1")
		require.Equal(t, []int{1, 8, 3}, v)
	})
	t.Run("array", func(t *testing.T) {
		v := [2]int{5, 6}
		err := jsoncolor.Unmarshal([]byte(`["x",2,3]`), &v)
		requireTypeError(t, err, "0")
		require.Equal(t, [2]int{5, 2}, v)
	})
	t.Run("structs", func(t *testing.T) {
		var v []contT
		err := jsoncolor.Unmarshal([]byte(`[{"A":"x","B":"y"},{"A":2,"B":"z"}]`), &v)
		requireTypeError(t, err, "0.A")
		require.Equal(t, []contT{{B: "y"}, {A: 2, B: "z"}}, v)
	})
}

func TestUnmarshal_ContinueInterface(t *testing.T) {
	t.Run("slice", func(t *testing.T) {
		// As in encoding/json, a number that doesn't fit a float64 is 0.
		var v []any
		err := jsoncolor.Unmarshal([]byte(`[1,1e1000,3]`), &v)
		requireTypeError(t, err, "1")
		require.Equal(t, []any{1.0, 0.0, 3.0}, v)
	})
	t.Run("nested", func(t *testing.T) {
		var v struct {
			X any
			B string
		}
		err := jsoncolor.Unmarshal([]byte(`{"X":{"a":[1,1e1000]},"B":"y"}`), &v)
		requireTypeError(t, err, "a.1")
		require.Equal(t, map[string]any{"a": []any{1.0, 0.0}}, v.X)
		require.Equal(t, "y", v.B)
	})
	t.Run("replaced", func(t *testing.T) {
		v := struct {
			X any
			B string
		}{X: "keep"}
		err := jsoncolor.Unmarshal([]byte(`{"X":1e1000,"B":"y"}`), &v)
		requireTypeError(t, err, "X")
		require.Equal(t, 0.0, v.X)
		require.Equal(t, "y", v.B)
	})
	t.Run("top", func(t *testing.T) {
		var v any = "keep"
		err := jsoncolor.Unmarshal([]byte(`1e1000`), &v)
		var te *jsoncolor.UnmarshalTypeError
		require.ErrorAs(t, err, &te)
		require.Equal(t, 0.0, v)
	})
}

func TestUnmarshal_ContinueMap(t *testing.T) {
	t.Run("key", func(t *testing.T) {
		// A key that fails is skipped, with its value.
		var v map[contKey]int
		err := jsoncolor.Unmarshal([]byte(`{"x":1,"k2":2}`), &v)
		require.Same(t, errContMethod, err)
		require.Equal(t, map[contKey]int{"k2": 2}, v)
	})
	t.Run("only-key", func(t *testing.T) {
		// The map is made before its first key.
		var v map[contKey]int
		err := jsoncolor.Unmarshal([]byte(`{"x":{"deep":[1]}}`), &v)
		require.Same(t, errContMethod, err)
		require.NotNil(t, v)
		require.Empty(t, v)
	})
	t.Run("int-key", func(t *testing.T) {
		var v map[int]int
		err := jsoncolor.Unmarshal([]byte(`{"x":1,"2":2}`), &v)
		var te *jsoncolor.UnmarshalTypeError
		require.ErrorAs(t, err, &te)
		require.Equal(t, map[int]int{2: 2}, v)
	})
	t.Run("value", func(t *testing.T) {
		// A value that fails is set, as far as its decoding got.
		var v map[string]int
		err := jsoncolor.Unmarshal([]byte(`{"a":"x","b":2}`), &v)
		requireTypeError(t, err, "a")
		require.Equal(t, map[string]int{"a": 0, "b": 2}, v)
	})
	t.Run("struct-value", func(t *testing.T) {
		var v map[string]contT
		err := jsoncolor.Unmarshal([]byte(`{"k":{"A":"x","B":"y"},"l":{"A":1}}`), &v)
		requireTypeError(t, err, "k.A")
		require.Equal(t, map[string]contT{"k": {B: "y"}, "l": {A: 1}}, v)
	})
	t.Run("interface-value", func(t *testing.T) {
		var v map[string]any
		err := jsoncolor.Unmarshal([]byte(`{"a":1e1000,"b":2}`), &v)
		requireTypeError(t, err, "a")
		require.Equal(t, map[string]any{"a": 0.0, "b": 2.0}, v)
	})
}

func TestDecoder_ContinueUnknownField(t *testing.T) {
	decode := func(in string) (contT, error) {
		var v contT
		dec := jsoncolor.NewDecoder(strings.NewReader(in))
		dec.DisallowUnknownFields()
		err := dec.Decode(&v)
		return v, err
	}

	v, err := decode(`{"A":1,"X":2,"B":"y"}`)
	require.EqualError(t, err, `json: unknown field "X"`)
	require.Equal(t, contT{A: 1, B: "y"}, v)

	v, err = decode(`{"X":{"deep":[1]},"A":"x","B":"y"}`)
	require.EqualError(t, err, `json: unknown field "X"`)
	require.Equal(t, contT{B: "y"}, v)

	// The first error is returned, whichever it is.
	v, err = decode(`{"A":"x","X":2,"B":"y"}`)
	requireTypeError(t, err, "A")
	require.Equal(t, contT{B: "y"}, v)
}

func TestDecoder_ContinueStream(t *testing.T) {
	// The value after one with an error is decoded as usual.
	dec := jsoncolor.NewDecoder(strings.NewReader(`{"A":"x","B":"y"} {"A":2,"B":"z"}`))
	var v contT
	requireTypeError(t, dec.Decode(&v), "A")
	require.Equal(t, contT{B: "y"}, v)
	v = contT{}
	require.NoError(t, dec.Decode(&v))
	require.Equal(t, contT{A: 2, B: "z"}, v)
}

func TestUnmarshal_ContinueEmbeddedPointer(t *testing.T) {
	type embed struct{ Q int }
	type S struct {
		*embed
		R int
	}
	var v S
	err := jsoncolor.Unmarshal([]byte(`{"Q":1,"R":2}`), &v)
	var te *jsoncolor.UnmarshalTypeError
	require.ErrorAs(t, err, &te)
	require.Equal(t, "number", te.Value)

	// The error names the kind of the value, null too.
	v = S{}
	err = jsoncolor.Unmarshal([]byte(`{"Q":null,"R":2}`), &v)
	require.ErrorAs(t, err, &te)
	require.Equal(t, "null", te.Value)
	require.Equal(t, 2, v.R)

	v = S{}
	err = jsoncolor.Unmarshal([]byte(`{"Q":1,"R":2}`), &v)
	require.ErrorAs(t, err, &te)
	require.Equal(t, "S", te.Type.Name())
	require.ErrorContains(t, err, "cannot set embedded pointer to unexported struct type")
	require.Nil(t, v.embed)
	require.Equal(t, 2, v.R)
}

// TestUnmarshal_ContinueThenStop checks that the errors that do stop the
// decoding are reported over one recorded before them, as encoding/json,
// which checks the input before decoding it, reports them.
func TestUnmarshal_ContinueThenStop(t *testing.T) {
	t.Run("syntax", func(t *testing.T) {
		var v contT
		err := jsoncolor.Unmarshal([]byte(`{"A":"x","B":"y",}`), &v)
		var se *jsoncolor.SyntaxError
		require.ErrorAs(t, err, &se)
	})
	t.Run("depth", func(t *testing.T) {
		var v struct {
			A int
			B any
		}
		in := `{"A":"x","B":` + strings.Repeat("[", 10001) + strings.Repeat("]", 10001) + `}`
		err := jsoncolor.Unmarshal([]byte(in), &v)
		require.EqualError(t, err, "exceeded max depth")
	})
	t.Run("malformed-number", func(t *testing.T) {
		// A number malformed after its digits, such as "1.", into an
		// integer is a syntax error, not a type error to go on from.
		for _, tt := range []struct {
			in string
			v  any
		}{
			{`[1.,2]`, new([]int)},
			{`{"A":1.,"B":"y"}`, new(contT)},
			{`[-12E,3]`, new([]int8)},
			{`[1e]`, new([]uint)},
			{`1.`, new(int)},
		} {
			err := jsoncolor.Unmarshal([]byte(tt.in), tt.v)
			var se *jsoncolor.SyntaxError
			require.ErrorAs(t, err, &se, tt.in)
		}
	})
	t.Run("trailing", func(t *testing.T) {
		var v contT
		err := jsoncolor.Unmarshal([]byte(`{"A":"x"} x`), &v)
		var se *jsoncolor.SyntaxError
		require.ErrorAs(t, err, &se)
	})
	t.Run("format", func(t *testing.T) {
		// An object for a struct with json/v2's format option stops the
		// decoding, as in encoding/json.
		type F struct {
			X int `json:",format:foo"`
		}
		var v struct {
			F F
			B string
		}
		err := jsoncolor.Unmarshal([]byte(`{"F":{"X":1},"B":"y"}`), &v)
		var te *jsoncolor.UnmarshalTypeError
		require.ErrorAs(t, err, &te)
		require.ErrorContains(t, err, "unsupported `format` tag option")
		require.Empty(t, v.B)
	})
}

// TestUnmarshal_SyntaxErrorPartial checks what a syntax error leaves in
// the target. jsoncolor decodes in one pass, as json/v2's own Unmarshal
// does, so what precedes the error is decoded; encoding/json, which checks
// the whole input first, leaves the target as it was (#129). Neither
// documents it. An interface{} keeps its value, as in both, since its
// JSON value is read whole before it's decoded.
func TestUnmarshal_SyntaxErrorPartial(t *testing.T) {
	type W struct {
		B string
		X any
	}
	for _, in := range []string{`{"B":"y","X":[1,`, `{"B":"y","X":{"a":}}`, `{"B":"y","X":tru}`} {
		t.Run(in, func(t *testing.T) {
			v := W{X: "keep"}
			err := jsoncolor.Unmarshal([]byte(in), &v)
			var se *jsoncolor.SyntaxError
			require.ErrorAs(t, err, &se)
			require.Equal(t, W{B: "y", X: "keep"}, v)
		})
	}

	t.Run("top", func(t *testing.T) {
		var v any = "keep"
		err := jsoncolor.Unmarshal([]byte(`[1,`), &v)
		var se *jsoncolor.SyntaxError
		require.ErrorAs(t, err, &se)
		require.Equal(t, "keep", v)
	})
}

type (
	contEOFJSON struct{}
	contEOFText struct{}
)

func (*contEOFJSON) UnmarshalJSON([]byte) error { return io.EOF }

func (*contEOFText) UnmarshalText([]byte) error { return io.EOF }

// TestUnmarshal_ContinueMethodEOF checks that io.EOF from a value's
// UnmarshalJSON or UnmarshalText method is the *SyntaxError for input that
// ends early, as in encoding/json, which doesn't stop the decoding, and
// isn't io.EOF from Decoder.Decode, which would end the stream there.
func TestUnmarshal_ContinueMethodEOF(t *testing.T) {
	type W struct {
		J contEOFJSON
		T contEOFText
		Y int
	}
	for _, in := range []string{`{"J":1,"Y":9}`, `{"T":"x","Y":9}`} {
		t.Run(in, func(t *testing.T) {
			var v W
			err := jsoncolor.Unmarshal([]byte(in), &v)
			var se *jsoncolor.SyntaxError
			require.ErrorAs(t, err, &se)
			require.EqualError(t, err, "unexpected end of JSON input")
			require.Equal(t, 9, v.Y)
		})
	}

	t.Run("stream", func(t *testing.T) {
		dec := jsoncolor.NewDecoder(strings.NewReader(`{"J":1} {"Y":2}`))
		var v W
		err := dec.Decode(&v)
		var se *jsoncolor.SyntaxError
		require.ErrorAs(t, err, &se)
		require.NoError(t, dec.Decode(&v))
		require.Equal(t, 2, v.Y)
	})

	t.Run("wrapped", func(t *testing.T) {
		// Only io.EOF itself: an error that wraps it is the method's own.
		var v struct {
			W contWrappedEOF
		}
		err := jsoncolor.Unmarshal([]byte(`{"W":1}`), &v)
		require.ErrorIs(t, err, io.EOF)
		var se *jsoncolor.SyntaxError
		require.False(t, errors.As(err, &se))
	})
}

type contWrappedEOF struct{}

func (*contWrappedEOF) UnmarshalJSON([]byte) error { return fmt.Errorf("wrapped: %w", io.EOF) }

// TestUnmarshal_FormatGivesWay checks that the error for an object decoded
// into a struct with json/v2's format option, which stops the decoding,
// gives way to an error recorded before it, as in encoding/json.
func TestUnmarshal_FormatGivesWay(t *testing.T) {
	type F struct {
		X int `json:",format:foo"`
	}
	type N struct {
		B int
		F F
		C int
	}
	type W struct {
		A int
		F F
		N N
		Y int
	}
	tests := []struct {
		in, field string
	}{
		{`{"A":"bad","F":{"X":1},"Y":9}`, "A"},
		{`{"A":"bad","N":{"B":"bad","F":{"X":1},"C":1},"Y":9}`, "A"},
		{`{"N":{"B":"bad","F":{"X":1},"C":1},"Y":9}`, "N.B"},
		{`{"N":{"F":{"X":1},"C":1},"Y":9}`, "N.F"},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			var v W
			err := jsoncolor.Unmarshal([]byte(tt.in), &v)
			requireTypeError(t, err, tt.field)
			// The decoding stops all the same.
			require.Zero(t, v.N.C)
			require.Zero(t, v.Y)
		})
	}
}

// contStringKey is a map key that counts the calls to its String method.
type contStringKey string

var contStringCalls int

func (k contStringKey) String() string {
	contStringCalls++
	return string(k)
}

// TestUnmarshal_FormatGivesWayKey checks that a map's key isn't formatted,
// which calls its String method, for the errors from its values, even one
// that gives way to an earlier one (see TestUnmarshal_FormatGivesWay): the
// path of an *UnmarshalTypeError holds the key as in the input.
func TestUnmarshal_FormatGivesWayKey(t *testing.T) {
	type F struct {
		X int `json:",format:foo"`
	}
	contStringCalls = 0
	var v map[contStringKey]F
	err := jsoncolor.Unmarshal([]byte(`{"a":1,"b":{}}`), &v)
	requireTypeError(t, err, "a")
	require.Zero(t, contStringCalls)
}

// The nesting encoding/json allows, as of Go 1.27, and the error it
// returns past it.
const (
	maxDecodeDepth = 10000
	maxDepthMsg    = "exceeded max depth"
)

type (
	depthSlice []depthSlice
	depthPtr   struct{ A *depthPtr }
	depthJSON  struct{}
	depthText  struct{}
)

func (*depthJSON) UnmarshalJSON([]byte) error { return nil }
func (*depthText) UnmarshalText([]byte) error { return nil }

// deepArrays returns n nested JSON arrays.
func deepArrays(n int) string {
	return strings.Repeat("[", n) + strings.Repeat("]", n)
}

// deepObjects returns n nested JSON objects, each with the member "A".
func deepObjects(n int) string {
	return strings.Repeat(`{"A":`, n) + "null" + strings.Repeat("}", n)
}

// depthTargets are the values decoded into by the depth tests: each
// decodes the nesting along a different path.
var depthTargets = []struct {
	name    string
	new     func() any
	objects bool // the input is nested objects rather than arrays
}{
	{name: "any", new: func() any { return new(any) }},
	{name: "any-objects", new: func() any { return new(any) }, objects: true},
	{name: "map-any", new: func() any { return new(map[string]any) }, objects: true},
	{name: "slice-any", new: func() any { return new([]any) }},
	{name: "array-any", new: func() any { return new([1]any) }},
	{name: "recursive-slice", new: func() any { return new(depthSlice) }},
	{name: "recursive-struct", new: func() any { return new(depthPtr) }, objects: true},
	{name: "raw-message", new: func() any { return new(jsoncolor.RawMessage) }},
	{name: "map-raw-message", new: func() any { return new(map[string]jsoncolor.RawMessage) }, objects: true},
	{name: "unmarshal-json", new: func() any { return new(depthJSON) }},
	{name: "struct-unknown-member", new: func() any { return new(struct{ B int }) }, objects: true},
	{name: "interface-holding-pointer", new: func() any {
		var p depthSlice
		return &struct{ A any }{A: &p}
	}, objects: true},
}

// depthInput returns the input for target, nested n deep, and the offset
// just past the first '{' or '[' past maxDecodeDepth, if there is one.
func depthInput(objects bool, n int) (in string, offset int64) {
	if objects {
		return deepObjects(n), int64(len(`{"A":`)*maxDecodeDepth + 1)
	}
	return deepArrays(n), int64(maxDecodeDepth + 1)
}

// TestUnmarshal_MaxDepth checks that, as in encoding/json, input nested
// maxDecodeDepth objects and arrays deep decodes, and that one more level
// fails with a *SyntaxError whose Offset is just past the '{' or '[' that
// is one too many, along every path that decodes the nesting.
func TestUnmarshal_MaxDepth(t *testing.T) {
	for _, tt := range depthTargets {
		t.Run(tt.name, func(t *testing.T) {
			in, _ := depthInput(tt.objects, maxDecodeDepth)
			if tt.name != "interface-holding-pointer" {
				require.NoError(t, jsoncolor.Unmarshal([]byte(in), tt.new()))
			}

			in, offset := depthInput(tt.objects, maxDecodeDepth+1)
			requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(in), tt.new()), offset)
		})
	}
}

// TestUnmarshal_MaxDepthStack checks that input nested far past what the
// stack holds, which overflowed it, ending the process, fails as input one
// level too deep does, along every path that decodes the nesting.
func TestUnmarshal_MaxDepthStack(t *testing.T) {
	const n = 3_000_000
	for _, tt := range depthTargets {
		t.Run(tt.name, func(t *testing.T) {
			in, offset := depthInput(tt.objects, n)
			requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(in), tt.new()), offset)

			var v any
			dec := jsoncolor.NewDecoder(strings.NewReader(in))
			requireMaxDepthError(t, dec.Decode(&v), offset)
		})
	}
	require.False(t, jsoncolor.Valid([]byte(deepArrays(n))))
	require.False(t, jsoncolor.Valid([]byte(deepObjects(n))))
}

// TestUnmarshal_MaxDepthAcrossValues checks that the depth counts every
// object and array open around a value, whether jsoncolor decodes them or
// skips them.
func TestUnmarshal_MaxDepthAcrossValues(t *testing.T) {
	// A struct, an array and a struct, holding an unknown member's value,
	// which is skipped.
	type S struct{ X []struct{ B int } }
	in := `{"X":[{"U":` + deepArrays(maxDecodeDepth-3) + `}]}`
	require.NoError(t, jsoncolor.Unmarshal([]byte(in), new(S)))
	in = `{"X":[{"U":` + deepArrays(maxDecodeDepth-2) + `}]}`
	requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(in), new(S)),
		int64(len(`{"X":[{"U":`)+maxDecodeDepth-3+1))

	// A value whose UnmarshalJSON method is called, nested in arrays.
	in = `[` + deepArrays(maxDecodeDepth-1) + `]`
	require.NoError(t, jsoncolor.Unmarshal([]byte(in), new([]depthJSON)))
	in = `[` + deepArrays(maxDecodeDepth) + `]`
	requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(in), new([]depthJSON)), maxDecodeDepth+1)
}

// TestUnmarshal_MaxDepthFirst checks that, as in encoding/json, which
// checks the input before decoding it, input nested too deeply is reported
// before any other error, except a target that isn't a non-nil pointer.
func TestUnmarshal_MaxDepthFirst(t *testing.T) {
	deep := deepArrays(maxDecodeDepth + 1)

	// An error before the depth is reached. The object is the first level,
	// so the '[' that is one too many is the last but one.
	in := `{"A":"x","B":` + deep + `}`
	requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(in), new(struct {
		A int
		B any
	})), int64(len(`{"A":"x","B":`)+maxDecodeDepth))

	// A value of the wrong type, which isn't decoded.
	requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(deep), new(int)), maxDecodeDepth+1)

	// Input after the value.
	requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(deep+"x"), new(any)), maxDecodeDepth+1)

	// The target is checked first, but by a Decoder, which, as in
	// encoding/json, reads the value before it checks the target.
	var ie *jsoncolor.InvalidUnmarshalError
	require.ErrorAs(t, jsoncolor.Unmarshal([]byte(deep), nil), &ie)
	require.ErrorAs(t, jsoncolor.Unmarshal([]byte(deep), 0), &ie)
	_, err := jsoncolor.Parse([]byte(deep), nil, 0)
	require.ErrorAs(t, err, &ie)
	requireMaxDepthError(t, jsoncolor.NewDecoder(strings.NewReader(deep)).Decode(nil), maxDecodeDepth+1)
}

// TestDecoder_MaxDepth checks that a Decoder reports a value nested too
// deeply at its offset in the stream, as encoding/json does, and goes on
// reporting it.
func TestDecoder_MaxDepth(t *testing.T) {
	in := " 1 " + deepArrays(maxDecodeDepth) + "\n" + deepArrays(maxDecodeDepth+1) + " 2"
	dec := jsoncolor.NewDecoder(strings.NewReader(in))
	var v any
	require.NoError(t, dec.Decode(&v))
	require.NoError(t, dec.Decode(&v))
	offset := int64(len(" 1 ")+2*maxDecodeDepth+len("\n")) + maxDecodeDepth + 1
	for range 2 {
		requireMaxDepthError(t, dec.Decode(&v), offset)
	}
}

// TestValid_MaxDepth checks that Valid, as in encoding/json, reports input
// nested too deeply as invalid.
func TestValid_MaxDepth(t *testing.T) {
	require.True(t, jsoncolor.Valid([]byte(deepArrays(maxDecodeDepth))))
	require.False(t, jsoncolor.Valid([]byte(deepArrays(maxDecodeDepth+1))))
	require.True(t, jsoncolor.Valid([]byte(deepObjects(maxDecodeDepth))))
	require.False(t, jsoncolor.Valid([]byte(deepObjects(maxDecodeDepth+1))))
}

// TestParse_MaxDepthFlags checks that Parse ignores flags a caller sets in
// the bits that hold the decoder's depth.
func TestParse_MaxDepthFlags(t *testing.T) {
	in := []byte(deepArrays(maxDecodeDepth))
	for _, flags := range []jsoncolor.ParseFlags{1 << 16, 1 << 29, (1<<14 - 1) << 16} {
		var v any
		_, err := jsoncolor.Parse(in, &v, flags)
		require.NoError(t, err, "flags %#x", flags)
	}
}

// requireMaxDepthError requires err to be encoding/json's *SyntaxError for
// input nested too deeply, at offset.
func requireMaxDepthError(t *testing.T, err error, offset int64) {
	t.Helper()
	var se *jsoncolor.SyntaxError
	require.ErrorAs(t, err, &se)
	require.Equal(t, maxDepthMsg, se.Error())
	require.Equal(t, offset, se.Offset)
}

// Encoding a RawMessage nested too deeply fails too, as it already did.
func TestMarshal_RawMessageMaxDepth(t *testing.T) {
	var buf bytes.Buffer
	err := jsoncolor.NewEncoder(&buf).Encode(jsoncolor.RawMessage(deepArrays(3_000_000)))
	var se *jsoncolor.SyntaxError
	require.ErrorAs(t, err, &se)
}

// TestUnmarshal_DeepTypeErrorPath checks the path in an
// *UnmarshalTypeError from deep in nested input, as encoding/json (Go
// 1.27) gives it: the root type's name, and the path to the value. The
// decoders of the objects and arrays around the value each add their part
// to it, which once took time quadratic in the depth; so did finding the
// input after each of them, and decoding into an interface{} the values
// nested in one.
func TestUnmarshal_DeepTypeErrorPath(t *testing.T) {
	const n = maxDecodeDepth - 1
	path := func(token string) string { return strings.TrimSuffix(strings.Repeat(token+".", n), ".") }

	in := strings.Repeat(`{"A":`, n) + "1" + strings.Repeat("}", n)
	var ute *jsoncolor.UnmarshalTypeError
	require.ErrorAs(t, jsoncolor.Unmarshal([]byte(in), new(depthPtr)), &ute)
	require.Equal(t, path("A"), ute.Field)
	require.Equal(t, "depthPtr", ute.Struct)
	require.Equal(t, int64(len(in)-n), ute.Offset)

	in = strings.Repeat("[", n) + "1e1000" + strings.Repeat("]", n)
	require.ErrorAs(t, jsoncolor.Unmarshal([]byte(in), new(any)), &ute)
	require.Equal(t, path("0"), ute.Field)
	require.Empty(t, ute.Struct)
	require.Equal(t, int64(len(in)-n), ute.Offset)

	in = strings.Repeat("[", n) + `"x"` + strings.Repeat("]", n)
	require.ErrorAs(t, jsoncolor.Unmarshal([]byte(in), new(depthSlice)), &ute)
	require.Equal(t, path("0"), ute.Field)
	require.Equal(t, "depthSlice", ute.Struct)
	require.Equal(t, int64(len(in)-n), ute.Offset)
}

// stopReader delivers data in pieces of n bytes, and records a read after
// all of it, which on a stream would wait for input that may never come.
type stopReader struct {
	data     []byte
	n        int
	readMore bool
}

func (r *stopReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		r.readMore = true
		return 0, errors.New("read past the data")
	}
	n := copy(p[:min(len(p), r.n)], r.data)
	r.data = r.data[n:]
	return n, nil
}

// TestDecoder_MaxDepthWithoutMoreInput checks that a Decoder reports a
// value nested too deeply once it has read the '{' or '[' that is one too
// many, as encoding/json does, without reading on.
func TestDecoder_MaxDepthWithoutMoreInput(t *testing.T) {
	for _, in := range []string{
		strings.Repeat("[", maxDecodeDepth+1),
		strings.Repeat(`{"A":`, maxDecodeDepth) + "[",
	} {
		r := &stopReader{data: []byte(in), n: 1000}
		var v any
		requireMaxDepthError(t, jsoncolor.NewDecoder(r).Decode(&v), int64(len(in)))
		require.False(t, r.readMore)
	}
}

// TestUnmarshal_ArrayExtraElements checks that the elements of a JSON
// array past the length of a Go array, which are skipped, are separated by
// commas, as in encoding/json, so that a missing comma is reported before
// what follows it, such as input nested too deeply.
func TestUnmarshal_ArrayExtraElements(t *testing.T) {
	var se *jsoncolor.SyntaxError
	for _, in := range []string{`[0 1]`, `[0,1 2]`, `[0 ` + deepArrays(maxDecodeDepth+1) + `]`} {
		require.ErrorAs(t, jsoncolor.Unmarshal([]byte(in), new([1]int)), &se, in)
		require.NotEqual(t, maxDepthMsg, se.Error())
	}
	require.ErrorAs(t, jsoncolor.Unmarshal([]byte(`[1 2]`), new([0]int)), &se)
	require.NoError(t, jsoncolor.Unmarshal([]byte(`[1]`), new([0]int)))
	require.NoError(t, jsoncolor.Unmarshal([]byte(`[1,2]`), new([0]int)))
	require.NoError(t, jsoncolor.Unmarshal([]byte(`[0,1,2]`), new([1]int)))
}

// TestUnmarshal_InterfaceNumberError checks that a number that doesn't fit
// a float64, nested in an interface{}, is reported alone, not with the
// rest of the array it's in, and at its offset in the input.
func TestUnmarshal_InterfaceNumberError(t *testing.T) {
	var ute *jsoncolor.UnmarshalTypeError
	require.ErrorAs(t, jsoncolor.Unmarshal([]byte(`[1e1000,2]`), new(any)), &ute)
	require.Equal(t, "number 1e1000", ute.Value)
	require.Equal(t, "0", ute.Field)
	require.Equal(t, int64(len(`[1e1000`)), ute.Offset)
}

// keyCalls counts the calls of mapKey's String method.
var keyCalls int

type (
	mapKey     string
	mapSentErr struct{}
)

var errMapValue = errors.New("value refused")

func (k mapKey) String() string                  { keyCalls++; return string(k) }
func (*mapSentErr) UnmarshalJSON(b []byte) error { return errMapValue }

// TestUnmarshal_MapKeyNotFormatted checks that a map key is never
// formatted, which may call its String method, for an error: the path of
// an *UnmarshalTypeError holds the key as it is in the input, as in
// encoding/json (Go 1.27).
func TestUnmarshal_MapKeyNotFormatted(t *testing.T) {
	keyCalls = 0
	err := jsoncolor.Unmarshal([]byte(`{"k":1}`), new(map[mapKey]mapSentErr))
	require.ErrorIs(t, err, errMapValue)
	in := `{"k":` + deepArrays(maxDecodeDepth) + `}`
	requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(in), new(map[mapKey]any)), int64(len(`{"k":`)+maxDecodeDepth))
	require.Zero(t, keyCalls)

	// A value too deep only within the document, in a map in a struct,
	// decoded as a value of a type it doesn't fit, or as a RawMessage.
	prefix := `{"M":{"k":`
	in = prefix + deepArrays(maxDecodeDepth-1) + `}}`
	offset := int64(len(prefix) + maxDecodeDepth - 1)
	requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(in), new(struct{ M map[mapKey]int })), offset)
	requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(in), new(struct{ M map[mapKey]string })), offset)
	requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(in), new(struct {
		M map[mapKey]jsoncolor.RawMessage
	})), offset)
	require.Zero(t, keyCalls)

	var ute *jsoncolor.UnmarshalTypeError
	require.ErrorAs(t, jsoncolor.Unmarshal([]byte(`{"k":"x"}`), new(map[mapKey]int)), &ute)
	require.Equal(t, "k", ute.Field)
	require.Zero(t, keyCalls)
}

type depthBytes struct {
	A *depthBytes
	B []byte
}

// TestUnmarshal_WrappedTypeErrorPath checks the path in an
// *UnmarshalTypeError that another error wraps, as the error for bad
// base64 is without the jsonv2 experiment, and that the wrapper is what's
// returned.
func TestUnmarshal_WrappedTypeErrorPath(t *testing.T) {
	const n = 1000
	in := strings.Repeat(`{"A":`, n) + `{"B":"!"}` + strings.Repeat("}", n)
	err := jsoncolor.Unmarshal([]byte(in), new(depthBytes))
	var ute *jsoncolor.UnmarshalTypeError
	require.ErrorAs(t, err, &ute)
	require.Equal(t, strings.Repeat("A.", n)+"B", ute.Field)
	require.Equal(t, "depthBytes", ute.Struct)
	require.Equal(t, int64(len(in)-n-1), ute.Offset)
	require.Contains(t, err.Error(), "illegal base64 data")
}

// TestUnmarshal_InterfaceKeepsPointerOnError checks that decoding into an
// interface holding a non-nil pointer keeps the pointer when the decoding
// fails, as encoding/json does, rather than clearing the interface.
func TestUnmarshal_InterfaceKeepsPointerOnError(t *testing.T) {
	type S struct{ X int }
	type F struct {
		X int `json:"x,format:foo"`
	}
	for _, tc := range []struct {
		in  string
		val func() any
	}{
		{`{"X":"s"}`, func() any { return &S{X: 7} }}, // a type error
		{`{"x":1}`, func() any { return &F{X: 7} }},   // a format option (#104)
	} {
		val := tc.val()
		dst := val
		require.Error(t, jsoncolor.Unmarshal([]byte(tc.in), &dst), tc.in)
		require.Same(t, val, dst, tc.in)
		require.Equal(t, tc.val(), dst, tc.in)
	}

	// A nil pointer is still cleared, decoding null.
	var dst any = (*S)(nil)
	require.NoError(t, jsoncolor.Unmarshal([]byte(`null`), &dst))
	require.Nil(t, dst)
}

// TestParse_ArrayErrorConsumesArray checks that, when an element of a fixed
// array fails to decode, Parse returns the input after the array, as it
// does for a slice, a map and a struct.
func TestParse_ArrayErrorConsumesArray(t *testing.T) {
	type F struct {
		X int `json:"x,format:foo"`
	}
	for _, tc := range []struct {
		in string
		v  any
	}{
		{`[1,"x"] 123`, new([2]int)},
		{`["x",1,2] 123`, new([2]int)},
		{`[{},{}] 123`, new([2]F)},
		{`[1,"x"] 123`, new([]int)},
		{`{"a":"x","b":1} 123`, new(map[string]int)},
	} {
		rest, err := jsoncolor.Parse([]byte(tc.in), tc.v, 0)
		require.Error(t, err, tc.in)
		require.Equal(t, "123", string(rest), tc.in)
	}

	// A syntax error inside the array is still reported.
	_, err := jsoncolor.Parse([]byte(`[1,"x",] 123`), new([2]int), 0)
	var se *jsoncolor.SyntaxError
	require.ErrorAs(t, err, &se)
}

// repeatedErrorInput returns the input of Go 1.27.5's test for
// CVE-2026-97050 (TestUnmarshalRepeatedErrorAllocs), with n errors and a
// name of nameLen bytes: an object whose one member is an array of n
// numbers too large for a float64, each an error that doesn't stop the
// decoding, and then a 2.
func repeatedErrorInput(nameLen, n int) []byte {
	in := []byte(`{"`)
	in = append(in, bytes.Repeat([]byte("a"), nameLen)...)
	in = append(in, `":[`...)
	for range n {
		in = append(in, `1e999,`...)
	}
	return append(in, `2]}`...)
}

// unmarshalAllocBytes returns the bytes that decoding
// repeatedErrorInput(nameLen, n) into an any allocates. It requires the
// decoding to go on past the errors to the 2 at the end, and to return the
// error for the first element.
func unmarshalAllocBytes(t *testing.T, nameLen, n int) uint64 {
	t.Helper()
	in := repeatedErrorInput(nameLen, n)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	var v any
	err := jsoncolor.Unmarshal(in, &v)
	runtime.ReadMemStats(&after)

	var te *jsoncolor.UnmarshalTypeError
	require.ErrorAs(t, err, &te)
	require.Equal(t, strings.Repeat("a", nameLen)+".0", te.Field, "error for the first element")
	m, _ := v.(map[string]any)
	require.Len(t, m, 1)
	for _, a := range m {
		arr, _ := a.([]any)
		require.NotEmpty(t, arr)
		require.Equal(t, 2.0, arr[len(arr)-1], "the element after the errors")
	}
	return after.TotalAlloc - before.TotalAlloc
}

// TestUnmarshal_RepeatedErrorAllocs verifies that an input of many errors
// that don't stop the decoding (#129) can't make the decoding allocate
// out of proportion to the input, as it could in Go 1.27.0 to 1.27.4's
// default encoding/json (CVE-2026-97050), which built every error's full
// path: about 1 GB for this 62 KB input. Go 1.27.5 builds no path for an
// error after the first. In jsoncolor, each object and array keeps only the
// first error from its members, and gives only that one its part of the
// path, so the long name goes into one error's path. It still makes each
// error, at a fixed cost: here about 200 bytes an element, the element's
// own decoding included, in proportion to the input (#167).
func TestUnmarshal_RepeatedErrorAllocs(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector allocates more")
	}
	const name, n = 32 << 10, 5000

	// Build the decoder for an any first, which a test run on its own
	// would otherwise count.
	unmarshalAllocBytes(t, 1, 1)

	got := unmarshalAllocBytes(t, name, n)
	require.Less(t, got, uint64(2<<20), "2 MB for a 62 KB input")

	// The long name is copied a few times, as the map key and in the first
	// error's path, not once for each error, which would be 160 MB.
	short := unmarshalAllocBytes(t, 1, n)
	require.Less(t, got, short+16*name, "a %d-byte longer name", name)

	// Each error after the first costs the same, whatever the name and
	// however many errors there are.
	more := unmarshalAllocBytes(t, name, 2*n)
	require.Less(t, more, got+256*n, "256 bytes for each of %d more errors", n)
}

// TestUnmarshal_InvalidTargetFirst checks that Unmarshal and Parse report a
// target that isn't a non-nil pointer before the input's syntax, as Go
// 1.27's encoding/json does (#90). They used to return a *SyntaxError for
// malformed input.
func TestUnmarshal_InvalidTargetFirst(t *testing.T) {
	var nilPtr *int
	for _, in := range []string{"", "  ", "\xad", "0\x93", "-00", "{", `[1,]`, "1 x", "1", `{"a":1}`} {
		for _, target := range []any{nil, 0, nilPtr, map[string]int{}} {
			msg := fmt.Sprintf("%q into %T", in, target)
			var ie *jsoncolor.InvalidUnmarshalError
			err := jsoncolor.Unmarshal([]byte(in), target)
			require.ErrorAs(t, err, &ie, msg)
			require.Equal(t, reflect.TypeOf(target), ie.Type, msg)

			_, err = jsoncolor.Parse([]byte(in), target, 0)
			require.ErrorAs(t, err, &ie, msg)
		}
	}
}

// invalidTarget has an UnmarshalJSON that returns an *InvalidUnmarshalError.
type invalidTarget struct{}

func (*invalidTarget) UnmarshalJSON([]byte) error {
	return &jsoncolor.InvalidUnmarshalError{Type: reflect.TypeFor[int]()}
}

// TestUnmarshal_InvalidUnmarshalErrorFromDecoding checks that an
// *InvalidUnmarshalError from decoding into a valid target, which isn't
// about the target itself, doesn't hide a syntax error after the value, as
// in encoding/json (Go 1.27).
func TestUnmarshal_InvalidUnmarshalErrorFromDecoding(t *testing.T) {
	var it invalidTarget
	var typedNil any = (*int)(nil)
	for _, target := range []any{&it, &typedNil} {
		msg := fmt.Sprintf("into %T", target)
		var se *jsoncolor.SyntaxError
		require.ErrorAs(t, jsoncolor.Unmarshal([]byte(`1 x`), target), &se, msg)
	}

	// Without the syntax error, the method's error is returned.
	var ie *jsoncolor.InvalidUnmarshalError
	require.ErrorAs(t, jsoncolor.Unmarshal([]byte(`1`), &it), &ie)
}

// jsonByte and textByte are byte types with UnmarshalJSON and
// UnmarshalText. A slice of either still decodes from base64.
type (
	jsonByte byte
	textByte byte
)

func (b *jsonByte) UnmarshalJSON(p []byte) error { *b = jsonByte(len(p)); return nil }
func (b *textByte) UnmarshalText(p []byte) error { *b = textByte(len(p)); return nil }

// TestUnmarshal_Base64Error checks that a JSON string that isn't valid
// base64, decoded into a byte slice, fails with an *UnmarshalTypeError
// naming the slice's type and wrapping base64.CorruptInputError, as Go
// 1.27's encoding/json does (#90). jsoncolor used to return the
// CorruptInputError itself.
func TestUnmarshal_Base64Error(t *testing.T) {
	type named []byte
	for _, tc := range []struct {
		in  string
		v   any // pointer to the target
		typ reflect.Type
	}{
		{`"0"`, new([]byte), reflect.TypeFor[[]byte]()},
		{`"AQ="`, new([]byte), reflect.TypeFor[[]byte]()},
		{`"!!!!"`, new([]byte), reflect.TypeFor[[]byte]()},
		{`"AQ==x"`, &[]byte{9}, reflect.TypeFor[[]byte]()},
		{`"0"`, new(named), reflect.TypeFor[named]()},
		{`"0"`, new([]jsonByte), reflect.TypeFor[[]jsonByte]()},
		{`"0"`, new([]textByte), reflect.TypeFor[[]textByte]()},
		{`{"F":"0"}`, new(struct{ F []byte }), reflect.TypeFor[[]byte]()},
		{`{"F":"0"}`, new(struct{ F named }), reflect.TypeFor[named]()},
		{`["0"]`, new([][]byte), reflect.TypeFor[[]byte]()},
		{`{"a":"0"}`, new(map[string][]byte), reflect.TypeFor[[]byte]()},
	} {
		before := reflect.ValueOf(tc.v).Elem().Interface()
		err := jsoncolor.Unmarshal([]byte(tc.in), tc.v)
		var te *jsoncolor.UnmarshalTypeError
		require.ErrorAs(t, err, &te, tc.in)
		require.Equal(t, "string", te.Value, tc.in)
		require.Equal(t, tc.typ, te.Type, tc.in)
		var ce base64.CorruptInputError
		require.ErrorAs(t, err, &ce, tc.in)
		if tc.in[0] == '"' {
			require.Equal(t, before, reflect.ValueOf(tc.v).Elem().Interface(), tc.in)
		}
	}

	// A named byte slice's other errors name its type too.
	type named2 []byte
	var n named2
	var te *jsoncolor.UnmarshalTypeError
	require.ErrorAs(t, jsoncolor.Unmarshal([]byte(`1`), &n), &te)
	require.Equal(t, reflect.TypeFor[named2](), te.Type)
}

// These tests pin values that Unmarshal decodes as Go 1.27's encoding/json
// does by default, in both experiment modes (#98, #107).
// TestUnmarshal_LegacyOptionsMatchStdlib compares the same cases with
// encoding/json directly, under the jsonv2 experiment.

// nullJSON has a pointer-receiver UnmarshalJSON that records what it got.
type nullJSON struct{ Got string }

func (n *nullJSON) UnmarshalJSON(b []byte) error { n.Got = string(b); return nil }

// TestUnmarshal_NullCallsUnmarshalJSON checks that null is passed to the
// pointer-receiver UnmarshalJSON of a value that isn't a pointer, at the top
// level, as a field, and as an element, and that a pointer is still set to
// nil without calling it.
func TestUnmarshal_NullCallsUnmarshalJSON(t *testing.T) {
	var v nullJSON
	require.NoError(t, jsoncolor.Unmarshal([]byte(`null`), &v))
	require.Equal(t, "null", v.Got)

	var s struct {
		V nullJSON
		P *nullJSON
	}
	s.P = &nullJSON{Got: "orig"}
	require.NoError(t, jsoncolor.Unmarshal([]byte(`{"V":null,"P":null}`), &s))
	require.Equal(t, "null", s.V.Got)
	require.Nil(t, s.P)

	a := []nullJSON{{Got: "orig"}}
	require.NoError(t, jsoncolor.Unmarshal([]byte(`[null]`), &a))
	require.Equal(t, []nullJSON{{Got: "null"}}, a)
}

// TestUnmarshal_ShortArrayZeroesRest checks that a JSON array shorter than
// a Go array leaves the rest of it zero.
func TestUnmarshal_ShortArrayZeroesRest(t *testing.T) {
	a := [3]int{7, 8, 9}
	require.NoError(t, jsoncolor.Unmarshal([]byte(`[1]`), &a))
	require.Equal(t, [3]int{1, 0, 0}, a)

	require.NoError(t, jsoncolor.Unmarshal([]byte(`[ ]`), &a))
	require.Equal(t, [3]int{}, a)

	type pair struct{ A, B int }
	p := [2]pair{{1, 2}, {3, 4}}
	require.NoError(t, jsoncolor.Unmarshal([]byte(`[{"A":9}]`), &p))
	require.Equal(t, [2]pair{{9, 2}, {0, 0}}, p)

	one, two := 1, 2
	ptrs := [2]*int{&one, &two}
	require.NoError(t, jsoncolor.Unmarshal([]byte(`[null]`), &ptrs))
	require.Equal(t, [2]*int{nil, nil}, ptrs)
}

// TestUnmarshal_EmptyArrayNewSlice checks that an empty JSON array makes a
// new empty slice, not the old one cut to length 0, and that a shorter
// non-empty one still reuses the old backing array.
func TestUnmarshal_EmptyArrayNewSlice(t *testing.T) {
	s := []int{1, 2, 3}
	require.NoError(t, jsoncolor.Unmarshal([]byte(`[]`), &s))
	require.NotNil(t, s)
	require.Empty(t, s)
	require.Zero(t, cap(s))

	s = []int{1, 2, 3}
	require.NoError(t, jsoncolor.Unmarshal([]byte(`[5]`), &s))
	require.Equal(t, []int{5}, s)
	require.Equal(t, 3, cap(s))
}

// TestUnmarshal_AnyHoldingNilPointer checks that an interface holding a nil
// pointer is decoded into as if it were nil.
func TestUnmarshal_AnyHoldingNilPointer(t *testing.T) {
	type pair struct{ A, B int }
	for in, want := range map[string]any{
		`{"B":2}`: map[string]any{"B": float64(2)},
		`[1]`:     []any{float64(1)},
		`"s"`:     "s",
		`null`:    nil,
	} {
		var v any = (*pair)(nil)
		require.NoError(t, jsoncolor.Unmarshal([]byte(in), &v), in)
		require.Equal(t, want, v, in)

		// A named empty interface is decoded as any is.
		var named payloadAny = (*pair)(nil)
		require.NoError(t, jsoncolor.Unmarshal([]byte(in), &named), in)
		require.Equal(t, payloadAny(want), named, in)
	}

	// An interface with methods can't hold what it would decode to, so a
	// nil pointer in it is an *UnmarshalTypeError, not an
	// *InvalidUnmarshalError.
	var m methodIface = (*methodPair)(nil)
	var te *jsoncolor.UnmarshalTypeError
	require.ErrorAs(t, jsoncolor.Unmarshal([]byte(`{"A":2}`), &m), &te)
}

// payloadAny is a named empty interface.
type payloadAny any

type methodIface interface{ M() }

type methodPair struct{ A int }

func (*methodPair) M() {}

// TestUnmarshal_QuotedNumber checks that a JSON string holding a valid
// number decodes into a Number, and that any other string is an
// *UnmarshalTypeError naming the string as it is in the input, wrapping
// strconv.ErrSyntax.
func TestUnmarshal_QuotedNumber(t *testing.T) {
	for in, want := range map[string]jsoncolor.Number{
		`"1.5"`:  "1.5",
		`"-2e3"`: "-2e3",
		`"0"`:    "0",
	} {
		var n jsoncolor.Number
		require.NoError(t, jsoncolor.Unmarshal([]byte(in), &n), in)
		require.Equal(t, want, n, in)
	}

	for _, in := range []string{`"abc"`, `""`, `" 1"`, `"01"`, `"1 "`, `"-"`, `"1."`} {
		var n jsoncolor.Number
		err := jsoncolor.Unmarshal([]byte(in), &n)
		var te *jsoncolor.UnmarshalTypeError
		require.ErrorAs(t, err, &te, in)
		require.Equal(t, "string "+in, te.Value, in)
		require.True(t, errors.Is(err, strconv.ErrSyntax), in)
		require.Empty(t, n, in)
	}
}

// TestUnmarshal_StringTaggedNumber checks that a Number field with the
// string option takes null or one JSON string holding a number, as
// encoding/json does in Go 1.27, and not a number quoted twice or a bare
// number.
func TestUnmarshal_StringTaggedNumber(t *testing.T) {
	type tagged struct {
		N jsoncolor.Number `json:",string"`
	}
	type taggedPtr struct {
		N *jsoncolor.Number `json:",string"`
	}

	var v tagged
	require.NoError(t, jsoncolor.Unmarshal([]byte(`{"N":"12"}`), &v))
	require.Equal(t, jsoncolor.Number("12"), v.N)
	var vp taggedPtr
	require.NoError(t, jsoncolor.Unmarshal([]byte(`{"N":"12"}`), &vp))
	require.Equal(t, jsoncolor.Number("12"), *vp.N)

	for _, in := range []string{`{"N":"\"12\""}`, `{"N":12}`, `{"N":"abc"}`, `{"N":"null"}`} {
		v := tagged{N: "9"}
		var te *jsoncolor.UnmarshalTypeError
		require.ErrorAs(t, jsoncolor.Unmarshal([]byte(in), &v), &te, in)
		require.Equal(t, jsoncolor.Number("9"), v.N, in)

		n := jsoncolor.Number("9")
		vp := taggedPtr{N: &n}
		require.ErrorAs(t, jsoncolor.Unmarshal([]byte(in), &vp), &te, in)
		require.Equal(t, jsoncolor.Number("9"), *vp.N, in)
	}
}

// TestParse_DontCopyQuotedNumber checks that with DontCopyNumber, a Number
// decoded from a JSON string without escapes shares the input's memory,
// as one decoded from a JSON number does.
func TestParse_DontCopyQuotedNumber(t *testing.T) {
	for _, in := range []string{`12.5`, `"12.5"`} {
		b := []byte(in)
		var n json.Number
		_, err := jsoncolor.Parse(b, &n, jsoncolor.DontCopyNumber)
		require.NoError(t, err, in)
		require.Equal(t, json.Number("12.5"), n, in)
		start := uintptr(unsafe.Pointer(&b[0]))
		data := uintptr(unsafe.Pointer(unsafe.StringData(string(n))))
		require.True(t, data >= start && data < start+uintptr(len(b)), "%s: Number not in the input", in)
	}
}

// valueJSONByte and valueTextByte are byte types whose value-receiver
// methods record what they're called with.
type (
	valueJSONByte byte
	valueTextByte byte
)

var byteElemCalls []string

func (valueJSONByte) UnmarshalJSON(b []byte) error {
	byteElemCalls = append(byteElemCalls, "json:"+string(b))
	return nil
}

func (valueTextByte) UnmarshalText(b []byte) error {
	byteElemCalls = append(byteElemCalls, "text:"+string(b))
	return nil
}

// TestUnmarshal_ByteElemValueMethods checks that decoding a JSON array into
// a slice of a byte type calls the type's value-receiver UnmarshalJSON or
// UnmarshalText for each element, as encoding/json does, instead of
// panicking (#119).
func TestUnmarshal_ByteElemValueMethods(t *testing.T) {
	byteElemCalls = nil
	var j []valueJSONByte
	require.NoError(t, jsoncolor.Unmarshal([]byte(`[1,null,"x"]`), &j))
	require.Len(t, j, 3)
	require.Equal(t, []string{"json:1", "json:null", `json:"x"`}, byteElemCalls)

	byteElemCalls = nil
	var x []valueTextByte
	require.NoError(t, jsoncolor.Unmarshal([]byte(`["a","b\n"]`), &x))
	require.Len(t, x, 2)
	require.Equal(t, []string{"text:a", "text:b\n"}, byteElemCalls)
}

// TestParse_SyntaxError checks, in both experiment modes, that a syntax
// error has Go 1.27's message and Offset (#116), as encoding/json reports
// it by default, and that Parse, which takes what follows the value as
// the rest, reports a syntax error only within the value.
func TestParse_SyntaxError(t *testing.T) {
	for _, tt := range []struct {
		in, msg string
		offset  int64
	}{
		{`[1 x`, "invalid character 'x' after array element", 4},
		{`{"a" 1`, "invalid character '1' after object key", 6},
		{`[1,]`, "invalid character ']' looking for beginning of value", 4},
		{`[1,`, "unexpected end of JSON input", 3},
		{`"\x"`, "invalid escape sequence `\\x` in string", 3},
		{`12.5e`, "unexpected end of JSON input", 0},
		{`{"a":1,}`, "invalid character '}' looking for beginning of object key string", 8},
	} {
		var v any
		err := jsoncolor.Unmarshal([]byte(tt.in), &v)
		var se *jsoncolor.SyntaxError
		require.ErrorAs(t, err, &se, tt.in)
		require.Equal(t, tt.msg, se.Error(), tt.in)
		require.Equal(t, tt.offset, se.Offset, tt.in)

		_, err = jsoncolor.Parse([]byte(tt.in), &v, 0)
		require.ErrorAs(t, err, &se, tt.in)
		require.Equal(t, tt.msg, se.Error(), tt.in)
	}

	// What follows the value is Unmarshal's error, and not Parse's.
	var v any
	err := jsoncolor.Unmarshal([]byte(`1 x`), &v)
	require.EqualError(t, err, "invalid character 'x' after top-level value")
	r, err := jsoncolor.Parse([]byte(`1 x`), &v, 0)
	require.NoError(t, err)
	require.Equal(t, "x", string(r))
}

// TestParse_LeadingZero checks that a number with a leading zero, decoded
// into an integer, is the 0, as for any other type, and what follows it the
// caller's: Parse returns it as the rest, and Unmarshal reports it as input
// after the value, with encoding/json's message.
func TestParse_LeadingZero(t *testing.T) {
	for _, in := range []string{"00", "01", "-01"} {
		var i int
		r, err := jsoncolor.Parse([]byte(in), &i, 0)
		require.NoError(t, err, in)
		require.Equal(t, in[len(in)-1:], string(r), in)
		require.Zero(t, i)

		var u uint
		r, err = jsoncolor.Parse([]byte(in), &u, 0)
		if in[0] != '-' {
			require.NoError(t, err, in)
			require.Equal(t, in[len(in)-1:], string(r), in)
		}

		err = jsoncolor.Unmarshal([]byte(in), &i)
		require.EqualError(t, err, "invalid character '"+in[len(in)-1:]+"' after top-level value", in)
	}
	var a []int
	err := jsoncolor.Unmarshal([]byte(`[01]`), &a)
	require.EqualError(t, err, "invalid character '1' after array element")
}

// eofMethod's UnmarshalJSON returns io.EOF.
type eofMethod struct{}

func (*eofMethod) UnmarshalJSON([]byte) error { return io.EOF }

// TestUnmarshal_MethodEOFOffset checks that the *SyntaxError for io.EOF from
// a decoding method has the end of the input as its Offset, as in
// encoding/json: of the whole input for Unmarshal, and of the value for a
// Decoder.
func TestUnmarshal_MethodEOFOffset(t *testing.T) {
	var se *jsoncolor.SyntaxError
	for _, in := range []string{` 1  `, `{"B":1,"E":[1,2,3]}`} {
		err := jsoncolor.Unmarshal([]byte(in), new(struct {
			B int
			E eofMethod
		}))
		if in[1] == '1' {
			err = jsoncolor.Unmarshal([]byte(in), new(eofMethod))
		}
		require.ErrorAs(t, err, &se, in)
		require.Equal(t, "unexpected end of JSON input", se.Error())
		require.Equal(t, int64(len(in)), se.Offset, in)
	}

	// Parse reports it at the end of the value, as a Decoder does, and
	// not of what follows it.
	for _, in := range []string{`{} 123`, ` {}  1234567890`, `{}[1,]`, `{}  `} {
		r, err := jsoncolor.Parse([]byte(in), new(eofMethod), 0)
		require.ErrorAs(t, err, &se, in)
		require.Equal(t, int64(len(in)-len(strings.TrimLeft(in, " "))+2), se.Offset, in)
		require.Equal(t, strings.TrimLeft(strings.TrimLeft(in, " ")[2:], " "), string(r), in)
	}

	dec := jsoncolor.NewDecoder(strings.NewReader(`7 123 8`))
	var e eofMethod
	require.ErrorAs(t, dec.Decode(&e), &se)
	require.Equal(t, int64(1), se.Offset)
	require.ErrorAs(t, dec.Decode(&e), &se)
	require.Equal(t, int64(3), se.Offset)
}

// streamRead is one Read's result for streamReader: its bytes, and its
// error, returned with them.
type streamRead struct {
	b   string
	err error
}

// streamReader returns its reads in turn, each across as many Reads as it
// takes, and then io.EOF.
type streamReader struct{ reads []streamRead }

func (r *streamReader) Read(p []byte) (int, error) {
	if len(r.reads) == 0 {
		return 0, io.EOF
	}
	rd := &r.reads[0]
	n := copy(p, rd.b)
	rd.b = rd.b[n:]
	if rd.b != "" {
		return n, nil
	}
	err := rd.err
	r.reads = r.reads[1:]
	return n, err
}

// errStreamReader is a reader's own error, and errStreamReaderEnd one with
// encoding/json's message for the end of the input partway through a value.
var (
	errStreamReader    = errors.New("reader failed")
	errStreamReaderEnd = errors.New("unexpected end of JSON input")
)

// tokenDecoder is the API that jsoncolor's Decoder shares with
// encoding/json's.
type tokenDecoder interface {
	Token() (jsoncolor.Token, error)
	More() bool
	Decode(v any) error
	InputOffset() int64
	UseNumber()
}

// streamCase is a stream, and the calls to make on a Decoder that reads
// it: t for Token, m for More, d for Decode into an any, and s for Decode
// into a string.
type streamCase struct {
	reads     []streamRead
	calls     string
	useNumber bool

	// want is each call's result and InputOffset after it, as
	// streamCalls gives them: for the last tail calls only, if tail is set.
	tail int
	want []string
}

// streamCalls makes the calls on dec, and returns each one's result and
// InputOffset after it.
func streamCalls(dec tokenDecoder, c streamCase) []string {
	if c.useNumber {
		dec.UseNumber()
	}
	var out []string
	for _, call := range c.calls {
		var s string
		switch call {
		case 't':
			tok, err := dec.Token()
			s = "Token " + streamToken(tok) + " " + streamError(err)
		case 'm':
			s = fmt.Sprintf("More %v", dec.More())
		case 'd':
			var v any
			err := dec.Decode(&v)
			s = fmt.Sprintf("Decode %#v %s", v, streamError(err))
		case 's':
			var v string
			err := dec.Decode(&v)
			s = fmt.Sprintf("Decode %q %s", v, streamError(err))
		}
		out = append(out, fmt.Sprintf("%s @%d", s, dec.InputOffset()))
	}
	if c.tail > 0 {
		out = out[len(out)-c.tail:]
	}
	return out
}

func streamToken(tok jsoncolor.Token) string {
	switch tok := tok.(type) {
	case jsoncolor.Delim:
		return "Delim " + tok.String()
	case string:
		return fmt.Sprintf("string %q", tok)
	case jsoncolor.Number:
		return fmt.Sprintf("Number %q", tok)
	}
	return fmt.Sprintf("%T %v", tok, tok)
}

func streamError(err error) string {
	var se *jsoncolor.SyntaxError
	var ute *jsoncolor.UnmarshalTypeError
	switch {
	case err == nil:
		return "-"
	case err == io.EOF: //nolint:errorlint // only io.EOF itself
		return "EOF"
	case err == io.ErrUnexpectedEOF: //nolint:errorlint // only io.ErrUnexpectedEOF itself
		return "ErrUnexpectedEOF"
	case err == errStreamReader: //nolint:errorlint // the reader's error, as it is
		return "reader error"
	case err == errStreamReaderEnd: //nolint:errorlint // the reader's error, as it is
		return "reader end error"
	case errors.As(err, &se):
		return fmt.Sprintf("SyntaxError %q @%d", se.Error(), se.Offset)
	case errors.As(err, &ute):
		return fmt.Sprintf("UnmarshalTypeError %q @%d", ute.Error(), ute.Offset)
	}
	return fmt.Sprintf("%T %v", err, err)
}

// pause is a read of nothing but io.EOF, after which the reader returns
// more, as a terminal does after Ctrl-D.
var pause = streamRead{err: io.EOF}

func reads(s ...string) []streamRead {
	var rs []streamRead
	for _, b := range s {
		if b == "<EOF>" {
			rs = append(rs, pause)
			continue
		}
		if b == "<ERR>" {
			rs = append(rs, streamRead{err: errStreamReader})
			continue
		}
		if b == "<END>" {
			rs = append(rs, streamRead{err: errStreamReaderEnd})
			continue
		}
		rs = append(rs, streamRead{b: b})
	}
	return rs
}

// streamCases have Go 1.27's results, as encoding/json gives them by
// default: TestDecoder_TokenMatchesStdlib checks them against it.
var streamCases = []streamCase{
	{reads: reads(`[1, "a", true, null, {"k": [ ]}, -0.5e1]`), calls: "tttttttttttttt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "Token string \"a\" - @7", "Token bool true - @13", "Token <nil> <nil> - @19", "Token Delim { - @22", "Token string \"k\" - @25", "Token Delim [ - @28", "Token Delim ] - @30", "Token Delim } - @31", "Token float64 -5 - @39", "Token Delim ] - @40", "Token <nil> <nil> EOF @40", "Token <nil> <nil> EOF @40"}},
	{reads: reads(`[1, "a", true, null, {"k": [ ]}, -0.5e1]`), calls: "tmtmtmtmtmtmtmtmtmtmtmtmtmtm", want: []string{"Token Delim [ - @1", "More true @1", "Token float64 1 - @2", "More true @2", "Token string \"a\" - @7", "More true @7", "Token bool true - @13", "More true @13", "Token <nil> <nil> - @19", "More true @19", "Token Delim { - @22", "More true @22", "Token string \"k\" - @25", "More true @25", "Token Delim [ - @28", "More false @29", "Token Delim ] - @30", "More false @30", "Token Delim } - @31", "More true @31", "Token float64 -5 - @39", "More false @39", "Token Delim ] - @40", "More false @40", "Token <nil> <nil> EOF @40", "More false @40", "Token <nil> <nil> EOF @40", "More false @40"}},
	{reads: reads(`{"a":1,"b":[2,3],"c":{}} 4 "x"`), calls: "tmtmdmtdmtdmtmtmmdmd", want: []string{"Token Delim { - @1", "More true @1", "Token string \"a\" - @4", "More true @4", "Decode 1 - @6", "More true @6", "Token string \"b\" - @10", "Decode []interface {}{2, 3} - @16", "More true @16", "Token string \"c\" - @20", "Decode map[string]interface {}{} - @23", "More false @23", "Token Delim } - @24", "More true @25", "Token float64 4 - @26", "More true @27", "More true @27", "Decode \"x\" - @30", "More false @30", "Decode <nil> EOF @30"}},
	{reads: reads(`[{"a":1}, [2], 3] 4`), calls: "tdddtdd", want: []string{"Token Delim [ - @1", "Decode map[string]interface {}{\"a\":1} - @8", "Decode []interface {}{2} - @13", "Decode 3 - @16", "Token Delim ] - @17", "Decode 4 - @19", "Decode <nil> EOF @19"}},
	{reads: reads(`{"a":1}`), calls: "tsdt", want: []string{"Token Delim { - @1", "Decode \"a\" - @4", "Decode 1 - @6", "Token Delim } - @7"}},
	{reads: reads(`{"a":1}`), calls: "tdtdt", want: []string{"Token Delim { - @1", "Decode \"a\" - @4", "Token float64 1 - @6", "Decode <nil> SyntaxError \"invalid character '}' looking for beginning of value\" @7 @6", "Token <nil> <nil> SyntaxError \"invalid character '}' looking for beginning of value\" @7 @6"}},
	{reads: reads(`[1, 1e400, 1E-400, -0, 123456789012345678901234567890]`), calls: "tttttt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "Token <nil> <nil> UnmarshalTypeError \"json: cannot unmarshal number 1e400 into Go value of type float64\" @9 @9", "Token float64 0 - @17", "Token float64 -0 - @21", "Token float64 1.2345678901234568e+29 - @53"}},
	{reads: reads(`[1, 1e400, 1E-400, -0, 123456789012345678901234567890]`), calls: "tttttt", useNumber: true, want: []string{"Token Delim [ - @1", "Token Number \"1\" - @2", "Token Number \"1e400\" - @9", "Token Number \"1E-400\" - @17", "Token Number \"-0\" - @21", "Token Number \"123456789012345678901234567890\" - @53"}},
	{reads: reads("[\"a\xffb\", \"\\ud800x\", \"\\u00e9\\n\", \"\\uD83D\\uDE00\"]"), calls: "tttttt", want: []string{"Token Delim [ - @1", "Token string \"a�b\" - @6", "Token string \"�x\" - @17", "Token string \"é\\n\" - @29", "Token string \"😀\" - @45", "Token Delim ] - @46"}},
	{reads: reads(`["a", 1]`), calls: "tss", want: []string{"Token Delim [ - @1", "Decode \"a\" - @4", "Decode \"\" UnmarshalTypeError \"json: cannot unmarshal number into Go value of type string\" @1 @7"}},
	{reads: reads(`[1 x 2]`), calls: "tttt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "Token <nil> <nil> SyntaxError \"invalid character 'x' after array element\" @4 @2", "Token <nil> <nil> SyntaxError \"invalid character 'x' after array element\" @4 @2"}},
	{reads: reads(`[1,]`), calls: "ttt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "Token <nil> <nil> SyntaxError \"invalid character ',' looking for beginning of value\" @3 @2"}},
	{reads: reads(`{"a" 1}`), calls: "ttt", want: []string{"Token Delim { - @1", "Token string \"a\" - @4", "Token <nil> <nil> SyntaxError \"invalid character '1' after object key\" @6 @4"}},
	{reads: reads(`{"a":1 "b":2}`), calls: "tttt", want: []string{"Token Delim { - @1", "Token string \"a\" - @4", "Token float64 1 - @6", "Token <nil> <nil> SyntaxError \"invalid character '\\\"' after object key:value pair\" @8 @6"}},
	{reads: reads(`{1:2}`), calls: "tt", want: []string{"Token Delim { - @1", "Token <nil> <nil> SyntaxError \"object member name must be a string\" @2 @1"}},
	{reads: reads(`{1:2}`), calls: "td", want: []string{"Token Delim { - @1", "Decode <nil> SyntaxError \"object member name must be a string\" @2 @1"}},
	{reads: reads(`{{}:2}`), calls: "tdt", want: []string{"Token Delim { - @1", "Decode <nil> SyntaxError \"object member name must be a string\" @2 @1", "Token <nil> <nil> SyntaxError \"object member name must be a string\" @2 @1"}},
	{reads: reads(`{null:2}`), calls: "tt", want: []string{"Token Delim { - @1", "Token <nil> <nil> SyntaxError \"object member name must be a string\" @2 @1"}},
	{reads: reads(`[1}`), calls: "ttt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "Token <nil> <nil> SyntaxError \"invalid character '}' after array element\" @3 @2"}},
	{reads: reads(`[}`), calls: "tt", want: []string{"Token Delim [ - @1", "Token <nil> <nil> SyntaxError \"invalid character '}' looking for beginning of value\" @2 @1"}},
	{reads: reads(`]`), calls: "tt", want: []string{"Token <nil> <nil> SyntaxError \"invalid character ']' looking for beginning of value\" @1 @0", "Token <nil> <nil> SyntaxError \"invalid character ']' looking for beginning of value\" @1 @0"}},
	{reads: reads(`,1`), calls: "tt", want: []string{"Token <nil> <nil> SyntaxError \"invalid character ',' looking for beginning of value\" @1 @0", "Token <nil> <nil> SyntaxError \"invalid character ',' looking for beginning of value\" @1 @0"}},
	{reads: reads(`[1:2]`), calls: "ttt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "Token <nil> <nil> SyntaxError \"invalid character ':' after array element\" @3 @2"}},
	{reads: reads(`{"a"::1}`), calls: "ttt", want: []string{"Token Delim { - @1", "Token string \"a\" - @4", "Token <nil> <nil> SyntaxError \"invalid character ':' looking for beginning of value\" @6 @4"}},
	{reads: reads(`{"a",`), calls: "ttt", want: []string{"Token Delim { - @1", "Token string \"a\" - @4", "Token <nil> <nil> SyntaxError \"invalid character ',' after object key\" @5 @4"}},
	{reads: reads(`{"a":}`), calls: "ttt", want: []string{"Token Delim { - @1", "Token string \"a\" - @4", "Token <nil> <nil> SyntaxError \"missing value after object key\" @6 @4"}},
	{reads: reads(`{"a":]`), calls: "ttt", want: []string{"Token Delim { - @1", "Token string \"a\" - @4", "Token <nil> <nil> SyntaxError \"invalid character ']' after object key:value pair\" @6 @4"}},
	{reads: reads(`{"a":]`), calls: "ttd", want: []string{"Token Delim { - @1", "Token string \"a\" - @4", "Decode <nil> SyntaxError \"invalid character ']' after object key:value pair\" @6 @4"}},
	{reads: reads(`{"a":[1,]}`), calls: "ttd", want: []string{"Token Delim { - @1", "Token string \"a\" - @4", "Decode <nil> SyntaxError \"invalid character ']' after object key:value pair\" @9 @4"}},
	{reads: reads(`[{"a":}]`), calls: "td", want: []string{"Token Delim [ - @1", "Decode <nil> SyntaxError \"invalid character '}' looking for beginning of value\" @7 @1"}},
	{reads: reads(`[[1,}]]`), calls: "tdd", want: []string{"Token Delim [ - @1", "Decode <nil> SyntaxError \"invalid character '}' looking for beginning of value\" @5 @1", "Decode <nil> SyntaxError \"invalid character '}' looking for beginning of value\" @5 @1"}},
	{reads: reads(`[1]`), calls: "tdmt", want: []string{"Token Delim [ - @1", "Decode 1 - @2", "More false @2", "Token Delim ] - @3"}},
	{reads: reads(`[nul]`), calls: "ttt", want: []string{"Token Delim [ - @1", "Token <nil> <nil> SyntaxError \"invalid character ']' in literal null (expecting 'l')\" @5 @1", "Token <nil> <nil> SyntaxError \"invalid character ']' in literal null (expecting 'l')\" @5 @1"}},
	{reads: reads(`[01]`), calls: "ttt", want: []string{"Token Delim [ - @1", "Token float64 0 - @2", "Token <nil> <nil> SyntaxError \"invalid character '1' after array element\" @3 @2"}},
	{reads: reads(`[1.]`), calls: "ttt", want: []string{"Token Delim [ - @1", "Token <nil> <nil> SyntaxError \"invalid character ']' in numeric literal\" @4 @1", "Token <nil> <nil> SyntaxError \"invalid character ']' in numeric literal\" @4 @1"}},
	{reads: reads(`x`), calls: "ttd", want: []string{"Token <nil> <nil> SyntaxError \"invalid character 'x' looking for beginning of value\" @1 @0", "Token <nil> <nil> SyntaxError \"invalid character 'x' looking for beginning of value\" @1 @0", "Decode <nil> SyntaxError \"invalid character 'x' looking for beginning of value\" @1 @0"}},
	{reads: reads(`[1 x]`), calls: "ttmmtd", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "More true @3", "More true @3", "Token <nil> <nil> SyntaxError \"invalid character 'x' after array element\" @4 @3", "Decode <nil> SyntaxError \"invalid character 'x' after array element\" @4 @3"}},
	{reads: reads(`[1 x] 2`), calls: "ddtm", want: []string{"Decode <nil> SyntaxError \"invalid character 'x' after array element\" @4 @0", "Decode <nil> SyntaxError \"invalid character 'x' after array element\" @4 @0", "Token <nil> <nil> SyntaxError \"invalid character 'x' after array element\" @4 @0", "More true @0"}},
	{reads: reads(`1`), calls: "ddtm", want: []string{"Decode 1 - @1", "Decode <nil> EOF @1", "Token <nil> <nil> EOF @1", "More false @1"}},
	{reads: reads(``), calls: "mmt", want: []string{"More false @0", "More false @0", "Token <nil> <nil> EOF @0"}},
	{reads: reads("  \n "), calls: "tmtd", want: []string{"Token <nil> <nil> EOF @0", "More false @0", "Token <nil> <nil> EOF @0", "Decode <nil> EOF @0"}},
	{reads: reads(`[1, 2`), calls: "ttttt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "Token float64 2 - @5", "Token <nil> <nil> EOF @5", "Token <nil> <nil> EOF @5"}},
	{reads: reads(`[1, 2,`), calls: "ttttt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "Token float64 2 - @5", "Token <nil> <nil> EOF @6", "Token <nil> <nil> EOF @6"}},
	{reads: reads(`[1,  `), calls: "tttm", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "Token <nil> <nil> EOF @3", "More true @3"}},
	{reads: reads(`{"a" :  `), calls: "tttm", want: []string{"Token Delim { - @1", "Token string \"a\" - @4", "Token <nil> <nil> EOF @6", "More true @6"}},
	{reads: reads(`{"a" :  `), calls: "ttmtd", want: []string{"Token Delim { - @1", "Token string \"a\" - @4", "More true @5", "Token <nil> <nil> SyntaxError \"unexpected end of JSON input\" @8 @5", "Decode <nil> SyntaxError \"unexpected end of JSON input\" @8 @5"}},
	{reads: reads(`{"a":`), calls: "ttt", want: []string{"Token Delim { - @1", "Token string \"a\" - @4", "Token <nil> <nil> EOF @5"}},
	{reads: reads(`["ab`), calls: "tt", want: []string{"Token Delim [ - @1", "Token <nil> <nil> ErrUnexpectedEOF @1"}},
	{reads: reads(`[tr`), calls: "tt", want: []string{"Token Delim [ - @1", "Token <nil> <nil> ErrUnexpectedEOF @1"}},
	{reads: reads(`[12`), calls: "ttt", want: []string{"Token Delim [ - @1", "Token float64 12 - @3", "Token <nil> <nil> EOF @3"}},
	{reads: reads(`tr`), calls: "t", want: []string{"Token <nil> <nil> ErrUnexpectedEOF @0"}},
	{reads: reads(`1.`), calls: "t", want: []string{"Token <nil> <nil> ErrUnexpectedEOF @0"}},
	{reads: reads(`12`), calls: "tt", want: []string{"Token float64 12 - @2", "Token <nil> <nil> EOF @2"}},
	{reads: reads(`{}{}"a""b"[]1true`), calls: "ttttttttttt", want: []string{"Token Delim { - @1", "Token Delim } - @2", "Token Delim { - @3", "Token Delim } - @4", "Token string \"a\" - @7", "Token string \"b\" - @10", "Token Delim [ - @11", "Token Delim ] - @12", "Token float64 1 - @13", "Token bool true - @17", "Token <nil> <nil> EOF @17"}},
	{reads: reads(`[1`, `2`, `3]`), calls: "ttt", want: []string{"Token Delim [ - @1", "Token float64 123 - @4", "Token Delim ] - @5"}},
	{reads: reads(`[ 1 , 2 ]  `), calls: "tttttm", want: []string{"Token Delim [ - @1", "Token float64 1 - @3", "Token float64 2 - @7", "Token Delim ] - @9", "Token <nil> <nil> EOF @9", "More false @9"}},
	{reads: reads(`1`, "<EOF>", ` 2`), calls: "ttt", want: []string{"Token float64 1 - @1", "Token float64 2 - @3", "Token <nil> <nil> EOF @3"}},
	{reads: reads(`1`, "<EOF>", ` 2`), calls: "ddd", want: []string{"Decode 1 - @1", "Decode 2 - @3", "Decode <nil> EOF @3"}},
	{reads: reads(`"a"`, "<EOF>", ` 2`), calls: "ddd", want: []string{"Decode \"a\" - @3", "Decode <nil> EOF @3", "Decode <nil> EOF @3"}},
	{reads: reads(`{"a":1`, "<EOF>", `}`), calls: "ttttt", want: []string{"Token Delim { - @1", "Token string \"a\" - @4", "Token float64 1 - @6", "Token Delim } - @7", "Token <nil> <nil> EOF @7"}},
	{reads: reads(`{"a":1`, "<EOF>", `}`), calls: "dd", want: []string{"Decode map[string]interface {}{\"a\":1} - @7", "Decode <nil> EOF @7"}},
	{reads: reads(`{"a":1`, "<EOF>", `2}`), calls: "dd", want: []string{"Decode <nil> SyntaxError \"invalid character '2' after object key:value pair\" @7 @0", "Decode <nil> SyntaxError \"invalid character '2' after object key:value pair\" @7 @0"}},
	{reads: reads(`[1.5`, "<EOF>", `e3]`), calls: "d", want: []string{"Decode <nil> SyntaxError \"invalid character 'e' after array element\" @5 @0"}},
	{reads: reads(`[0`, "<EOF>", `.5]`), calls: "d", want: []string{"Decode <nil> SyntaxError \"invalid character '.' after array element\" @3 @0"}},
	{reads: reads(`[1e`, "<EOF>", `5]`), calls: "d", want: []string{"Decode <nil> ErrUnexpectedEOF @0"}},
	{reads: reads(`[1`, "<EOF>", ` 2]`), calls: "d", want: []string{"Decode <nil> SyntaxError \"invalid character '2' after array element\" @4 @0"}},
	{reads: reads(`[1`, "<EOF>", "<EOF>", `]`), calls: "dd", want: []string{"Decode <nil> ErrUnexpectedEOF @0", "Decode <nil> ErrUnexpectedEOF @0"}},
	{reads: reads(`[1`, "<EOF>", `,2`, "<EOF>", `]`), calls: "d", want: []string{"Decode []interface {}{1, 2} - @5"}},
	{reads: reads(`{"a":[1`, "<EOF>", `2]}`), calls: "ttdd", want: []string{"Token Delim { - @1", "Token string \"a\" - @4", "Decode <nil> SyntaxError \"invalid character '2' after array element\" @8 @4", "Decode <nil> SyntaxError \"invalid character '2' after array element\" @8 @4"}},
	{reads: reads(`[`, "<EOF>", `]`), calls: "ttt", want: []string{"Token Delim [ - @1", "Token <nil> <nil> EOF @1", "Token Delim ] - @2"}},
	{reads: reads(`[`, "<EOF>", `]`), calls: "tmtt", want: []string{"Token Delim [ - @1", "More true @1", "Token <nil> <nil> SyntaxError \"unexpected end of JSON input\" @1 @1", "Token <nil> <nil> SyntaxError \"unexpected end of JSON input\" @1 @1"}},
	{reads: reads(`{"a" `, "<EOF>", `:1}`), calls: "tttmtt", want: []string{"Token Delim { - @1", "Token string \"a\" - @4", "Token <nil> <nil> EOF @4", "More true @6", "Token float64 1 - @7", "Token Delim } - @8"}},
	{reads: reads("  ", "<EOF>", `1`), calls: "md", want: []string{"More false @0", "Decode <nil> EOF @0"}},
	{reads: reads("  ", "<EOF>", `1`), calls: "dd", want: []string{"Decode <nil> EOF @0", "Decode <nil> EOF @0"}},
	{reads: reads(`"ab`, "<EOF>", `c"`), calls: "tt", want: []string{"Token <nil> <nil> ErrUnexpectedEOF @0", "Token string \"abc\" - @5"}},
	{reads: reads(`["ab`, "<EOF>", `c"]`), calls: "tdd", want: []string{"Token Delim [ - @1", "Decode <nil> ErrUnexpectedEOF @1", "Decode <nil> ErrUnexpectedEOF @1"}},
	{reads: reads(`[1,`, "<ERR>", `2]`), calls: "tttttt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "Token <nil> <nil> reader error @2", "Token float64 2 - @4", "Token Delim ] - @5", "Token <nil> <nil> EOF @5"}},
	{reads: reads(`[1,`, "<ERR>", `2]`), calls: "ttmttt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "More true @2", "Token <nil> <nil> reader error @2", "Token <nil> <nil> reader error @2", "Token <nil> <nil> reader error @2"}},
	{reads: reads(`[1,`, "<ERR>", `2]`), calls: "ttdd", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "Decode <nil> reader error @2", "Decode <nil> reader error @2"}},
	{reads: reads(`[1`, "<ERR>", `2]`), calls: "tttt", want: []string{"Token Delim [ - @1", "Token <nil> <nil> reader error @1", "Token float64 12 - @3", "Token Delim ] - @4"}},
	{reads: reads(`[1`, "<END>"), calls: "tddt", want: []string{"Token Delim [ - @1", "Decode <nil> ErrUnexpectedEOF @1", "Decode <nil> ErrUnexpectedEOF @1", "Token <nil> <nil> ErrUnexpectedEOF @1"}},
	{reads: reads(` `, "<END>"), calls: "dd", want: []string{"Decode <nil> ErrUnexpectedEOF @0", "Decode <nil> ErrUnexpectedEOF @0"}},
	{reads: reads(`[1`, "<END>"), calls: "tttt", want: []string{"Token Delim [ - @1", "Token <nil> <nil> reader end error @1", "Token float64 1 - @2", "Token <nil> <nil> EOF @2"}},
	{reads: reads(`[1`, "<END>"), calls: "tmtd", want: []string{"Token Delim [ - @1", "More true @1", "Token <nil> <nil> reader end error @1", "Decode 1 - @2"}},
	{reads: reads(`[` + strings.Repeat(" ", 70000) + `1]`), calls: "tmttt", want: []string{"Token Delim [ - @1", "More true @70001", "Token float64 1 - @70002", "Token Delim ] - @70003", "Token <nil> <nil> EOF @70003"}},
	{reads: reads(strings.Repeat(" ", 70000) + `,1`), calls: "mt", want: []string{"More true @70000", "Token <nil> <nil> SyntaxError \"invalid character ',' looking for beginning of value\" @70001 @70000"}},
	{reads: reads(`[1,` + strings.Repeat(" ", 70000) + `2]`), calls: "ttttt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "Token float64 2 - @70004", "Token Delim ] - @70005", "Token <nil> <nil> EOF @70005"}},
	{reads: reads(`[1,` + strings.Repeat(" ", 70000) + `2]`), calls: "ttmtmtm", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "More true @2", "Token float64 2 - @70004", "More false @70004", "Token Delim ] - @70005", "More false @70005"}},
	{reads: reads(`[1,` + strings.Repeat(" ", 70000) + `2]`), calls: "tdmdt", want: []string{"Token Delim [ - @1", "Decode 1 - @2", "More true @2", "Decode 2 - @70004", "Token Delim ] - @70005"}},
	{reads: reads(`[1, ` + strings.Repeat(" ", 70000) + ` 2]`), calls: "ttmmtt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "More true @2", "More true @2", "Token float64 2 - @70006", "Token Delim ] - @70007"}},
	{reads: reads(`{"a":` + strings.Repeat(" ", 70000) + `1}`), calls: "ttmttt", want: []string{"Token Delim { - @1", "Token string \"a\" - @4", "More true @4", "Token float64 1 - @70006", "Token Delim } - @70007", "Token <nil> <nil> EOF @70007"}},
	{reads: reads(`{"a":` + strings.Repeat(" ", 70000) + `1}`), calls: "ttdt", want: []string{"Token Delim { - @1", "Token string \"a\" - @4", "Decode 1 - @70006", "Token Delim } - @70007"}},
	{reads: reads(`{"a"` + strings.Repeat(" ", 70000) + `:` + strings.Repeat(" ", 70000) + `1}`), calls: "ttmtt", want: []string{"Token Delim { - @1", "Token string \"a\" - @4", "More true @70004", "Token float64 1 - @140006", "Token Delim } - @140007"}},
	{reads: reads(`[1` + strings.Repeat(" ", 70000) + `,` + strings.Repeat(" ", 70000) + `2]`), calls: "ttmtt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "More true @70002", "Token float64 2 - @140004", "Token Delim ] - @140005"}},
	{reads: reads(`[1,` + strings.Repeat(" ", 70000)), calls: "tttmt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "Token <nil> <nil> EOF @3", "More true @3", "Token <nil> <nil> SyntaxError \"unexpected end of JSON input\" @70003 @3"}},
	{reads: reads(`[1,` + strings.Repeat(" ", 70000)), calls: "ttmtd", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "More true @2", "Token <nil> <nil> SyntaxError \"unexpected end of JSON input\" @70003 @2", "Decode <nil> SyntaxError \"unexpected end of JSON input\" @70003 @2"}},
	{reads: reads(`[1,`+strings.Repeat(" ", 70000), "<ERR>", `2]`), calls: "ttttt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "Token <nil> <nil> reader error @2", "Token float64 2 - @70004", "Token Delim ] - @70005"}},
	{reads: reads(`[1,`+strings.Repeat(" ", 70000), "<ERR>", `2]`), calls: "ttmtt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "More true @2", "Token <nil> <nil> reader error @2", "Token <nil> <nil> reader error @2"}},
	{reads: reads(`[1,`+strings.Repeat(" ", 70000), "<EOF>", `2]`), calls: "ttttt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "Token <nil> <nil> EOF @3", "Token float64 2 - @70004", "Token Delim ] - @70005"}},
	{reads: reads(`[1,` + strings.Repeat(" ", 70000) + `]`), calls: "ttt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "Token <nil> <nil> SyntaxError \"invalid character ',' looking for beginning of value\" @3 @2"}},
	{reads: reads(`[1,` + strings.Repeat(" ", 70000) + `]`), calls: "ttmd", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "More true @2", "Decode <nil> SyntaxError \"invalid character ',' looking for beginning of value\" @3 @2"}},
	{reads: reads(`[1,` + strings.Repeat(" ", 70000) + `,2]`), calls: "ttt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "Token <nil> <nil> SyntaxError \"invalid character ',' looking for beginning of value\" @70004 @2"}},
	{reads: reads(`[1,` + strings.Repeat(" ", 70000) + `:2]`), calls: "ttmtd", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "More true @2", "Token <nil> <nil> SyntaxError \"invalid character ':' looking for beginning of value\" @70004 @2", "Decode <nil> SyntaxError \"invalid character ':' looking for beginning of value\" @70004 @2"}},
	{reads: reads(`[1`+strings.Repeat(" ", 30000)+`,`+strings.Repeat(" ", 10000), `2]`), calls: "ttmtt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "More true @30002", "Token float64 2 - @40004", "Token Delim ] - @40005"}},
	{reads: reads(`{"a"`+strings.Repeat(" ", 16000)+`:`+strings.Repeat(" ", 30000), `]`), calls: "ttmtd", want: []string{"Token Delim { - @1", "Token string \"a\" - @4", "More false @16004", "Token <nil> <nil> SyntaxError \"invalid character ']' after object key:value pair\" @46006 @16004", "Decode <nil> SyntaxError \"invalid character ']' after object key:value pair\" @46006 @16004"}},
	{reads: reads(`{"a":1,` + strings.Repeat(" ", 70000) + `2}`), calls: "tttt", want: []string{"Token Delim { - @1", "Token string \"a\" - @4", "Token float64 1 - @6", "Token <nil> <nil> SyntaxError \"object member name must be a string\" @70008 @6"}},
	{reads: reads(`{"a":1,` + strings.Repeat(" ", 70000) + `}`), calls: "tttt", want: []string{"Token Delim { - @1", "Token string \"a\" - @4", "Token float64 1 - @6", "Token <nil> <nil> SyntaxError \"invalid character ',' looking for beginning of value\" @7 @6"}},
	{reads: reads(`{"a":` + strings.Repeat(" ", 70000) + `}`), calls: "ttt", want: []string{"Token Delim { - @1", "Token string \"a\" - @4", "Token <nil> <nil> SyntaxError \"missing value after object key\" @70006 @4"}},
	{reads: reads(`{"a":` + strings.Repeat(" ", 70000) + `,`), calls: "ttt", want: []string{"Token Delim { - @1", "Token string \"a\" - @4", "Token <nil> <nil> SyntaxError \"invalid character ',' looking for beginning of value\" @70006 @4"}},
	{reads: reads(`[` + strings.Repeat(" ", 70000) + `,1]`), calls: "tt", want: []string{"Token Delim [ - @1", "Token <nil> <nil> SyntaxError \"invalid character ',' looking for beginning of value\" @70002 @1"}},
	{reads: reads(`,` + strings.Repeat(" ", 70000) + `1`), calls: "t", want: []string{"Token <nil> <nil> SyntaxError \"invalid character ',' looking for beginning of value\" @1 @0"}},
	{reads: reads(`,` + strings.Repeat(" ", 70000) + `1`), calls: "md", want: []string{"More true @0", "Decode <nil> SyntaxError \"invalid character ',' looking for beginning of value\" @1 @0"}},
	{reads: reads(`,` + strings.Repeat(" ", 70000) + `1`), calls: "td", want: []string{"Token <nil> <nil> SyntaxError \"invalid character ',' looking for beginning of value\" @1 @0", "Decode <nil> SyntaxError \"invalid character ',' looking for beginning of value\" @1 @0"}},
	{reads: reads(`1,` + strings.Repeat(" ", 70000) + `2`), calls: "ttd", want: []string{"Token float64 1 - @1", "Token <nil> <nil> SyntaxError \"invalid character ',' looking for beginning of value\" @2 @1", "Decode <nil> SyntaxError \"invalid character ',' looking for beginning of value\" @2 @1"}},
	{reads: reads(`[1,` + strings.Repeat(" ", 70000) + `,2]`), calls: "tttt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "Token <nil> <nil> SyntaxError \"invalid character ',' looking for beginning of value\" @70004 @2", "Token <nil> <nil> SyntaxError \"invalid character ',' looking for beginning of value\" @70004 @2"}},
	{reads: reads(`[1,`+strings.Repeat(" ", 70000), "<EOF>", `,2]`), calls: "tttt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "Token <nil> <nil> EOF @3", "Token <nil> <nil> SyntaxError \"invalid character ',' looking for beginning of value\" @70004 @3"}},
	{reads: reads(`{"a":`+strings.Repeat(" ", 70000), "<EOF>", `:1}`), calls: "tttt", want: []string{"Token Delim { - @1", "Token string \"a\" - @4", "Token <nil> <nil> EOF @5", "Token <nil> <nil> SyntaxError \"invalid character ':' looking for beginning of value\" @70006 @5"}},
	{reads: reads(`[1,`+strings.Repeat(" ", 70000), "<ERR>", `,2]`), calls: "tttt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "Token <nil> <nil> reader error @2", "Token <nil> <nil> SyntaxError \"invalid character ',' looking for beginning of value\" @70004 @2"}},
	{reads: reads(`[1:` + strings.Repeat(" ", 70000) + `2]`), calls: "ttt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "Token <nil> <nil> SyntaxError \"invalid character ':' after array element\" @3 @2"}},
	{reads: reads(`{"a",` + strings.Repeat(" ", 70000) + `1}`), calls: "ttt", want: []string{"Token Delim { - @1", "Token string \"a\" - @4", "Token <nil> <nil> SyntaxError \"invalid character ',' after object key\" @5 @4"}},
	{reads: reads(`{"a":1:` + strings.Repeat(" ", 70000) + `"b"}`), calls: "tttt", want: []string{"Token Delim { - @1", "Token string \"a\" - @4", "Token float64 1 - @6", "Token <nil> <nil> SyntaxError \"invalid character ':' after object key:value pair\" @7 @6"}},
	{reads: reads(`{"a",` + strings.Repeat(" ", 70000)), calls: "ttt", want: []string{"Token Delim { - @1", "Token string \"a\" - @4", "Token <nil> <nil> SyntaxError \"invalid character ',' after object key\" @5 @4"}},
	{reads: reads(`[1:` + strings.Repeat(" ", 70000)), calls: "ttt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "Token <nil> <nil> SyntaxError \"invalid character ':' after array element\" @3 @2"}},
	{reads: reads(`[1 ,` + strings.Repeat(" ", 70000) + `]`), calls: "ttt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "Token <nil> <nil> SyntaxError \"invalid character ',' looking for beginning of value\" @4 @2"}},
	{reads: reads(`[1 ,`+strings.Repeat(" ", 70000), "<ERR>", `2]`), calls: "ttt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "Token <nil> <nil> reader error @2"}},
	{reads: reads(`[1:`, "<ERR>", `2]`), calls: "ttt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "Token <nil> <nil> SyntaxError \"invalid character ':' after array element\" @3 @2"}},
	{reads: reads(`[1:`+strings.Repeat(" ", 70000), "<ERR>", `2]`), calls: "ttt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "Token <nil> <nil> SyntaxError \"invalid character ':' after array element\" @3 @2"}},
	{reads: reads(`[1,`+strings.Repeat(" ", 70000)+`"a`, "<EOF>", `b"]`), calls: "ttttt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "Token <nil> <nil> ErrUnexpectedEOF @2", "Token string \"ab\" - @70007", "Token Delim ] - @70008"}},
	{reads: reads(`[1,`+strings.Repeat(" ", 70000)+`"a`, "<EOF>", `b"]`), calls: "ttmtt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "More true @2", "Token <nil> <nil> ErrUnexpectedEOF @2", "Token string \"ab\" - @70007"}},
	{reads: reads(`[1,` + strings.Repeat(" ", 70000) + `tru]`), calls: "ttmd", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "More true @2", "Decode <nil> SyntaxError \"invalid character ']' in literal true (expecting 'e')\" @70007 @2"}},
	{reads: reads(`:` + strings.Repeat(" ", 70000)), calls: "tm", want: []string{"Token <nil> <nil> SyntaxError \"invalid character ':' looking for beginning of value\" @1 @0", "More true @0"}},
	{reads: reads(`1,` + strings.Repeat(" ", 70000) + `2`), calls: "dd", want: []string{"Decode 1 - @1", "Decode <nil> SyntaxError \"invalid character ',' looking for beginning of value\" @2 @1"}},
	{reads: reads(`[1` + strings.Repeat(" ", 65535) + `,2]`), calls: "ttmtt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "More true @65537", "Token float64 2 - @65539", "Token Delim ] - @65540"}},
	{reads: reads(`[1` + strings.Repeat(" ", 65535) + `,2]`), calls: "ttdt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "Decode 2 - @65539", "Token Delim ] - @65540"}},
	{reads: reads(`[1` + strings.Repeat(" ", 65535) + `,]`), calls: "ttmt", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "More true @65537", "Token <nil> <nil> SyntaxError \"invalid character ',' looking for beginning of value\" @65538 @65537"}},
	{reads: reads(`[1` + strings.Repeat(" ", 65535) + `,`), calls: "tttm", want: []string{"Token Delim [ - @1", "Token float64 1 - @2", "Token <nil> <nil> EOF @65538", "More true @65538"}},
	{reads: reads(`{"a"` + strings.Repeat(" ", 65535) + `:` + strings.Repeat(" ", 40000) + `1}`), calls: "ttmtt", want: []string{"Token Delim { - @1", "Token string \"a\" - @4", "More true @65539", "Token float64 1 - @105541", "Token Delim } - @105542"}},
	{reads: reads(strings.Repeat("[", 9999) + `[[]]`), calls: strings.Repeat("t", 9999) + "d", tail: 2, want: []string{"Token Delim [ - @9999", "Decode <nil> SyntaxError \"exceeded max depth\" @10001 @9999"}},
	{reads: reads(strings.Repeat("[", 9999) + `[]`), calls: strings.Repeat("t", 9999) + "d", tail: 2, want: []string{"Token Delim [ - @9999", "Decode []interface {}{} - @10001"}},
	{reads: reads(strings.Repeat("[", 9999) + `[[]]`), calls: strings.Repeat("t", 10002), tail: 3, want: []string{"Token Delim [ - @10000", "Token <nil> <nil> SyntaxError \"exceeded max depth\" @10001 @10000", "Token <nil> <nil> SyntaxError \"exceeded max depth\" @10001 @10000"}},
	{reads: reads(strings.Repeat("[", 9999) + `{"a":[]}`), calls: strings.Repeat("t", 10002) + "d", tail: 2, want: []string{"Token <nil> <nil> SyntaxError \"exceeded max depth\" @10005 @10003", "Decode <nil> SyntaxError \"exceeded max depth\" @10005 @10003"}},
}

// TestDecoder_Token checks, in both experiment modes, that Token, More and
// Decode on a Decoder behave as in Go 1.27's encoding/json (#135): the
// tokens, the errors and their offsets, InputOffset, and reading on after
// a reader's io.EOF.
func TestDecoder_Token(t *testing.T) {
	for i, c := range streamCases {
		dec := jsoncolor.NewDecoder(&streamReader{reads: append([]streamRead(nil), c.reads...)})
		require.Equal(t, c.want, streamCalls(dec, c), "case %d: %q", i, c.calls)
	}
}

// TestDecoder_TokenAllocs verifies that reading tokens allocates no more
// than encoding/json does: only for the string or number a Token holds,
// not for the bytes of a number on its way to being converted, nor for a
// string while it's unquoted. An escaped string costs no more than one
// without escapes: it shares the bytes unescaping made, unless it's
// written mostly as escapes.
func TestDecoder_TokenAllocs(t *testing.T) {
	allocs := func(in string, useNumber bool, newDecoder func(io.Reader) tokenDecoder) float64 {
		return testing.AllocsPerRun(20, func() {
			dec := newDecoder(strings.NewReader(in))
			if useNumber {
				dec.UseNumber()
			}
			for {
				_, err := dec.Token()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
			}
		})
	}
	jc := func(r io.Reader) tokenDecoder { return jsoncolor.NewDecoder(r) }
	std := func(r io.Reader) tokenDecoder { return stdjson.NewDecoder(r) }

	const mixed = `{"a":"xyz","b\u00e9":"esc\n","c":[1,2.5,-3e2,true,false,null],"d":{"e":"\ud83d\ude00"}}`
	numbers, strs, escaped, mostlyEscapes := make([]string, 100), make([]string, 100), make([]string, 100), make([]string, 100)
	for i := range 100 {
		numbers[i] = fmt.Sprint(i*7919 + 1)
		strs[i] = fmt.Sprintf(`"s%d"`, i)
		escaped[i] = fmt.Sprintf(`"s%d\t"`, i)
		mostlyEscapes[i] = fmt.Sprintf(`"%d\u0041\u0042\u0043"`, i%10)
	}
	array := func(elems []string) string { return "[" + strings.Join(elems, ",") + "]" }
	for _, tc := range []struct {
		in        string
		useNumber bool
	}{
		{mixed, false},
		{mixed, true},
		{array(numbers), false},
		{array(numbers), true},
		{array(strs), false},
		{array(escaped), false},
	} {
		got, want := allocs(tc.in, tc.useNumber, jc), allocs(tc.in, tc.useNumber, std)
		require.LessOrEqual(t, got, want, "UseNumber=%t: %.40s", tc.useNumber, tc.in)
	}
	require.Equal(t, allocs(array(strs), false, jc), allocs(array(escaped), false, jc))
	// A string written mostly as escapes is copied, one more allocation,
	// rather than keep alive what unescaping it made, six times as long.
	require.Equal(t, allocs(array(strs), false, jc)+100, allocs(array(mostlyEscapes), false, jc))
}
