//go:build goexperiment.jsonv2

package json_test

import (
	"bytes"
	"encoding/json/jsontext"
	stdjson "encoding/json/v2"
	"fmt"
	"strings"
	"testing"

	"github.com/neilotoole/jsoncolor"
	json "github.com/neilotoole/jsoncolor/internal/v2"
)

func ExampleWithColors() {
	palette := &jsoncolor.Colors{Number: jsoncolor.Color("\x1b[36m")}
	var output bytes.Buffer
	err := json.MarshalWrite(&output, map[string]int{"count": 2},
		jsontext.WithIndent("  "), json.WithColors(palette))
	if err != nil {
		panic(err)
	}
	fmt.Printf("%q\n", output.String())
	// Output:
	// "{\n  \"count\": \x1b[36m2\x1b[0m\n}"
}

func TestMarshalWithColors(t *testing.T) {
	palette := &jsoncolor.Colors{
		Key: jsoncolor.Color("\x1b[34m"), String: jsoncolor.Color("\x1b[32m"),
		Number: jsoncolor.Color("\x1b[36m"), Bool: jsoncolor.Color("\x1b[1m"),
		Null: jsoncolor.Color("\x1b[2m"), Punc: jsoncolor.Color("\x1b[31m"),
		Colon: jsoncolor.Color("\x1b[33m"),
	}
	v := map[string]any{"z": []any{true, nil, 5, `a"<b>`}, "a": map[string]int{"inner": 2}}
	plainOpts := stdjson.JoinOptions(stdjson.Deterministic(true),
		jsontext.WithIndent("  "), jsontext.WithIndentPrefix("  "))
	plain, err := stdjson.Marshal(v, plainOpts)
	if err != nil {
		t.Fatal(err)
	}
	opts := json.JoinOptions(plainOpts, json.WithColors(palette))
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

func TestJoinOptionsWithColors(t *testing.T) {
	first := &jsoncolor.Colors{Number: jsoncolor.Color("\x1b[34m")}
	last := &jsoncolor.Colors{Number: jsoncolor.Color("\x1b[36m")}
	base := json.JoinOptions(json.WithColors(first), json.Deterministic(false))
	opts := json.JoinOptions(base, nil, stdjson.Deterministic(true), json.WithColors(last))
	if got, ok := json.GetOption(opts, json.WithColors); !ok || got != last {
		t.Errorf("GetOption(WithColors) = %p, %t, want %p, true", got, ok, last)
	}
	if got, ok := json.GetOption(opts, stdjson.Deterministic); !ok || !got {
		t.Errorf("GetOption(Deterministic) = %t, %t, want true, true", got, ok)
	}
	if got, ok := json.GetOption(stdjson.Deterministic(true), json.WithColors); ok || got != nil {
		t.Errorf("GetOption(WithColors) = %p, %t for plain options, want nil, false", got, ok)
	}

	plain := json.JoinOptions(opts, json.WithColors(nil))
	if got, ok := json.GetOption(plain, json.WithColors); !ok || got != nil {
		t.Errorf("GetOption(WithColors) = %p, %t for explicit nil, want nil, true", got, ok)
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
	colors := json.WithColors(jsoncolor.DefaultColors())
	for name, opts := range map[string]json.Options{
		"direct": colors,
		"joined": json.JoinOptions(plain, colors),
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
	opts := json.JoinOptions(json.WithColors(jsoncolor.DefaultColors()), stdjson.StringifyNumbers(true))
	var output bytes.Buffer
	enc := jsontext.NewEncoder(&output)
	if err := json.MarshalEncode(enc, 3, opts); err == nil || output.Len() != 0 {
		t.Fatalf("MarshalEncode = %q, %v with a palette, want error and empty output", &output, err)
	}
	if err := json.MarshalEncode(enc, 3, opts, json.WithColors(nil)); err != nil || output.String() != "\"3\"\n" {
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
