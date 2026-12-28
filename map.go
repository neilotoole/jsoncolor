package jsoncolor

import (
	"encoding"
	"encoding/base64"
	"errors"
	"math"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
	"unsafe"
)

// keyName and the code down to the string-keyed map encoders below write map
// keys as encoding/json does as of Go 1.27, for every key type except plain
// strings and integers, which constructMapCodec handles directly. encoding/json marshals a key with its type's ordinary
// encoder in the position of an object member name, where:
//
//   - MarshalJSONTo and MarshalJSON are never called;
//   - AppendText and MarshalText are called, except for a string kind;
//   - a pointer is followed, after which pointer-receiver methods apply;
//   - an interface uses the value it holds;
//   - numbers are written quoted; strings as they are;
//   - anything else (bool, struct, array, nil) fails with an
//     *UnsupportedValueError naming the map's JSON pointer and the output
//     offset; complex, chan and func types fail with *UnsupportedTypeError.

// keyNameError reports a map key that cannot be written as a member name.
// It travels up the encoders, which record the JSON pointer of the map as
// it goes (path, innermost token first), and Append turns it into the
// *UnsupportedValueError that encoding/json returns.
type keyNameError struct {
	out  []byte   // the output when the key failed, ending before the map's '{'
	path []string // JSON pointer tokens, innermost first
}

func (e *keyNameError) Error() string {
	return "jsontext: object member name must be a string"
}

// withPath records a JSON pointer token for err, if it is a keyNameError.
// The encoders call it only on their error paths.
func withPath(err error, token string) error {
	if kne, ok := err.(*keyNameError); ok { //nolint:errorlint // internal type, never wrapped
		kne.path = append(kne.path, token)
	}
	return err
}

// withIndex records an array index as a JSON pointer token for err.
func withIndex(err error, i int) error {
	if kne, ok := err.(*keyNameError); ok { //nolint:errorlint // internal type, never wrapped
		kne.path = append(kne.path, strconv.Itoa(i))
	}
	return err
}

// keyNameErrorAt records, in err if it is a keyNameError, the output b
// written before the map whose key failed. The bytes are copied: callers
// truncate b as the error unwinds.
func keyNameErrorAt(err error, b []byte) error {
	if kne, ok := err.(*keyNameError); ok && kne.out == nil { //nolint:errorlint // internal type, never wrapped
		kne.out = append(make([]byte, 0, len(b)+1), b...)
	}
	return err
}

// memberToken returns the JSON pointer token of a member of a map being
// encoded whose key, k, is written without a name: for a string or integer
// key, its string or decimal form.
func memberToken(k reflect.Value) string {
	switch k.Kind() {
	case reflect.String:
		return k.String()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(k.Int(), 10)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return strconv.FormatUint(k.Uint(), 10)
	}
	return ""
}

// finishError converts a keyNameError or depthError reaching the outermost
// Append into the error encoding/json returns. start is where that Append's output
// began. encoding/json reports the offset in its compact output, just past
// the map's '{', so color codes and indentation are not counted.
func finishError(err error, start int, clrs *Palette, indentr *Indenter) error {
	if de, ok := err.(*depthError); ok { //nolint:errorlint // internal type, never wrapped
		if de.syntax != nil {
			// A syntax error in a method's output, at its offset in the
			// output as a whole.
			se := *de.syntax
			if start <= len(de.out) {
				se.Offset += int64(compactLen(de.out[start:], clrs, indentr))
			}
			return marshalerError(de.v, &se, de.method)
		}
		if cerr := de.cycleError(); cerr != nil {
			return cerr
		}
		if de.chain {
			// 8191 pointers in a row that are not a cycle, which
			// encoding/json would follow; jsoncolor gives up.
			return &UnsupportedValueError{Str: tooManyPointersMessage}
		}
		offset := de.extra
		if start <= len(de.out) {
			offset += compactLen(de.out[start:], clrs, indentr)
		}
		se := newMaxDepthError(int64(offset))
		if de.method != "" {
			return marshalerError(de.v, se, de.method)
		}
		return se
	}

	kne, ok := err.(*keyNameError) //nolint:errorlint // internal type, never wrapped
	if !ok {
		return err
	}

	b := make([]byte, 0, 64)
	b = append(b, kne.Error()...)
	if len(kne.path) != 0 {
		var ptr []byte
		for i := len(kne.path) - 1; i >= 0; i-- {
			ptr = appendPointerToken(append(ptr, '/'), kne.path[i])
		}
		b = strconv.AppendQuote(append(b, " within "...), truncatePointer(string(ptr), 100))
	}
	offset := 2 // the '{', and one past it
	if start <= len(kne.out) {
		offset += compactLen(kne.out[start:], clrs, indentr)
	}
	b = strconv.AppendInt(append(b, " after offset "...), int64(offset), 10)
	// encoding/json leaves Value unset.
	return &UnsupportedValueError{Str: string(b)}
}

// constructKeyNameFunc returns the function that names keys of type t,
// which is not a plain string or integer key. The common cases, a key type
// with a text method and a pointer to one, have it resolved here, once.
func constructKeyNameFunc(t reflect.Type) func(reflect.Value) (string, error) {
	methods := t
	if t.Kind() == reflect.Pointer && t.Elem().Kind() != reflect.String {
		// The pointer is followed, and its target's methods called, value
		// and pointer receivers alike: the pointer's own method set. A
		// pointer to a string kind is written as the string.
		methods = t.Elem()
	}
	var name func(reflect.Value) (string, error)
	switch {
	case methods.Kind() == reflect.Interface || methods.Kind() == reflect.Pointer || methods.Kind() == reflect.String:
	case t == timeType || t == timePtrType:
		// Not a defined pointer type, which has no methods: a nil one
		// isn't named "", and a non-nil one is named by keyName, below.
		name = timeKeyName
	case t.Implements(textAppenderType):
		name = callAppendText
	case t.Implements(textMarshalerType):
		name = callMarshalText
	}
	if name != nil {
		if t.Kind() != reflect.Pointer {
			return name
		}
		// A nil pointer key whose type has a text method is named "".
		return func(k reflect.Value) (string, error) {
			if k.IsNil() {
				return "", nil
			}
			return name(k)
		}
	}

	// A nil pointer key whose type has a text method is named "", even a
	// pointer to a string kind.
	nillable := t.Kind() == reflect.Pointer && (t.Implements(textMarshalerType) || t.Implements(textAppenderType))
	return func(k reflect.Value) (string, error) {
		if nillable && k.IsNil() {
			return "", nil
		}
		name, err := keyName(k, false)
		if errors.Is(err, errNonStringName) {
			return "", &keyNameError{}
		}
		return name, err
	}
}

// errNonStringName is keyName's report that a key cannot be a member name;
// constructKeyNameFunc turns it into a keyNameError.
var errNonStringName = errors.New("non-string member name")

// keyName names the key v. addr reports that v is addressable in the
// sense encoding/json uses: reached through a pointer, so pointer-receiver
// methods apply. Map keys themselves, and values held by interfaces, are
// not.
func keyName(v reflect.Value, addr bool) (string, error) {
	name, err := keyNameAfter(v, addr, 0)
	if err == errKeyPointerChain { //nolint:errorlint // own sentinel, never wrapped
		// Look for the cycle from the key itself, as cycleError does from
		// the outermost value, so that the pointer found again is the one
		// encoding/json names.
		err = keyPointerChainError(v)
	}
	return name, err
}

// errKeyPointerChain is keyNameAfter's report that a key was reached through
// maxKeyPointerHops pointers in a row; keyName turns it into the error.
var errKeyPointerChain = errors.New("too many pointers in a row")

// maxKeyPointerHops is how many pointers in a row keyNameAfter follows in a
// key, as the encoder does in a value (see hop), before it looks for a
// cycle.
const maxKeyPointerHops = 1<<13 - 1

// keyNameAfter is keyName for a key reached through hops pointers in a row.
// A key that refers to itself through pointers and interfaces alone, which
// encoding/json follows until the stack overflows, fails instead, as such a
// value does (see keyPointerChainError).
func keyNameAfter(v reflect.Value, addr bool, hops int) (string, error) {
	t := v.Type()
	switch t.Kind() {
	case reflect.Interface:
		if v.IsNil() {
			return "", errNonStringName
		}
		d := v.Elem()
		if d.Kind() == reflect.Pointer && d.IsNil() {
			// A key of exactly a text interface holding a nil pointer calls
			// the interface's method on it, as encoding/json does.
			var name string
			var err error
			switch t {
			case textAppenderType:
				name, err = callAppendText(v)
			case textMarshalerType:
				name, err = callMarshalText(v)
			default:
				return "", errNonStringName
			}
			return name, nilReceiverError(err, t)
		}
		// Only for exactly any: any other interface type, even an empty
		// one (type I interface{}), quotes the float as other keys.
		if t == interfaceType && d.Kind() == reflect.Float64 && d.Type() == float64Type {
			// encoding/json writes a float64 held by an any unquoted, which
			// is not a member name; Inf and NaN still fail as unsupported.
			if f := d.Float(); !math.IsInf(f, 0) && !math.IsNaN(f) {
				return "", errNonStringName
			}
		}
		return keyNameAfter(d, false, hops)

	case reflect.Pointer:
		if v.IsNil() {
			return "", errNonStringName
		}
		if hops++; hops >= maxKeyPointerHops {
			return "", errKeyPointerChain
		}
		return keyNameAfter(v.Elem(), true, hops)
	}

	if t == timeType {
		return timeKeyName(v)
	}
	if t.Kind() != reflect.String {
		switch {
		case t.Implements(textAppenderType):
			return callAppendText(v)
		case addr && reflect.PointerTo(t).Implements(textAppenderType):
			return callAppendText(v.Addr())
		case t.Implements(textMarshalerType):
			return callMarshalText(v)
		case addr && reflect.PointerTo(t).Implements(textMarshalerType):
			return callMarshalText(v.Addr())
		}
	}

	switch t.Kind() {
	case reflect.String:
		return v.String(), nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(v.Int(), 10), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return strconv.FormatUint(v.Uint(), 10), nil
	case reflect.Float32, reflect.Float64:
		b, err := encoder{}.encodeFloat(nil, v.Float(), t.Bits())
		if uve, ok := err.(*UnsupportedValueError); ok { //nolint:errorlint // encodeFloat's own error, never wrapped
			// The key, in its own type, as in encoding/json (see
			// constructFloatEncodeFunc).
			uve.Value = reflect.ValueOf(v.Interface())
		}
		return string(b), err
	case reflect.Complex64, reflect.Complex128, reflect.Chan, reflect.Func, reflect.UnsafePointer:
		return "", &UnsupportedTypeError{Type: t}
	case reflect.Slice:
		// A byte slice, which a pointer or interface key can reach, is
		// named in base64, as encoding/json writes a []byte value: with a
		// named byte type too, unless that type has a marshal method
		// (MarshalJSONTo, MarshalJSON, AppendText or MarshalText; unmarshal
		// methods don't count), which makes it an array. A nil slice is
		// written as null, which is not a member name.
		if t.Elem().Kind() == reflect.Uint8 && !v.IsNil() && !hasMarshalerMethods(t.Elem()) {
			return base64.StdEncoding.EncodeToString(v.Bytes()), nil
		}
	}
	if t.Kind() == reflect.Struct {
		// encoding/json writes a struct key with the struct's encoder,
		// which first fails on a format option (#104), even when the type
		// has MarshalJSON, which keys don't use.
		if _, _, format := structFieldCandidates(t, false); format != nil {
			return "", format.marshalError()
		}
	}
	return "", errNonStringName // bool, struct, array
}

// tooManyPointersMessage is the message of jsoncolor's own
// *UnsupportedValueError for 8191 pointers in a row that aren't a cycle,
// which encoding/json would follow.
const tooManyPointersMessage = "jsoncolor: too many pointers in a row"

// keyPointerChainError returns the error for a key, v, reached through
// maxKeyPointerHops pointers in a row: if the pointers and interfaces from
// v lead back to one already met, the *UnsupportedValueError encoding/json
// returns for a cyclic value, naming the first pointer found again from v
// in, as cycleError does; otherwise jsoncolor's own error for too many
// pointers.
func keyPointerChainError(v reflect.Value) error {
	type seenPointer struct {
		typ reflect.Type
		ptr unsafe.Pointer
	}
	seen := map[seenPointer]struct{}{}
	for {
		switch v.Kind() { //nolint:exhaustive // only pointers and interfaces lead on
		case reflect.Interface:
			if v.IsNil() {
				return &UnsupportedValueError{Str: tooManyPointersMessage}
			}
			v = v.Elem()
			continue
		case reflect.Pointer:
			if v.IsNil() {
				return &UnsupportedValueError{Str: tooManyPointersMessage}
			}
			k := seenPointer{typ: v.Type(), ptr: v.UnsafePointer()}
			if _, ok := seen[k]; ok {
				return &UnsupportedValueError{
					Value: reflect.ValueOf(v.Interface()),
					Str:   "encountered a cycle via " + v.Type().String(),
				}
			}
			seen[k] = struct{}{}
			v = v.Elem()
			continue
		}
		return &UnsupportedValueError{Str: tooManyPointersMessage}
	}
}

// timeKeyName names a time.Time key, or a non-nil pointer to one. Go
// 1.27's encoding/json writes it as it does a time.Time value, rather than
// with its AppendText method, so it fails with the value's error, naming
// MarshalJSON (see appendTime). A type that embeds time.Time does use the
// promoted AppendText.
func timeKeyName(v reflect.Value) (string, error) {
	if v.Kind() == reflect.Pointer {
		v = v.Elem()
	}
	t, _ := keyInterface(v).(time.Time)
	b, err := appendTime(nil, t)
	return string(b), err
}

// callAppendText names a key through its AppendText method.
func callAppendText(v reflect.Value) (string, error) {
	ta, _ := keyInterface(v).(encoding.TextAppender)
	b, err := ta.AppendText(nil)
	if err != nil {
		return "", marshalerError(v, err, "AppendText")
	}
	return string(b), nil
}

// callMarshalText names a key through its MarshalText method.
func callMarshalText(v reflect.Value) (string, error) {
	tm, _ := keyInterface(v).(encoding.TextMarshaler)
	b, err := tm.MarshalText()
	if err != nil {
		return "", marshalerError(v, err, "MarshalText")
	}
	return string(b), nil
}

// appendPointerToken appends a JSON pointer token, escaping '~' and '/' as
// RFC 6901 requires and replacing invalid UTF-8, as encoding/json does.
func appendPointerToken(b []byte, tok string) []byte {
	for _, r := range tok {
		switch r {
		case '~':
			b = append(b, "~0"...)
		case '/':
			b = append(b, "~1"...)
		default:
			b = utf8.AppendRune(b, r)
		}
	}
	return b
}

// truncatePointer shortens a JSON pointer to about n bytes for an error
// message, keeping whole tokens at each end, as encoding/json does.
func truncatePointer(s string, n int) string {
	if len(s) <= n {
		return s
	}
	i := n / 2
	j := len(s) - n/2
	if k := strings.LastIndexByte(s[:i], '/'); k > 0 {
		i = k
	}
	if k := strings.IndexByte(s[j:], '/'); k >= 0 {
		j += k + len("/")
	}
	for i > 0 {
		if r, rn := utf8.DecodeLastRuneInString(s[:i]); r != utf8.RuneError || rn != 1 {
			break
		}
		i--
	}
	for j < len(s) {
		if r, rn := utf8.DecodeRuneInString(s[j:]); r != utf8.RuneError || rn != 1 {
			break
		}
		j++
	}
	var middle string
	switch strings.Count(s[i:j], "/") {
	case 0:
		middle = "…"
	case 1:
		middle = "…/…"
	default:
		middle = "…/…/…"
	}
	if strings.HasPrefix(s[i:j], "/") && middle != "…" {
		middle = strings.TrimPrefix(middle, "…")
	}
	if strings.HasSuffix(s[i:j], "/") && middle != "…" {
		middle = strings.TrimSuffix(middle, "…")
	}
	return s[:i] + middle + s[j:]
}

// colorMarks returns the prefixes and suffixes of the colors in clrs, without
// the empty ones.
func colorMarks(clrs *Palette) []string {
	if clrs == nil {
		return nil
	}
	var marks []string
	for _, clr := range [...]*Color{
		&clrs.Null, &clrs.Bool, &clrs.Number, &clrs.String, &clrs.Key, &clrs.Bytes, &clrs.Time,
		&clrs.Punc, &clrs.Brackets, &clrs.Braces, &clrs.Comma, &clrs.Colon, &clrs.TextMarshaler,
	} {
		for _, mark := range [...]string{clr.Prefix(), clr.Suffix()} {
			if mark != "" && !slices.Contains(marks, mark) {
				marks = append(marks, mark)
			}
		}
	}
	return marks
}

// colorMarkLen returns the length of the longest of marks that b starts
// with, or 0 if it starts with none.
func colorMarkLen(b []byte, marks []string) int {
	n := 0
	for _, mark := range marks {
		if len(mark) > n && hasPrefix(b, mark) {
			n = len(mark)
		}
	}
	return n
}

// compactLen returns the length b would have in compact, uncolored JSON:
// without what clrs adds and whitespace between tokens, and, when indentr is
// enabled, without the prefixes and indents it adds after each newline.
// Strings are counted as written. The prefix and indent need not be
// whitespace, so after a newline exactly as many indents are skipped as
// were written: one per open object or array before a member, one fewer
// before the closing '}' or ']', which follows a value rather than '{',
// '[' or ','. What clrs adds is found by its text, so the length can be
// wrong if a color's prefix or suffix is itself JSON or whitespace, such as
// "[", or is the start of another's.
func compactLen(b []byte, clrs *Palette, indentr *Indenter) int {
	indented := indentr.enabled()
	marks := colorMarks(clrs)
	n, depth := 0, 0
	var last byte // the last byte counted outside strings
	for i := 0; i < len(b); {
		if k := colorMarkLen(b[i:], marks); k != 0 {
			i += k
			continue
		}
		c := b[i]
		switch {
		case c == '"':
			// A string, through its closing quote.
			j := i + 1
			for j < len(b) && b[j] != '"' {
				if b[j] == '\\' {
					j++
				}
				j++
			}
			j = min(j+1, len(b))
			n += j - i
			i = j
			last = '"'
		case c == 0x1b:
			// Another ANSI style sequence, ESC '[' ... 'm': in a trusted
			// RawMessage, or left where the end of one color and the start
			// of the next were together taken for a longer one.
			j := i + 1
			for j < len(b) && b[j] != 'm' {
				j++
			}
			i = min(j+1, len(b))
		case indented && c == '\n':
			i++
			if hasPrefix(b[i:], indentr.prefix) {
				i += len(indentr.prefix)
			}
			k := depth
			if last != '{' && last != '[' && last != ',' {
				k-- // before the closing bracket
			}
			for ; k > 0 && indentr.indent != "" && hasPrefix(b[i:], indentr.indent); k-- {
				i += len(indentr.indent)
			}
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			i++
		default:
			switch c {
			case '{', '[':
				depth++
			case '}', ']':
				depth--
			}
			n++
			i++
			last = c
		}
	}
	return n
}

// keyInterface returns k, a map key, as an interface. Value.Interface copies
// an addressable value to memory of its own, where it shares that of one
// that isn't, such as reflect's MapKeys returns; mapIter reads keys into
// addressable memory, so an interface is made over it instead, without the
// copy. That memory is the encoder's own, alive while the map is encoded,
// and a value-receiver method called through the interface gets a copy of
// its receiver. A pointer-shaped value is held in the interface itself, as
// Value.Interface holds it, without a copy.
func keyInterface(k reflect.Value) any {
	if !k.CanAddr() {
		return k.Interface()
	}
	t := k.Type()
	switch t.Kind() { //nolint:exhaustive // only these may be pointer-shaped, or are interfaces
	case reflect.Interface, reflect.Pointer, reflect.Map, reflect.Chan, reflect.Func, reflect.UnsafePointer:
		return k.Interface()
	case reflect.Struct, reflect.Array:
		if inlined(t) {
			return k.Interface()
		}
	}
	var x any
	e := (*iface)(unsafe.Pointer(&x))
	e.typ, e.ptr = typeid(t), k.Addr().UnsafePointer()
	return x
}

// Specialized encoders for string-keyed maps whose values are strings, bools
// or string slices. Without them these maps take the reflect-based generic
// map path, which allocates a reflect.Value per key and per value. Here the
// map is ranged over directly, and the members collected for sorted output
// live in a pooled slice, so encoding allocates nothing.
//
// One generic body serves all three value types. The value encoder is an
// ordinary encodeFunc; it receives the address of a scratch copy of the value
// held in the pooled slice, so the address never causes a heap allocation.

// mapEntry is one member of a string-keyed map, collected for sorted output.
type mapEntry[V any] struct {
	key string
	val V
}

// mapEntries is the pooled working storage for one encode of a map[string]V:
// the members when the output is sorted, and a scratch slot through which
// each value is handed to the value encoder.
type mapEntries[V any] struct {
	entries []mapEntry[V]
	scratch V
}

func (m *mapEntries[V]) Len() int           { return len(m.entries) }
func (m *mapEntries[V]) Less(i, j int) bool { return m.entries[i].key < m.entries[j].key }
func (m *mapEntries[V]) Swap(i, j int)      { m.entries[i], m.entries[j] = m.entries[j], m.entries[i] }

// mapEntriesPool pools mapEntries for one value type.
type mapEntriesPool[V any] struct {
	pool sync.Pool
}

func (p *mapEntriesPool[V]) get() *mapEntries[V] {
	if m, ok := p.pool.Get().(*mapEntries[V]); ok {
		return m
	}
	return new(mapEntries[V])
}

// put clears m, so the pool holds no references to the caller's data, and
// returns it to the pool.
func (p *mapEntriesPool[V]) put(m *mapEntries[V]) {
	clear(m.entries)
	m.entries = m.entries[:0]
	var zero V
	m.scratch = zero
	p.pool.Put(m)
}

var (
	mapStringStringPool      mapEntriesPool[string]
	mapStringBoolPool        mapEntriesPool[bool]
	mapStringStringSlicePool mapEntriesPool[[]string]
)

// encodeMapStringValues encodes m, applying encodeValue to each value. It is
// the shared body of the specialized string-keyed map encoders. encodeValue
// receives the address of a scratch copy of the value.
func encodeMapStringValues[V any](e encoder, b []byte, m map[string]V, pool *mapEntriesPool[V], encodeValue encodeFunc) ([]byte, error) {
	if m == nil {
		return appendNull(b, e.clrs), nil
	}
	if e.clrs == nil {
		return encodeMapStringValuesFast(e, b, m, pool, encodeValue)
	}

	if derr := e.enterMaybeEmpty(b, len(m)); derr != nil {
		return b, derr
	}
	start := len(b)
	var err error
	s := pool.get()
	ind := e.indentr.enabled() // decided once per container; see encodeStruct

	b = appendPunc(b, e.puncClrs, '{')
	if ind {
		e.indentr.depth++
	}

	n := 0
	if (e.flags & SortMapKeys) == 0 {
		for k, v := range m {
			if n != 0 {
				b = appendPunc(b, e.puncClrs, ',')
			}
			b = e.appendColoredMember(b, ind, k)

			s.scratch = v
			if b, err = encodeValue(e, b, unsafe.Pointer(&s.scratch)); err != nil {
				break
			}
			n++
		}
	} else {
		if cap(s.entries) < len(m) {
			s.entries = make([]mapEntry[V], 0, align(10, uintptr(len(m))))
		}
		for k, v := range m {
			s.entries = append(s.entries, mapEntry[V]{key: k, val: v})
		}
		sort.Sort(s)

		for i := range s.entries {
			if n != 0 {
				b = appendPunc(b, e.puncClrs, ',')
			}
			b = e.appendColoredMember(b, ind, s.entries[i].key)

			if b, err = encodeValue(e, b, unsafe.Pointer(&s.entries[i].val)); err != nil {
				break
			}
			n++
		}
	}

	pool.put(s)

	if err != nil {
		return b[:start], err
	}

	if ind {
		e.indentr.depth--
		if n > 0 {
			b = append(b, '\n')
			b = e.indentr.appendIndentFast(b)
		}
	}

	return appendPunc(b, e.puncClrs, '}'), nil
}

// encodeMapStringValuesFast is the colorless path for encodeMapStringValues.
// The caller must have checked that m is non-nil and e.clrs is nil;
// indentation is decided here once.
func encodeMapStringValuesFast[V any](e encoder, b []byte, m map[string]V, pool *mapEntriesPool[V], encodeValue encodeFunc) ([]byte, error) {
	if derr := e.enterMaybeEmpty(b, len(m)); derr != nil {
		return b, derr
	}
	ind := e.indentr.enabled()
	start := len(b)
	var err error
	s := pool.get()

	b = append(b, '{')
	if ind {
		e.indentr.depth++
	}

	n := 0
	if (e.flags & SortMapKeys) == 0 {
		for k, v := range m {
			b = e.appendFastMember(b, n, ind, k)
			s.scratch = v
			if b, err = encodeValue(e, b, unsafe.Pointer(&s.scratch)); err != nil {
				break
			}
			n++
		}
	} else {
		if cap(s.entries) < len(m) {
			s.entries = make([]mapEntry[V], 0, align(10, uintptr(len(m))))
		}
		for k, v := range m {
			s.entries = append(s.entries, mapEntry[V]{key: k, val: v})
		}
		sort.Sort(s)

		for i := range s.entries {
			b = e.appendFastMember(b, n, ind, s.entries[i].key)
			if b, err = encodeValue(e, b, unsafe.Pointer(&s.entries[i].val)); err != nil {
				break
			}
			n++
		}
	}

	pool.put(s)

	if err != nil {
		return b[:start], err
	}

	if ind {
		e.indentr.depth--
		if n > 0 {
			b = append(b, '\n')
			b = e.indentr.appendIndentFast(b)
		}
	}

	return append(b, '}'), nil
}

func (e encoder) encodeMapStringString(b []byte, p unsafe.Pointer) ([]byte, error) {
	return encodeMapStringValues(e, b, *(*map[string]string)(p), &mapStringStringPool, encoder.encodeString)
}

func (e encoder) encodeMapStringBool(b []byte, p unsafe.Pointer) ([]byte, error) {
	return encodeMapStringValues(e, b, *(*map[string]bool)(p), &mapStringBoolPool, encoder.encodeBool)
}

// constructMapStringStringSliceEncodeFunc returns the encoder for
// map[string][]string, given the codec for []string.
func constructMapStringStringSliceEncodeFunc(encodeValue encodeFunc) encodeFunc {
	return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return encodeMapStringValues(e, b, *(*map[string][]string)(p), &mapStringStringSlicePool, encodeValue)
	}
}
