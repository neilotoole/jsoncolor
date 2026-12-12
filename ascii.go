package jsoncolor

import (
	"encoding/binary"
	"math/bits"
	"unsafe"
)

// asciiValidPrint returns true if b contains only printable ASCII characters.
//
// From https://github.com/segmentio/encoding/blob/v0.1.14/ascii/valid.go#L83
//
//go:nosplit
func asciiValidPrint(b []byte) bool {
	s, n := unsafe.Pointer(&b), uintptr(len(b))

	if n == 0 {
		return true
	}

	i := uintptr(0)
	p := *(*unsafe.Pointer)(s)

	for (n - i) >= 8 {
		x := *(*uint64)(unsafe.Pointer(uintptr(p) + i))
		if hasLess64(x, 0x20) || hasMore64(x, 0x7e) {
			return false
		}
		i += 8
	}

	if (n - i) >= 4 {
		x := *(*uint32)(unsafe.Pointer(uintptr(p) + i))
		if hasLess32(x, 0x20) || hasMore32(x, 0x7e) {
			return false
		}
		i += 4
	}

	var x uint32
	switch n - i {
	case 3:
		x = 0x20000000 | uint32(*(*uint8)(unsafe.Pointer(uintptr(p) + i))) | uint32(*(*uint16)(unsafe.Pointer(uintptr(p) + i + 1)))<<8
	case 2:
		x = 0x20200000 | uint32(*(*uint16)(unsafe.Pointer(uintptr(p) + i)))
	case 1:
		x = 0x20202000 | uint32(*(*uint8)(unsafe.Pointer(uintptr(p) + i)))
	default:
		return true
	}
	return !hasLess32(x, 0x20) && !hasMore32(x, 0x7e)
}

// https://graphics.stanford.edu/~seander/bithacks.html#HasLessInWord
const (
	hasLessConstL64 = (^uint64(0)) / 255
	hasLessConstR64 = hasLessConstL64 * 128

	hasLessConstL32 = (^uint32(0)) / 255
	hasLessConstR32 = hasLessConstL32 * 128

	hasMoreConstL64 = (^uint64(0)) / 255
	hasMoreConstR64 = hasMoreConstL64 * 128

	hasMoreConstL32 = (^uint32(0)) / 255
	hasMoreConstR32 = hasMoreConstL32 * 128
)

//go:nosplit
func hasLess64(x, n uint64) bool {
	return ((x - (hasLessConstL64 * n)) & ^x & hasLessConstR64) != 0
}

//go:nosplit
func hasLess32(x, n uint32) bool {
	return ((x - (hasLessConstL32 * n)) & ^x & hasLessConstR32) != 0
}

//go:nosplit
func hasMore64(x, n uint64) bool {
	return (((x + (hasMoreConstL64 * (127 - n))) | x) & hasMoreConstR64) != 0
}

//go:nosplit
func hasMore32(x, n uint32) bool {
	return (((x + (hasMoreConstL32 * (127 - n))) | x) & hasMoreConstR32) != 0
}

// The string encoder scans its input eight bytes at a time for characters
// that need escaping, using the SWAR (SIMD within a register) technique: a
// uint64 holds eight bytes, and arithmetic on the whole word answers "is any
// byte below 0x20" or "is any byte equal to c" for all eight at once, with the
// answer for each byte in that byte's most significant bit. Most strings need
// no escaping at all, and for those the whole string is appended in one copy.
// The approach follows the segmentio/encoding upstream.

const (
	swarLSB = 0x0101010101010101 // the low bit of every byte
	swarMSB = 0x8080808080808080 // the high bit of every byte
)

// escapeIndex returns the index of the first byte of s that the string
// encoder must escape, or -1 if there is none. A byte needs escaping when it
// is outside [0x20, 0x7f], or is a double quote or backslash, or, when
// escapeHTML is set, is one of < > &.
//
// The 8-byte loop may report a byte later in a word as needing escaping when
// it does not (a borrow from a lower byte can set a higher byte's high bit),
// but it never misses one, and the lowest set bit is always a true positive.
// Because the scalar encoder re-checks every byte from the returned index on,
// the only requirement is that no byte before the returned index needs
// escaping, and that holds.
func escapeIndex(s string, escapeHTML bool) int {
	i := 0
	for ; i+8 <= len(s); i += 8 {
		n := load64(s, i)
		// n itself contributes the high bit of every byte >= 0x80.
		mask := n | swarBelow(n, 0x20) | swarContains(n, '"') | swarContains(n, '\\')
		if escapeHTML {
			mask |= swarContains(n, '<') | swarContains(n, '>') | swarContains(n, '&')
		}
		if mask&swarMSB != 0 {
			return i + bits.TrailingZeros64(mask&swarMSB)/8
		}
	}

	for ; i < len(s); i++ {
		c := s[i]
		if c < 0x20 || c > 0x7f || c == '"' || c == '\\' || (escapeHTML && (c == '<' || c == '>' || c == '&')) {
			return i
		}
	}

	return -1
}

// load64 returns bytes s[i:i+8] as a little-endian uint64, so that s[i] is
// the least significant byte regardless of the machine's byte order. The
// compiler recognizes this pattern and emits a single unaligned load.
func load64(s string, i int) uint64 {
	_ = s[i+7] // bounds check hint
	return uint64(s[i]) | uint64(s[i+1])<<8 | uint64(s[i+2])<<16 | uint64(s[i+3])<<24 |
		uint64(s[i+4])<<32 | uint64(s[i+5])<<40 | uint64(s[i+6])<<48 | uint64(s[i+7])<<56
}

// swarBelow returns a word whose high bit is set in every byte of n that is
// below b. The result is only meaningful for bytes of n below 0x80 and for
// b below 0x80; a borrow from a byte that is below b can also set the high
// bit of the next more significant byte.
func swarBelow(n uint64, b byte) uint64 {
	return n - swarExpand(b)
}

// swarContains returns a word whose high bit is set in every byte of n that
// equals b, under the same caveats as swarBelow.
func swarContains(n uint64, b byte) uint64 {
	return (n ^ swarExpand(b)) - swarLSB
}

// swarExpand replicates b into all eight bytes of a word.
func swarExpand(b byte) uint64 {
	return swarLSB * uint64(b)
}

// Integer formatting. strconv.AppendInt is general over bases and carries a
// 65-byte scratch buffer; JSON only ever needs base 10 and at most 20 digits,
// so a dedicated formatter that writes two digits per step from a lookup
// table is measurably faster on integer-heavy values. Output is identical to
// strconv's, which the tests verify.

// digitPairs holds the decimal representations of 0 through 99, two bytes
// each, so pair i is at digitPairs[2*i : 2*i+2].
const digitPairs = "" +
	"00010203040506070809" +
	"10111213141516171819" +
	"20212223242526272829" +
	"30313233343536373839" +
	"40414243444546474849" +
	"50515253545556575859" +
	"60616263646566676869" +
	"70717273747576777879" +
	"80818283848586878889" +
	"90919293949596979899"

// digitPairs16 holds the same pairs as 16-bit words in the machine's byte
// order, so that a pair is written with one 16-bit store.
var digitPairs16 = func() (t [100]uint16) {
	for i := range t {
		t[i] = binary.NativeEndian.Uint16([]byte(digitPairs[2*i : 2*i+2]))
	}
	return t
}()

// appendInt appends the decimal representation of n to b.
func appendInt(b []byte, n int64) []byte {
	u := uint64(n) //nolint:gosec // two's-complement reinterpretation is intended
	if n < 0 {
		b = append(b, '-')
		u = -u // wraps correctly for math.MinInt64
	}
	return appendUint(b, u)
}

// appendUint appends the decimal representation of u to b.
func appendUint(b []byte, u uint64) []byte {
	if u < 10 {
		return append(b, byte('0'+u))
	}
	if u < 100 {
		return append(b, digitPairs[2*u], digitPairs[2*u+1])
	}

	// Fill a scratch buffer from the right, two digits per step. A uint64
	// has at most 20 decimal digits. The last step always writes a pair; a
	// leading zero is then skipped rather than branched around.
	var buf [20]byte
	i := len(buf)
	for u >= 100 {
		q := u / 100
		i -= 2
		binary.NativeEndian.PutUint16(buf[i:], digitPairs16[u-q*100])
		u = q
	}
	i -= 2
	binary.NativeEndian.PutUint16(buf[i:], digitPairs16[u])
	if u < 10 {
		i++
	}
	return append(b, buf[i:]...)
}
