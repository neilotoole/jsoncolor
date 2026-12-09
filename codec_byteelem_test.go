package jsoncolor_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// valueJSONByte and valueTextByte are byte types whose value-receiver
// methods record what they're called with; ptrJSONByte's method has a
// pointer receiver.
type (
	valueJSONByte byte
	valueTextByte byte
	ptrJSONByte   byte
	mixedByte     byte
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

func (*ptrJSONByte) UnmarshalJSON(b []byte) error {
	byteElemCalls = append(byteElemCalls, "ptr-json:"+string(b))
	return nil
}

func (mixedByte) UnmarshalText(b []byte) error {
	byteElemCalls = append(byteElemCalls, "mixed-text:"+string(b))
	return nil
}

func (*mixedByte) UnmarshalJSON(b []byte) error {
	byteElemCalls = append(byteElemCalls, "mixed-json:"+string(b))
	return nil
}

// TestUnmarshal_ByteElemValueMethods checks that decoding a JSON array into
// a slice of a byte type calls the type's value-receiver UnmarshalJSON or
// UnmarshalText for each element, as encoding/json does, instead of
// panicking, as v0.10.1 did ("reflect: Elem of invalid type", #119). As for
// a pointer-receiver method, a null element is skipped, and UnmarshalJSON
// is preferred to UnmarshalText.
func TestUnmarshal_ByteElemValueMethods(t *testing.T) {
	byteElemCalls = nil
	var j []valueJSONByte
	require.NoError(t, jsoncolor.Unmarshal([]byte(`[1,null,"x"]`), &j))
	require.Len(t, j, 3)
	require.Equal(t, []string{"json:1", `json:"x"`}, byteElemCalls)

	byteElemCalls = nil
	var x []valueTextByte
	require.NoError(t, jsoncolor.Unmarshal([]byte(`["a","b\n"]`), &x))
	require.Len(t, x, 2)
	require.Equal(t, []string{"text:a", "text:b\n"}, byteElemCalls)

	byteElemCalls = nil
	var m []mixedByte
	require.NoError(t, jsoncolor.Unmarshal([]byte(`[1,"a"]`), &m))
	require.Equal(t, []string{"mixed-json:1", `mixed-json:"a"`}, byteElemCalls)

	// A pointer-receiver method, as in v0.10.1.
	byteElemCalls = nil
	var p []ptrJSONByte
	require.NoError(t, jsoncolor.Unmarshal([]byte(`[1,null,"x"]`), &p))
	require.Len(t, p, 3)
	require.Equal(t, []string{"ptr-json:1", `ptr-json:"x"`}, byteElemCalls)

	// A JSON string is base64, as in v0.10.1 and encoding/json.
	byteElemCalls = nil
	require.NoError(t, jsoncolor.Unmarshal([]byte(`"AQI="`), &j))
	require.Equal(t, []valueJSONByte{1, 2}, j)
	require.Empty(t, byteElemCalls)
}
