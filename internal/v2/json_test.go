package json_test

import (
	"bytes"
	"encoding/json/jsontext"
	stdjson "encoding/json/v2"
	"fmt"
	"strings"
	"testing"

	"github.com/neilotoole/jsoncolor"
	"github.com/neilotoole/jsoncolor/colors"
	json "github.com/neilotoole/jsoncolor/internal/v2"
)

func ExampleWithPalette() {
	palette := &jsoncolor.Palette{Number: colors.Raw("\x1b[36m", colors.Reset)}
	var output bytes.Buffer
	err := json.MarshalWrite(&output, map[string]int{"count": 2},
		jsontext.WithIndent("  "), json.WithPalette(palette))
	if err != nil {
		panic(err)
	}
	fmt.Printf("%q\n", output.String())
	// Output:
	// "{\n  \"count\": \x1b[36m2\x1b[0m\n}"
}

func TestMarshalWithPalette(t *testing.T) {
	palette := &jsoncolor.Palette{
		Key: colors.Raw("\x1b[34m", colors.Reset), String: colors.Raw("\x1b[32m", colors.Reset),
		Number: colors.Raw("\x1b[36m", colors.Reset), Bool: colors.Raw("\x1b[1m", colors.Reset),
		Null: colors.Raw("\x1b[2m", colors.Reset), Punc: colors.Raw("\x1b[31m", colors.Reset),
		Colon: colors.Raw("\x1b[33m", colors.Reset),
	}
	v := map[string]any{"z": []any{true, nil, 5, `a"<b>`}, "a": map[string]int{"inner": 2}}
	plainOpts := stdjson.JoinOptions(stdjson.Deterministic(true),
		jsontext.WithIndent("  "), jsontext.WithIndentPrefix("  "))
	plain, err := stdjson.Marshal(v, plainOpts)
	if err != nil {
		t.Fatal(err)
	}
	opts := json.JoinOptions(plainOpts, json.WithPalette(palette))
	got, err := json.Marshal(v, opts)
	if err != nil {
		t.Fatal(err)
	}
	strip := strings.NewReplacer("\x1b[0m", "", "\x1b[34m", "", "\x1b[32m", "",
		"\x1b[36m", "", "\x1b[1m", "", "\x1b[2m", "", "\x1b[31m", "", "\x1b[33m", "")
	if stripped := strip.Replace(string(got)); stripped != string(plain) {
		t.Fatalf("stripped output = %q, want %q", stripped, plain)
	}
	for _, token := range []string{"\x1b[34m\"inner\"\x1b[0m", "\x1b[33m:\x1b[0m",
		"\x1b[36m5\x1b[0m", "\x1b[1mtrue\x1b[0m", "\x1b[2mnull\x1b[0m",
		"\x1b[31m[\x1b[0m", "\x1b[32m\"a\\\"<b>\"\x1b[0m"} {
		if !strings.Contains(string(got), token) {
			t.Errorf("missing token %q in %q", token, got)
		}
	}

	var output bytes.Buffer
	if err := json.MarshalWrite(&output, v, opts); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, output.Bytes()) {
		t.Fatalf("MarshalWrite = %q, Marshal = %q", output.Bytes(), got)
	}
}

func TestJoinOptionsWithPalette(t *testing.T) {
	first := &jsoncolor.Palette{Number: colors.Raw("\x1b[34m", colors.Reset)}
	last := &jsoncolor.Palette{Number: colors.Raw("\x1b[36m", colors.Reset)}
	base := json.JoinOptions(json.WithPalette(first), json.Deterministic(false))
	opts := json.JoinOptions(base, nil, stdjson.Deterministic(true), json.WithPalette(last))
	if got, ok := json.GetOption(opts, json.WithPalette); !ok || got != last {
		t.Errorf("GetOption(WithPalette) = %p, %t, want %p, true", got, ok, last)
	}
	if got, ok := json.GetOption(opts, stdjson.Deterministic); !ok || !got {
		t.Errorf("GetOption(Deterministic) = %t, %t, want true, true", got, ok)
	}
	if got, ok := json.GetOption(stdjson.Deterministic(true), json.WithPalette); ok || got != nil {
		t.Errorf("GetOption(WithPalette) = %p, %t for plain options, want nil, false", got, ok)
	}

	plain := json.JoinOptions(opts, json.WithPalette(nil))
	if got, ok := json.GetOption(plain, json.WithPalette); !ok || got != nil {
		t.Errorf("GetOption(WithPalette) = %p, %t for explicit nil, want nil, true", got, ok)
	}
	if got, err := json.Marshal(3, plain); err != nil || string(got) != "3" {
		t.Errorf("Marshal with colors disabled = %q, %v, want 3", got, err)
	}
}

func TestColorOptionsBoundary(t *testing.T) {
	plain := json.JoinOptions(json.Deterministic(true))
	if got, err := stdjson.Marshal(3, plain); err != nil || string(got) != "3" {
		t.Fatalf("stdlib Marshal with plain joined options = %q, %v", got, err)
	}
	paletteOpt := json.WithPalette(jsoncolor.DefaultPalette())
	for name, opts := range map[string]json.Options{
		"direct": paletteOpt,
		"joined": json.JoinOptions(plain, paletteOpt),
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if p := recover(); p == nil || !strings.Contains(fmt.Sprint(p), "unknown option") {
					t.Fatalf("stdlib Marshal panic = %v, want unknown option", p)
				}
			}()
			_, _ = stdjson.Marshal(3, opts)
		})
	}
}

func TestColorOptionsWithPlainEncodersAndDecoders(t *testing.T) {
	opts := json.JoinOptions(json.WithPalette(jsoncolor.DefaultPalette()), stdjson.StringifyNumbers(true))
	var output bytes.Buffer
	enc := jsontext.NewEncoder(&output)
	if err := json.MarshalEncode(enc, 3, opts); err == nil || output.Len() != 0 {
		t.Fatalf("MarshalEncode = %q, %v with a palette, want error and empty output", &output, err)
	}
	if err := json.MarshalEncode(enc, 3, opts, json.WithPalette(nil)); err != nil || output.String() != "\"3\"\n" {
		t.Fatalf("MarshalEncode = %q, %v with colors disabled, want quoted 3", &output, err)
	}
	var n int
	input := []byte(`"3"`)
	if err := json.Unmarshal(input, &n, opts); err != nil || n != 3 {
		t.Errorf("Unmarshal = %d, %v, want 3", n, err)
	}
	n = 0
	if err := json.UnmarshalRead(bytes.NewReader(input), &n, opts); err != nil || n != 3 {
		t.Errorf("UnmarshalRead = %d, %v, want 3", n, err)
	}
	n = 0
	if err := json.UnmarshalDecode(jsontext.NewDecoder(bytes.NewReader(input)), &n, opts); err != nil || n != 3 {
		t.Errorf("UnmarshalDecode = %d, %v, want 3", n, err)
	}
}
