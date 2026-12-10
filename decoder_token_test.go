package jsoncolor_test

import (
	stdjson "encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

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
