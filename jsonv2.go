//go:build goexperiment.jsonv2

package jsoncolor

import (
	"bytes"
	stdjson "encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"reflect"
	"strings"
	"sync"
	"unsafe"
)

// The MarshalJSONTo and UnmarshalJSONFrom methods of json/v2, which back
// encoding/json in Go 1.27. Their package exists only with the jsonv2
// experiment, which is on by default; with GOEXPERIMENT=nojsonv2,
// encoding/json ignores these methods and so does jsoncolor (nojsonv2.go).
var (
	jsonMarshalerToType     = reflect.TypeFor[jsonv2.MarshalerTo]()
	jsonUnmarshalerFromType = reflect.TypeFor[jsonv2.UnmarshalerFrom]()
)

// unmarshalTypeErrorWithReason returns e with its Err set to reason, which
// its message then ends with.
func unmarshalTypeErrorWithReason(e *UnmarshalTypeError, reason string) error {
	return unmarshalTypeErrorWithErr(e, errors.New(reason))
}

// unmarshalTypeErrorWithErr returns e with its Err set to err, which its
// message then ends with, and which it unwraps to.
func unmarshalTypeErrorWithErr(e *UnmarshalTypeError, err error) error {
	e.Err = err
	return e
}

// constructJSONUnmarshalerFromDecodeFunc returns the decoder of a value of
// type t whose pointer has json/v2's UnmarshalJSONFrom method. next decodes
// the value as it would be without the method, and stringTag is set for a
// struct field with the string option.
func constructJSONUnmarshalerFromDecodeFunc(t reflect.Type, next decodeFunc, stringTag bool) decodeFunc {
	return func(d decoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return d.decodeJSONUnmarshalerFrom(b, p, t, next, stringTag)
	}
}

// The errors json/v2 reports for an UnmarshalJSONFrom method that doesn't
// read exactly one value, or that declines after reading. They are
// unexported there, so these copy their messages, which a later Go could
// change; TestUnmarshal_UnmarshalJSONFromMatchesStdlib compares them.
var (
	errNonSingularValue    = errors.New("must read or write exactly one value")
	errUnsupportedMutation = errors.New("unsupported calls must not read or write any tokens")
)

// decodeJSONUnmarshalerFrom decodes b, a JSON value, into the value of
// type t at p with the UnmarshalJSONFrom method of *T, where T is t, as
// encoding/json in Go 1.27 calls it:
//
//   - The method reads from a jsontext.Decoder with the options
//     encoding/json passes it (see unmarshalerFromOptions), including the
//     decoder's UseNumber and DisallowUnknownFields, and the string option
//     if stringTag is set.
//   - The decoder is the document's own, at the value, as in encoding/json
//     (see docDecoder), so state that depends on position, such as
//     StackPointer and InputOffset, and the path and offset in an error the
//     method gets from decoding with json/v2, are those in the document
//     (#139). A method that reads past its value reads what follows it.
//   - If it declines with errors.ErrUnsupported, having read nothing, the
//     value is decoded by next, as it would be without the method, with
//     this decoder's flags.
//   - If it doesn't read exactly one value, or declines after reading, it
//     fails with json/v2's error for that.
//   - Its own error is returned as encoding/json returns it: as it is
//     (see methodError), but for json/v2's errors, which are converted to
//     encoding/json's as the decoding returns (see methodSemanticError), and
//     io.EOF, which means the value ended early. From a decoder of the
//     value alone (below), a json/v2 error is converted at once, so that
//     it gets the path of the value, as jsoncolor's own errors do.
//
// Where there's no document decoder, the method reads a decoder of the
// value alone, whose state is that of a top-level value. That happens for
// a value a method read past, or after the document decoder fails.
func (d decoder) decodeJSONUnmarshalerFrom(b []byte, p unsafe.Pointer, t reflect.Type, next decodeFunc, stringTag bool) ([]byte, error) {
	v, r, err := d.parseValue(b)
	if err != nil {
		return r, err
	}
	x := reflect.NewAt(t, p).Interface()
	u, _ := x.(jsonv2.UnmarshalerFrom)
	opts := unmarshalerFromOptions(d.flags, false)
	dec := d.doc.at(v, opts)
	shared := dec != nil
	if stringTag {
		opts = unmarshalerFromOptions(d.flags, true)
	}
	var scopedOpts jsonv2.Options
	if !shared {
		// A decoder of each value, since a decoder passed to a method
		// can't be reset for the next (Decoder.Reset panics for it). It
		// reads a copy of v, since the method may change the memory it
		// reads, as jsontext.Value.Compact does, and jsoncolor reads the
		// input again to check its syntax after an error. jsontext parses
		// a bytes.Buffer in place, so the copy is all it reads; a small
		// one is in the decoder's own allocation.
		md := new(methodDecoder)
		md.buf = *bytes.NewBuffer(append(md.small[:0], v...))
		md.dec.Reset(&md.buf, opts)
		dec = &md.dec
	} else if stringTag {
		scopedOpts = opts
	}
	read, single, err := callUnmarshalerFrom(dec, u, scopedOpts)
	if err == nil {
		if !single {
			return r, errNonSingularValue
		}
		return r, nil
	}
	if errors.Is(err, errors.ErrUnsupported) {
		if !read {
			return next(d, b, p)
		}
		return r, errUnsupportedMutation
	}
	if _, ok := err.(*jsonv2.SemanticError); ok && !shared { //nolint:errorlint // encoding/json converts only these, unwrapped
		// From a decoder of the value alone, whose path is within the
		// value: a new error, which, like jsoncolor's own, gets the path
		// of the value, Field and Struct, as encoding/json's has it from
		// the document's decoder, where the method decoded with that, but
		// jsoncolor's Offset and Type, as on master. One the method built,
		// which encoding/json adds nothing to, gets them too: the two
		// look alike on a decoder of the value alone.
		return r, legacyUnmarshalError(x, err, opts)
	}
	return r, d.methodErr(x, err)
}

// callUnmarshalerFrom checks what the method read by the change in stack
// depth and token count, as encoding/json does. When opts is set,
// UnmarshalDecode applies the field's options for the duration of the
// call, preserving the document decoder's position and restoring its
// options for the next field.
func callUnmarshalerFrom(dec *jsontext.Decoder, u jsonv2.UnmarshalerFrom, opts jsonv2.Options) (read, single bool, err error) {
	depth := dec.StackDepth()
	_, length := dec.StackIndex(depth)
	var currDepth int
	var currLength int64
	if opts == nil {
		err = u.UnmarshalJSONFrom(dec)
		currDepth = dec.StackDepth()
		_, currLength = dec.StackIndex(currDepth)
	} else {
		call := scopedUnmarshalerFrom{method: u}
		if callErr := jsonv2.UnmarshalDecode(dec, &call, opts); !call.called {
			return false, false, callErr
		}
		err, currDepth, currLength = call.err, call.depth, call.length
	}
	read = currDepth != depth || currLength != length
	single = currDepth == depth && currLength == length+1
	return read, single, err
}

type scopedUnmarshalerFrom struct {
	method jsonv2.UnmarshalerFrom
	err    error
	depth  int
	length int64
	called bool
}

func (c *scopedUnmarshalerFrom) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	// Capture the method's result and position before UnmarshalDecode
	// checks the read and converts errors for the adapter's type.
	c.called = true
	c.err = c.method.UnmarshalJSONFrom(dec)
	c.depth = dec.StackDepth()
	_, c.length = dec.StackIndex(c.depth)
	return nil
}

// guardsInput reports whether a legacy method gets a copy of its argument.
// With interface-only reachability, preserve the legacy method's access
// to the original input and give the document decoder a snapshot.
func (dd *docDecoder) guardsInput() bool {
	if dd == nil || dd.lost {
		return false
	}
	if dd.concrete {
		return true
	}
	if dd.snapshot == nil {
		dd.snapshot = bytes.Clone(dd.input)
		if dd.dec != nil {
			// The decoder already copied the bytes read so far.
			end := dd.reader.Size()
			dd.reader.Reset(dd.snapshot[end-int64(dd.reader.Len()) : end])
		}
	}
	return false
}

// docDecoder is the document's own jsontext.Decoder, which the
// UnmarshalJSONFrom method of each value in a decode reads, as in
// encoding/json, whose decoder of the document it is (#139). It reads a
// copy of the input, through its own buffer, since a method may change
// what it reads, as jsontext.Value.Compact does.
//
// jsoncolor decodes values in the order they are in the input, so the
// decoder only goes forward: before a method is called, it reads the
// tokens up to the method's value (see at). Each token is read once at
// most, whatever the number of methods called, as encoding/json reads
// them too: a document whose methods' values are few, and late in a long
// input, takes longer to decode than it did with a decoder of each value
// alone. A docDecoder is made for each decode whose type may hold a value
// with the method, but its jsontext.Decoder only when the first method is
// called, with the options shared by every call. A field's string option
// is applied for the duration of its call (see callUnmarshalerFrom).
type docDecoder struct {
	input    []byte
	snapshot []byte // original input before a legacy method could edit it
	reader   bytes.Reader
	dec      *jsontext.Decoder
	concrete bool // a method is reachable through a concrete type
	// whole is set if input is the whole of the input, as for Unmarshal.
	// Otherwise the decoder reads only the first value in it, as for
	// Parse, whose rest a method mustn't read.
	whole bool
	// lost is set once the decoder failed to read the input.
	lost bool
}

// newDocDecoder returns a docDecoder of input, the input a decode starts
// with, which has the offsets encoding/json gives: all of it if whole is
// set, and else its first value.
func newDocDecoder(input []byte, whole, concrete bool) *docDecoder {
	return &docDecoder{input: input, whole: whole, concrete: concrete}
}

// at returns the document decoder, made with opts, having read up to v.
// It returns nil if dd is nil, v isn't in its input, the decoder is
// past v, or it failed.
func (dd *docDecoder) at(v []byte, opts jsonv2.Options) *jsontext.Decoder {
	if dd == nil || dd.lost || len(v) == 0 {
		return nil
	}
	start := uintptr(unsafe.Pointer(unsafe.SliceData(dd.input)))
	at := uintptr(unsafe.Pointer(unsafe.SliceData(v)))
	if len(v) > len(dd.input) || at < start || at-start > uintptr(len(dd.input)-len(v)) {
		return nil
	}
	pos := int64(len(dd.input)) - int64(len(dd.input[at-start:])) // at-start, in range
	if dd.dec == nil {
		input := dd.input
		if dd.snapshot != nil {
			input = dd.snapshot
		}
		if !dd.whole {
			// The first value, with the whitespace before it.
			if _, rest, err := parseValue(skipSpaces(input)); err == nil {
				input = input[:len(input)-len(rest)]
			}
		}
		dd.reader.Reset(input)
		dd.dec = jsontext.NewDecoder(&dd.reader, opts)
	}
	for {
		if dd.dec.PeekKind() == 0 {
			// The input ended, or the decoder failed to read it.
			dd.lost = true
			return nil
		}
		// The next token starts after any whitespace, comma or colon.
		next := dd.dec.InputOffset()
		for _, c := range dd.dec.UnreadBuffer() {
			if c != ' ' && c != '\t' && c != '\n' && c != '\r' && c != ',' && c != ':' {
				break
			}
			next++
		}
		switch {
		case next == pos:
			return dd.dec
		case next > pos:
			// A method read past v, as encoding/json lets it, but for an
			// error: v's method reads a decoder of v alone, and the next
			// method's value, past where the decoder is, finds it again.
			return nil
		}
		if _, err := dd.dec.ReadToken(); err != nil {
			dd.lost = true
			return nil
		}
	}
}

// methodStopError returns the error that stops the decoding for err, from
// the decoding method of x, if encoding/json (Go 1.27) stops for it, or
// nil. It stops for a *jsontext.SyntacticError, which it converts to a
// *SyntaxError (see legacyUnmarshalError), and for an I/O error from a
// jsontext.Decoder, which it returns as the error that holds. Either
// overrides an error recorded before it (see stopError). Neither can come
// from the input, which jsoncolor has checked: a method gets them from a
// decoder of its own, or by reading past its value.
func (d decoder) methodStopError(x any, err error) error {
	if _, ok := err.(*jsontext.SyntacticError); ok { //nolint:errorlint // encoding/json stops only for the error itself
		// In a *stopError, so that it stops the decoding even if the
		// conversion doesn't happen. The converted error may be the
		// caller's, the error a reader returned, which encoding/json finds
		// in an I/O error the SyntacticError holds: in a *methodError, as
		// below, so that no path is added to it.
		conv := legacyUnmarshalError(x, err, unmarshalerFromOptions(d.flags, false))
		return &stopError{err: &methodError{err: conv}, override: true}
	}
	if reflect.TypeOf(err) == jsontextIOErrorType {
		// The error the reader returned is the caller's: in a
		// *methodError, which keeps the path of a member from being added
		// to an *UnmarshalTypeError in it (#125).
		return &stopError{err: &methodError{err: errors.Unwrap(err)}, override: true}
	}
	return nil
}

// methodSemanticError returns err, the error from a value's UnmarshalJSON,
// UnmarshalText or UnmarshalJSONFrom method that decoding into x returns,
// as encoding/json returns it if it is a *jsonv2.SemanticError, or nil
// (#154, #158).
// encoding/json converts such an error as Unmarshal returns it (see
// legacyUnmarshalError), with x, the value decoded into, as the root of
// its path: Struct names x's type if the error has a JSON pointer. It
// converts only the error it returns, so this is called only for that,
// and adds nothing else to it, as for any error from a method (see
// methodError).
func methodSemanticError(x any, err error, flags ParseFlags) error {
	if _, ok := err.(*jsonv2.SemanticError); !ok { //nolint:errorlint // encoding/json converts only these, unwrapped
		return nil
	}
	return legacyUnmarshalError(x, err, unmarshalerFromOptions(flags, false))
}

// legacyMarshalMethodError returns err, from a marshaling method, as Go
// 1.27's encoding/json puts it in the *MarshalerError it returns: a
// *jsontext.SyntacticError, or a jsontext I/O error, is converted (to a
// *SyntaxError, or to the error the I/O error holds), and any other error is
// returned as it is. The conversion is encoding/json's own: err is returned
// from a MarshalJSON method of a value encoding/json marshals, and taken
// back out of the *MarshalerError it returns. It is copied first, since
// encoding/json may change it in place.
func legacyMarshalMethodError(err error) error {
	switch e := err.(type) { //nolint:errorlint // encoding/json converts only these, unwrapped
	case *jsontext.SyntacticError:
		if e == nil {
			// Not reached: marshalerError's errors.Is panics on it first,
			// as encoding/json does.
			return err
		}
		c := *e
		err = &c
	default:
		if reflect.TypeOf(err) != jsontextIOErrorType {
			return err
		}
	}
	_, merr := stdjson.Marshal(methodErrorReplay{err: err})
	var me *stdjson.MarshalerError
	if errors.As(merr, &me) {
		return me.Err
	}
	return err
}

// methodErrorReplay is a value whose MarshalJSON method returns err, for
// legacyMarshalMethodError.
type methodErrorReplay struct{ err error }

func (r methodErrorReplay) MarshalJSON() ([]byte, error) { return nil, r.err }

// jsontextIOErrorType is the type of a jsontext.Decoder's error for one
// from its reader, which is unexported.
var jsontextIOErrorType = func() reflect.Type {
	_, err := jsontext.NewDecoder(failingReader{}).ReadToken()
	return reflect.TypeOf(err)
}()

// failingReader is an io.Reader that always fails.
type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("failingReader") }

// legacyUnmarshalError returns err, a json/v2 error from a decoding method,
// as encoding/json reports it as decoding into the value x points to
// returns it, which converts such an error to one of its own. For a
// *SemanticError, which encoding/json converts as Unmarshal returns it, x
// points to the value decoded into (see methodSemanticError); for a
// *SyntacticError, whose conversion doesn't depend on x, to the method's.
//
// The conversion isn't exported, so err is returned through an unmarshal
// function, with opts, by json/v2's UnmarshalDecode, which applies it.
// That relies on behavior Go 1.27 has but doesn't document: that with
// encoding/json's options the function's error comes back unwrapped, and
// that UnmarshalDecode then converts it, to an *UnmarshalTypeError, a
// *SyntaxError, an *InvalidUnmarshalError, or the error for an unknown
// field. If the call ever returns no error, err is returned as it is, so
// that it isn't lost. TestLegacyUnmarshalError checks the conversions.
//
// encoding/json's conversion changes a *SemanticError or *SyntacticError
// in place, such as its Err, and a *SyntacticError that a *SemanticError's
// Err is. A copy is converted instead, so that an error the method may
// return again, or to other goroutines, is left as it is (#125); the
// result is the same. The result matches encoding/json's only if the
// error stays as it was until decoding returns: encoding/json converts it
// then, and an error the method changes after returning it may be
// converted differently.
func legacyUnmarshalError(x any, err error, opts jsonv2.Options) error {
	conv := err
	var unsupported error
	switch e := err.(type) { //nolint:errorlint // encoding/json converts only these, unwrapped
	case *jsonv2.SemanticError:
		if e != nil {
			c := *e
			if errors.Is(c.Err, errors.ErrUnsupported) {
				// UnmarshalDecode would take the function's error as
				// declining: Err is put back in the *UnmarshalTypeError
				// the error becomes, as encoding/json has it. Only an error
				// a method changed after returning it, once checked for
				// errors.ErrUnsupported (see unsupportedMethodErr), has it.
				unsupported, c.Err = c.Err, nil
			}
			if se, ok := c.Err.(*jsontext.SyntacticError); ok && se != nil { //nolint:errorlint // encoding/json converts only this, unwrapped
				// Converted too, in place, as the *UnmarshalTypeError's Err.
				sc := *se
				c.Err = &sc
			}
			conv = &c
		}
	case *jsontext.SyntacticError:
		if e != nil {
			c := *e
			conv = &c
		}
	}
	fn := jsonv2.UnmarshalFromFunc(func(dec *jsontext.Decoder, _ any) error {
		if serr := dec.SkipValue(); serr != nil {
			return serr
		}
		return conv
	})
	dec := jsontext.NewDecoder(strings.NewReader("0"), opts)
	got := jsonv2.UnmarshalDecode(dec, x, jsonv2.WithUnmarshalers(fn))
	if got == nil {
		return err
	}
	if te, ok := got.(*UnmarshalTypeError); ok && unsupported != nil && te.Err == nil { //nolint:errorlint // the conversion's own, unwrapped
		te.Err = unsupported
	}
	return got
}

// unmarshalerFromOptions returns the options encoding/json passes an
// UnmarshalJSONFrom method: its own, with UseNumber and
// DisallowUnknownFields if flags has them, and those of the string option
// if stringTag is set.
//
// They aren't all exported, UseNumber's among them, so they are recorded,
// once for each combination, from the options a method that encoding/json
// calls is given, with its exported API. What they are is Go's to change,
// which the recording follows; TestUnmarshalerFromOptions checks that they
// still have what is expected of them. If the recording fails,
// encoding/json's exported defaults are used, with DisallowUnknownFields
// but without UseNumber or the string option.
func unmarshalerFromOptions(flags ParseFlags, stringTag bool) jsonv2.Options {
	var i int
	if flags&UseNumber != 0 {
		i |= 1
	}
	if flags&DisallowUnknownFields != 0 {
		i |= 2
	}
	if stringTag {
		i |= 4
	}
	o := &unmarshalerFromOpts[i]
	o.once.Do(func() {
		var v struct {
			P optionsProbe
			S optionsProbe `json:",string"` //nolint:staticcheck // to record what the option adds
		}
		dec := stdjson.NewDecoder(strings.NewReader(`{"P":0,"S":0}`))
		if i&1 != 0 {
			dec.UseNumber()
		}
		if i&2 != 0 {
			dec.DisallowUnknownFields()
		}
		if err := dec.Decode(&v); err == nil {
			o.opts = v.P.opts
			if stringTag {
				o.opts = v.S.opts
			}
		}
		if o.opts == nil {
			o.opts = jsonv2.JoinOptions(stdjson.DefaultOptionsV1(), jsonv2.RejectUnknownMembers(i&2 != 0))
		}
	})
	return o.opts
}

// unmarshalerFromOpts holds the options unmarshalerFromOptions records.
var unmarshalerFromOpts [8]struct {
	once sync.Once
	opts jsonv2.Options
}

// optionsProbe records the options its UnmarshalJSONFrom method is called
// with.
type optionsProbe struct{ opts jsonv2.Options }

func (o *optionsProbe) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	// A copy: the decoder's options change once the method returns.
	o.opts = jsonv2.JoinOptions(dec.Options())
	return dec.SkipValue()
}

// methodDecoder is the jsontext.Decoder an UnmarshalJSONFrom method reads
// (see decodeJSONUnmarshalerFrom), allocated with the bytes.Buffer it reads
// and the memory of a value of up to 64 bytes.
type methodDecoder struct {
	dec   jsontext.Decoder
	buf   bytes.Buffer
	small [64]byte
}

// rawFallbackError returns the error encoding/json reports for r, a
// RawMessage catch-all field that isn't a JSON object, is invalid JSON, or
// nests too deep, written after b, the output of the struct and its n
// members so far, or nil if encoding/json reports none. encoding/json reads
// r with a jsontext.Decoder of its own and reports its error in an
// *UnsupportedValueError: jsontext's message for an error it reads first,
// with the JSON pointer and offset within r where it gives them, which can
// blame a different character than jsoncolor's scan (#141), and its own
// messages for a valid first token that doesn't open an object and for a
// field of only whitespace. Members nested too deep only in place, below
// the struct, fail as any output does, with a *SyntaxError at its offset
// in the output.
//
// Rather than copy jsontext's decoder for an error, r is encoded once more
// through encoding/json, in a struct nested in as many arrays as there are
// objects and arrays around the struct, so that it fails as it would in
// place (see marshalerToDepthOffset). Without the jsonv2 experiment,
// encoding/json has no catch-all fields to do that with (see the
// nojsonv2.go version).
func (e encoder) rawFallbackError(b, r []byte, n int) error {
	arrays := e.depth() - 1 // the struct's own object is counted
	var x any = struct {
		R RawMessage `json:",embed"`
	}{r}
	for range arrays {
		x = []any{x}
	}
	enc := stdjson.NewEncoder(io.Discard)
	enc.SetEscapeHTML(e.flags&EscapeHTML != 0)
	switch err := enc.Encode(x).(type) { //nolint:errorlint // encoding/json returns these unwrapped
	case *UnsupportedValueError:
		return err
	case *SyntaxError:
		// The offset is just past the '{' or '[' one too many, in the
		// members after the struct's '{'; here they follow b, after a
		// comma if the struct has members already.
		extra := int(err.Offset) - arrays - 1
		if extra <= 0 {
			// Not expected: a member starts with its name, so the bracket
			// is past it. Should it happen, jsoncolor's own error stands.
			return nil
		}
		if n != 0 {
			extra++
		}
		return &depthError{out: append([]byte(nil), b...), extra: extra}
	}
	return nil
}

// marshalerToValue returns the value of type t at p, whose reflect.Value is
// v, as the value for encoding/json to marshal with t's MarshalJSONTo
// method. For an addressable value (canAddr) whose method has a value
// receiver (pointer not set), that's a *T pointing to the value: boxing the
// value itself, as v.Interface() does, copies it, and encoding/json copies
// it again to make it addressable (#162). *T's method set has the same
// MarshalJSONTo, which encoding/json calls first; and where the method
// declines with errors.ErrUnsupported, encoding/json goes on to *T's other
// methods for an addressable value, as through the pointer, and only to
// T's for one that isn't, as for the value itself. A pointer or interface
// type is passed as before, as is a type whose *T lacks the method, as a
// struct made by reflect.StructOf can (see methodOf).
func marshalerToValue(v reflect.Value, p unsafe.Pointer, t reflect.Type, pointer, canAddr bool) any {
	if canAddr && !pointer && t.Kind() != reflect.Pointer && t.Kind() != reflect.Interface {
		if x, ok := reflect.NewAt(t, p).Interface().(jsonv2.MarshalerTo); ok {
			return x
		}
	}
	return v.Interface()
}

// marshalStringTaggedTo calls the method with encoding/json's string tag
// options, which apply only to the value being encoded. During depth-error
// replay, opening arrays put that value at its original depth.
func marshalStringTaggedTo(w io.Writer, x any, escapeHTML bool, depth int) error {
	// Both directions use the same legacy string tag flag.
	opts := unmarshalerFromOptions(0, true)
	html := jsontext.EscapeForHTML(escapeHTML)
	if depth == 0 {
		return jsonv2.MarshalWrite(w, x, opts, html)
	}
	enc := jsontext.NewEncoder(w, stdjson.DefaultOptionsV1(), html)
	for range depth {
		if err := enc.WriteToken(jsontext.BeginArray); err != nil {
			return err
		}
	}
	return jsonv2.MarshalEncode(enc, x, opts, html)
}
