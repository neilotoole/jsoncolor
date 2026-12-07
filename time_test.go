package jsoncolor_test

import (
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// The times encoding/json fails to encode, as time.Time's MarshalJSON
// does, and the error it reports for each.
var unencodableTimes = []struct {
	name string
	t    time.Time
	err  string
}{
	{"year-10000", time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC), "year outside of range [0,9999]"},
	{"year-minus-1", time.Date(-1, 1, 1, 0, 0, 0, 0, time.UTC), "year outside of range [0,9999]"},
	{"zone-plus-25h", time.Date(2000, 1, 1, 0, 0, 0, 0, time.FixedZone("", 25*3600)), "timezone hour outside of range [0,23]"},
	{"zone-minus-24h", time.Date(2000, 1, 1, 0, 0, 0, 0, time.FixedZone("", -24*3600)), "timezone hour outside of range [0,23]"},
}

// TestMarshal_TimeOutOfRange checks that a time.Time that time.Time's
// MarshalJSON can't encode fails to encode, with and without colors, as a
// value and as a map key, with encoding/json's error (#108). It used to
// be written anyway.
func TestMarshal_TimeOutOfRange(t *testing.T) {
	for _, tc := range unencodableTimes {
		tt := tc.t
		for name, v := range map[string]any{
			"value":       tt,
			"pointer":     &tt,
			"field":       struct{ T time.Time }{tt},
			"any":         []any{tt},
			"map-key":     map[time.Time]int{tt: 1},
			"pointer-key": map[*time.Time]int{&tt: 1},
			"any-key":     map[any]int{tt: 1},
		} {
			for _, clrs := range []*jsoncolor.Colors{nil, jsoncolor.DefaultColors()} {
				msg := tc.name + "/" + name + ", colors " + strconv.FormatBool(clrs != nil)
				enc := jsoncolor.NewEncoder(new(discard))
				enc.SetColors(clrs)
				err := enc.Encode(v)
				var me *jsoncolor.MarshalerError
				require.ErrorAs(t, err, &me, msg)
				require.Equal(t, reflect.TypeFor[*time.Time](), me.Type, msg)
				require.EqualError(t, me.Err, tc.err, msg)
				require.EqualError(t, err, "json: error calling MarshalJSON for type *time.Time: "+tc.err, msg)
			}
		}
	}
}

// timePtr is a defined pointer to a time.Time, which has no methods.
type timePtr *time.Time

// TestMarshal_TimeDefinedPointerKey checks that a map key of a defined
// pointer type to time.Time, which has no methods, isn't named "" when
// nil, as a *time.Time key is: it fails as in encoding/json.
func TestMarshal_TimeDefinedPointerKey(t *testing.T) {
	_, err := jsoncolor.Marshal(map[timePtr]int{nil: 1})
	var uve *jsoncolor.UnsupportedValueError
	require.ErrorAs(t, err, &uve)

	tt := time.Date(2000, 1, 2, 3, 4, 5, 0, time.UTC)
	b, err := jsoncolor.Marshal(map[timePtr]int{&tt: 1})
	require.NoError(t, err)
	require.Equal(t, `{"2000-01-02T03:04:05Z":1}`, string(b))

	b, err = jsoncolor.Marshal(map[*time.Time]int{nil: 1})
	require.NoError(t, err)
	require.Equal(t, `{"":1}`, string(b))
}

// TestMarshal_TimeColored checks that a time.Time is still colored with
// Colors.Time.
func TestMarshal_TimeColored(t *testing.T) {
	clrs := &jsoncolor.Colors{Time: jsoncolor.Color("\x1b[35m")}
	b, err := jsoncolor.Marshal(time.Date(2000, 1, 2, 3, 4, 5, 6, time.UTC))
	require.NoError(t, err)
	require.Equal(t, `"2000-01-02T03:04:05.000000006Z"`, string(b))

	w := new(recorder)
	enc := jsoncolor.NewEncoder(w)
	enc.SetColors(clrs)
	require.NoError(t, enc.Encode(time.Date(2000, 1, 2, 3, 4, 5, 6, time.FixedZone("", 3600))))
	require.Equal(t, "\x1b[35m\"2000-01-02T03:04:05.000000006+01:00\"\x1b[0m\n", string(w.b))
}

// TestUnmarshal_TimeErrors checks that a time.Time is decoded from its
// unescaped string with time.Time's UnmarshalText, as encoding/json does,
// so that an invalid time fails with the time package's *time.ParseError,
// and the target keeps its value (#108). jsoncolor used to parse the
// string as it was in the input, and return an *UnmarshalTypeError.
func TestUnmarshal_TimeErrors(t *testing.T) {
	keep := time.Unix(5, 0).UTC()
	for _, tc := range []struct {
		in    string
		value string // the ParseError's Value
	}{
		{`"bad"`, "bad"},
		{`""`, ""},
		{`"2000-01-02T03:04"`, "2000-01-02T03:04"},
		{`"2000-01-02T03:04:05Z\""`, `2000-01-02T03:04:05Z"`},
		{"\"\x5cu0032000-01-02T03:04:05\"", "2000-01-02T03:04:05"},
		{`"2000-01-02t03:04:05z"`, "2000-01-02t03:04:05z"},
	} {
		got := keep
		err := jsoncolor.Unmarshal([]byte(tc.in), &got)
		var pe *time.ParseError
		require.ErrorAs(t, err, &pe, tc.in)
		require.Equal(t, tc.value, pe.Value, tc.in)
		require.Equal(t, time.RFC3339, pe.Layout, tc.in)
		require.Equal(t, keep, got, tc.in)

		var s struct{ T, U time.Time }
		err = jsoncolor.Unmarshal([]byte(`{"U":`+tc.in+`}`), &s)
		require.ErrorAs(t, err, &pe, tc.in)
	}

	// An escaped string is unescaped first.
	var got time.Time
	require.NoError(t, jsoncolor.Unmarshal([]byte("\"\x5cu0032000-01-02T03:04:05\x5cu005a\""), &got))
	require.Equal(t, time.Date(2000, 1, 2, 3, 4, 5, 0, time.UTC), got)

	// A value that isn't a string is still a type error.
	for _, in := range []string{`1`, `true`, `{}`, `[]`} {
		err := jsoncolor.Unmarshal([]byte(in), &got)
		var te *jsoncolor.UnmarshalTypeError
		require.ErrorAs(t, err, &te, in)
		require.Equal(t, reflect.TypeFor[time.Time](), te.Type, in)
	}
}

// TestUnmarshal_Duration checks that a time.Duration decodes as an int64,
// as encoding/json does: a JSON string, or a number that isn't an int64,
// fails with an *UnmarshalTypeError naming time.Duration, and leaves the
// target as it was (#108). jsoncolor used to parse a string with
// time.ParseDuration, and name int32 in the error for a number.
func TestUnmarshal_Duration(t *testing.T) {
	for _, in := range []string{
		`"1s"`, `"1000"`, `""`, "\"\x5cu0031s\"", `1.5`, `1e3`, `-1e3`, `9223372036854775808`,
		`-9223372036854775809`, `true`, `{}`, `[]`,
	} {
		got := time.Duration(5)
		err := jsoncolor.Unmarshal([]byte(in), &got)
		var te *jsoncolor.UnmarshalTypeError
		require.ErrorAs(t, err, &te, in)
		require.Equal(t, reflect.TypeFor[time.Duration](), te.Type, in)
		require.Equal(t, time.Duration(5), got, in)
	}

	for in, want := range map[string]time.Duration{
		`1500`:                 1500,
		`-5`:                   -5,
		`0`:                    0,
		`-9223372036854775808`: -1 << 63,
		`9223372036854775807`:  1<<63 - 1,
	} {
		var got time.Duration
		require.NoError(t, jsoncolor.Unmarshal([]byte(in), &got), in)
		require.Equal(t, want, got, in)
	}

	// A malformed number is a syntax error, not a type error.
	for _, in := range []string{`123e`, `123.`, `1.e5`, `-`, `-1e`} {
		got := time.Duration(5)
		err := jsoncolor.Unmarshal([]byte(in), &got)
		var se *jsoncolor.SyntaxError
		require.ErrorAs(t, err, &se, in)
		require.Equal(t, time.Duration(5), got, in)
	}

	// Parse returns the input after a value that fails, so a caller can
	// go on from there.
	for _, in := range []string{
		`9223372036854775808 42`, `-9223372036854775809 42`, `1.5 42`, `1e3 42`, `"1s" 42`, `true 42`,
	} {
		var got time.Duration
		rest, err := jsoncolor.Parse([]byte(in), &got, 0)
		var te *jsoncolor.UnmarshalTypeError
		require.ErrorAs(t, err, &te, in)
		require.Equal(t, reflect.TypeFor[time.Duration](), te.Type, in)
		require.Equal(t, "42", string(rest), in)
	}

	// The string option quotes the number, as for an int64.
	var s struct {
		D time.Duration `json:",string"`
		P *time.Duration
	}
	require.NoError(t, jsoncolor.Unmarshal([]byte(`{"D":"1000","P":2000}`), &s))
	require.Equal(t, time.Duration(1000), s.D)
	require.Equal(t, time.Duration(2000), *s.P)

	err := jsoncolor.Unmarshal([]byte(`{"P":"1s"}`), &s)
	var te *jsoncolor.UnmarshalTypeError
	require.ErrorAs(t, err, &te)
	require.Equal(t, reflect.TypeFor[time.Duration](), te.Type)
}

// discard is an io.Writer that discards what it's given.
type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }

// recorder is an io.Writer that keeps what it's given.
type recorder struct{ b []byte }

func (r *recorder) Write(p []byte) (int, error) {
	r.b = append(r.b, p...)
	return len(p), nil
}
