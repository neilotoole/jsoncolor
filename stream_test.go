package jsoncolor_test

import (
	"bytes"
	stdjson "encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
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
