package json

import (
	"encoding/json/jsontext"
	stdjson2 "encoding/json/v2"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"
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

// TestMarkPaths checks that a mark records its path only to maxPathDepth,
// and while the paths recorded stay within budget.
func TestMarkPaths(t *testing.T) {
	stamp := time.Unix(0, 0)
	var deep any = map[string]time.Time{"t": stamp}
	for range maxPathDepth {
		deep = map[string]any{"m": deep}
	}
	obs := observe(t, []any{map[string]time.Time{"t": stamp}, deep})
	if n := len(obs.marks); n != 2 {
		t.Fatalf("%d marks, want 2", n)
	}
	if obs.marks[0].path != "/0/t" || obs.marks[1].path != "" || obs.marks[1].depth <= maxPathDepth {
		t.Errorf("paths = %q at depth %d and %q at depth %d, want /0/t, and none below %d",
			obs.marks[0].path, obs.marks[0].depth, obs.marks[1].path, obs.marks[1].depth, maxPathDepth)
	}

	// A long name above many marks.
	items := make([]map[string]time.Time, 2000)
	for i := range items {
		items[i] = map[string]time.Time{"t": stamp}
	}
	long := strings.Repeat("k", 20000)
	obs = observe(t, map[string]any{long: items})
	if limit := pathBudget*int64(obs.marks[len(obs.marks)-1].offset) + pathSlack + int64(len(long)) + 100; int64(obs.pathBytes) > limit {
		t.Errorf("paths take %d bytes, over the budget of %d", obs.pathBytes, limit)
	}
}
