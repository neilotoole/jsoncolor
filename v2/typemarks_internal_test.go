package json

import (
	"encoding/json/jsontext"
	stdjson2 "encoding/json/v2"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/neilotoole/jsoncolor/colors"
)

type quotedField struct {
	N int `json:"n,string"`
}

type formattedField struct {
	F float64 `json:"f,format:nonfinite"`
}

type plainField struct {
	N int `json:"n"`
}

type withMethod struct{}

func (withMethod) MarshalJSONTo(*jsontext.Encoder) error { return nil }

func TestMayQuote(t *testing.T) {
	for _, tc := range []struct {
		value any
		want  bool
	}{
		{1, false},
		{plainField{}, false},
		{[]plainField{}, false},
		{map[string]plainField{}, false},
		{time.Time{}, false},
		{quotedField{}, true},
		{formattedField{}, true},
		{&quotedField{}, true},
		{[]quotedField{}, true},
		{[2]quotedField{}, true},
		{map[string]quotedField{}, true},
		{map[quotedField]int{}, true},
		{struct{ Q quotedField }{}, true},
		{struct{ Q *quotedField }{}, true},
		{[]any{}, true},
		{withMethod{}, true},
	} {
		if got := mayQuote(reflect.TypeOf(tc.value)); got != tc.want {
			t.Errorf("mayQuote(%T) = %v, want %v", tc.value, got, tc.want)
		}
	}
}

// TestVerifyChecks checks that a mark colors a token only where its depth,
// its container's length, and its path where it has one, all match.
func TestVerifyChecks(t *testing.T) {
	plain := []byte(`{"x":"a","y":"b"}`)
	const offset = 12 // After "y", where the encoder is about to write its value.
	right := typeMark{depth: 1, length: 3, path: "/y", check: checkNone, color: Color{}}
	for _, tc := range []struct {
		name  string
		edit  func(*typeMark)
		color bool
	}{
		{"right", func(*typeMark) {}, true},
		{"no path", func(m *typeMark) { m.path = "" }, true},
		{"depth", func(m *typeMark) { m.depth = 2 }, false},
		{"length", func(m *typeMark) { m.length = 1 }, false},
		{"path", func(m *typeMark) { m.path = "/x" }, false},
	} {
		m := right
		tc.edit(&m)
		o := &observer{marks: []offsetMark{{offset, m}}}
		if _, ok := o.verify(plain)[13]; ok != tc.color {
			t.Errorf("%s: colored = %v, want %v", tc.name, ok, tc.color)
		}
	}
}

// observe encodes in as marshalColored does, and returns the observer.
func observe(t *testing.T, in any) *observer {
	t.Helper()
	obs := &observer{palette: DefaultPalette()}
	if err := stdjson2.MarshalWrite(io.Discard, &topLevel{obs: obs, in: in}, stdjson2.WithMarshalers(nil)); err != nil {
		t.Fatal(err)
	}
	return obs
}

// TestMarkPaths checks that a mark records its path while the paths
// recorded stay within budget, at any depth.
func TestMarkPaths(t *testing.T) {
	stamp := time.Unix(0, 0)
	var deep any = map[string]time.Time{"t": stamp}
	for range 40 {
		deep = map[string]any{"m": deep}
	}
	obs := observe(t, []any{map[string]time.Time{"t": stamp}, deep})
	if n := len(obs.marks); n != 2 {
		t.Fatalf("%d marks, want 2", n)
	}
	if obs.marks[0].path != "/0/t" || !strings.HasSuffix(string(obs.marks[1].path), "/m/m/t") {
		t.Errorf("paths = %q and %q, want /0/t and a deep one", obs.marks[0].path, obs.marks[1].path)
	}

	// A long name above many marks: once paths are over budget, values
	// that need one get no mark.
	items := make([]map[string]time.Time, 2000)
	for i := range items {
		items[i] = map[string]time.Time{"t": stamp}
	}
	obs = observe(t, map[string]any{strings.Repeat("k", 20000): items})
	last := obs.marks[len(obs.marks)-1]
	if limit := pathBudget*last.offset + pathSlack; int64(obs.pathBytes) > limit {
		t.Errorf("paths take %d bytes, over the budget of %d", obs.pathBytes, limit)
	}
	if len(obs.marks) == len(items) || len(obs.marks) == 0 {
		t.Errorf("%d of %d values marked, want some but not all", len(obs.marks), len(items))
	}
	for _, m := range obs.marks {
		if m.path == "" {
			t.Fatalf("a mark at %d has no path", m.offset)
		}
	}
}

type emptyText struct{}

func (emptyText) MarshalText() ([]byte, error) { return nil, nil }

// TestUnrecordedMarkClears checks that a value whose mark isn't recorded,
// as its path is over budget, still clears the mark of a value dropped at
// its offset, which would otherwise color it.
func TestUnrecordedMarkClears(t *testing.T) {
	savedBudget, savedSlack := pathBudget, pathSlack
	pathBudget, pathSlack = 0, 3 // Room for one path, "/x".
	defer func() { pathBudget, pathSlack = savedBudget, savedSlack }()

	palette := &Palette{String: colors.SGR(32), TextMarshaler: colors.SGR(33), Time: colors.SGR(35)}
	value := struct {
		X     emptyText            `json:"x,omitempty"`
		Extra map[string]time.Time `json:",embed"`
	}{Extra: map[string]time.Time{"x": time.Unix(0, 0).UTC()}}
	got, err := Marshal(value, palette)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"x":` + palette.String.Prefix() + `"1970-01-01T00:00:00Z"` + palette.String.Suffix() + `}`; string(got) != want {
		t.Errorf("Marshal = %q, want %q", got, want)
	}
}
