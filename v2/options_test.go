//go:build goexperiment.jsonv2

package json

import (
	stdjson2 "encoding/json/v2"
	"slices"
	"testing"
)

func TestSelectColors(t *testing.T) {
	direct := &Colors{Number: Color("\x1b[35m")}
	joined := &Colors{Number: Color("\x1b[36m")}
	layout := Deterministic(true)
	coloredLayout := StringifyNumbers(true)
	clearedLayout := StringifyNumbers(false)
	lookup := func(opt Options) (*Colors, bool) {
		switch opt {
		case coloredLayout:
			return joined, true
		case clearedLayout:
			return nil, true
		default:
			return nil, false
		}
	}
	for _, tc := range []struct {
		name      string
		input     []Options
		forwarded []Options
		palette   *Colors
	}{
		{"nil option leaves palette", []Options{WithColors(direct), nil, layout}, []Options{nil, layout}, direct},
		{"joined palette wins", []Options{WithColors(direct), coloredLayout}, []Options{coloredLayout, WithColors(nil)}, joined},
		{"direct palette wins", []Options{coloredLayout, WithColors(direct)}, []Options{coloredLayout, WithColors(nil)}, direct},
		{"direct clear wins", []Options{coloredLayout, WithColors(nil)}, []Options{coloredLayout, WithColors(nil)}, nil},
		{"joined clear wins", []Options{WithColors(direct), clearedLayout}, []Options{clearedLayout}, nil},
		{"joined list already cleared", []Options{coloredLayout, clearedLayout}, []Options{coloredLayout, clearedLayout}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backing := append(slices.Clone(tc.input), layout)
			forwarded, palette := selectColors(backing[:len(tc.input)], lookup)
			if !slices.Equal(forwarded, tc.forwarded) || palette != tc.palette {
				t.Errorf("selectColors = %v, %p, want %v, %p", forwarded, palette, tc.forwarded, tc.palette)
			}
			if !slices.Equal(backing[:len(tc.input)], tc.input) || backing[len(tc.input)] != layout {
				t.Error("selectColors changed the caller's options backing array")
			}
		})
	}
}

func TestJoinedColorsStdlibInterop(t *testing.T) {
	if joinedColorsLookup() == nil {
		t.Skip("stdlib lacks third-party option support")
	}
	palette := &Colors{String: Color("\x1b[35m")}
	base := stdjson2.JoinOptions(stdjson2.Deterministic(true))
	joined := JoinOptions(base, WithColors(palette))
	rejoined := stdjson2.JoinOptions(joined, stdjson2.StringifyNumbers(true))
	if got, ok := GetOption(rejoined, WithColors); !ok || got != palette {
		t.Errorf("GetOption = %p, %t, want %p, true", got, ok, palette)
	}
	if got, err := Marshal(1, rejoined); err != nil || string(got) != "\x1b[35m\"1\"\x1b[0m" {
		t.Errorf("Marshal with joined palette = %q, %v", got, err)
	}
	if got, err := stdjson2.Marshal(1, rejoined); err != nil || string(got) != `"1"` {
		t.Errorf("stdlib Marshal with joined palette = %q, %v", got, err)
	}
	cleared := JoinOptions(rejoined, WithColors(nil))
	if got, ok := GetOption(cleared, WithColors); !ok || got != nil {
		t.Errorf("GetOption after clearing = %p, %t, want nil, true", got, ok)
	}
	if got, err := Marshal(1, cleared); err != nil || string(got) != `"1"` {
		t.Errorf("Marshal after clearing = %q, %v", got, err)
	}
	if got, ok := GetOption(rejoined, WithColors); !ok || got != palette {
		t.Errorf("GetOption on earlier join = %p, %t, want %p, true", got, ok, palette)
	}
}
