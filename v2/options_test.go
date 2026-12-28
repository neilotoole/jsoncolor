package json

import (
	stdjson2 "encoding/json/v2"
	"slices"
	"testing"

	"github.com/neilotoole/jsoncolor/colors"
)

func TestSelectPalette(t *testing.T) {
	direct := &Palette{Number: colors.Raw("\x1b[35m", colors.Reset)}
	joined := &Palette{Number: colors.Raw("\x1b[36m", colors.Reset)}
	layout := Deterministic(true)
	coloredLayout := StringifyNumbers(true)
	clearedLayout := StringifyNumbers(false)
	lookup := func(opt Options) (*Palette, bool) {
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
		palette   *Palette
	}{
		{"nil option leaves palette", []Options{WithPalette(direct), nil, layout}, []Options{nil, layout}, direct},
		{"joined palette wins", []Options{WithPalette(direct), coloredLayout}, []Options{coloredLayout, WithPalette(nil)}, joined},
		{"direct palette wins", []Options{coloredLayout, WithPalette(direct)}, []Options{coloredLayout, WithPalette(nil)}, direct},
		{"direct clear wins", []Options{coloredLayout, WithPalette(nil)}, []Options{coloredLayout, WithPalette(nil)}, nil},
		{"joined clear wins", []Options{WithPalette(direct), clearedLayout}, []Options{clearedLayout}, nil},
		{"joined list already cleared", []Options{coloredLayout, clearedLayout}, []Options{coloredLayout, clearedLayout}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backing := append(slices.Clone(tc.input), layout)
			forwarded, palette := selectPalette(backing[:len(tc.input)], lookup)
			if !slices.Equal(forwarded, tc.forwarded) || palette != tc.palette {
				t.Errorf("selectPalette = %v, %p, want %v, %p", forwarded, palette, tc.forwarded, tc.palette)
			}
			if !slices.Equal(backing[:len(tc.input)], tc.input) || backing[len(tc.input)] != layout {
				t.Error("selectPalette changed the caller's options backing array")
			}
		})
	}
}

func TestJoinedPaletteStdlibInterop(t *testing.T) {
	if joinedPaletteLookup() == nil {
		t.Skip("stdlib lacks third-party option support")
	}
	palette := &Palette{String: colors.Raw("\x1b[35m", colors.Reset)}
	base := stdjson2.JoinOptions(stdjson2.Deterministic(true))
	joined := JoinOptions(base, WithPalette(palette))
	rejoined := stdjson2.JoinOptions(joined, stdjson2.StringifyNumbers(true))
	if got, ok := GetOption(rejoined, WithPalette); !ok || got != palette {
		t.Errorf("GetOption = %p, %t, want %p, true", got, ok, palette)
	}
	if got, err := Marshal(1, rejoined); err != nil || string(got) != "\x1b[35m\"1\"\x1b[0m" {
		t.Errorf("Marshal with joined palette = %q, %v", got, err)
	}
	if got, err := stdjson2.Marshal(1, rejoined); err != nil || string(got) != `"1"` {
		t.Errorf("stdlib Marshal with joined palette = %q, %v", got, err)
	}
	cleared := JoinOptions(rejoined, WithPalette(nil))
	if got, ok := GetOption(cleared, WithPalette); !ok || got != nil {
		t.Errorf("GetOption after clearing = %p, %t, want nil, true", got, ok)
	}
	if got, err := Marshal(1, cleared); err != nil || string(got) != `"1"` {
		t.Errorf("Marshal after clearing = %q, %v", got, err)
	}
	if got, ok := GetOption(rejoined, WithPalette); !ok || got != palette {
		t.Errorf("GetOption on earlier join = %p, %t, want %p, true", got, ok, palette)
	}
}
