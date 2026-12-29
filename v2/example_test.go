package json_test

import (
	"bytes"
	"encoding/json/jsontext"
	stdjson2 "encoding/json/v2"
	"fmt"
	"log"

	"github.com/neilotoole/jsoncolor"
	"github.com/neilotoole/jsoncolor/colors"
	jsoncolor2 "github.com/neilotoole/jsoncolor/v2"
)

// Without a palette, Marshal is encoding/json/v2's Marshal: it takes the same
// options and returns the same bytes.
func ExampleMarshal() {
	value := map[string]any{"name": "jsoncolor", "count": 2}
	b, err := jsoncolor2.Marshal(value, stdjson2.Deterministic(true))
	if err != nil {
		log.Fatal(err)
	}
	std, err := stdjson2.Marshal(value, stdjson2.Deterministic(true))
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(string(b))
	fmt.Println(bytes.Equal(b, std))
	// Output:
	// {"count":2,"name":"jsoncolor"}
	// true
}

// WithPalette colors the output. Here the escape codes are printed quoted, to
// show them. Only the tokens that the palette gives a color are colored.
func ExampleWithPalette() {
	palette := &jsoncolor2.Palette{
		Key:    colors.SGR(34), // Blue.
		Number: colors.SGR(36), // Cyan.
	}
	b, err := jsoncolor2.Marshal(map[string]int{"count": 2}, jsoncolor2.WithPalette(palette))
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%q\n", b)
	// Output:
	// "{\x1b[34m\"count\"\x1b[39m:\x1b[36m2\x1b[39m}"
}

// One palette works with both packages: here, jsoncolor's Encoder and
// jsoncolor2's Marshal give the same output.
func Example_sharedPalette() {
	palette := jsoncolor.DefaultPalette()
	palette.Number = colors.SGR(35) // Magenta.
	value := map[string]any{"name": "jsoncolor", "count": 2}

	var v1 bytes.Buffer
	enc := jsoncolor.NewEncoder(&v1)
	enc.SetIndent("", "  ")
	enc.SetPalette(palette)
	if err := enc.Encode(value); err != nil {
		log.Fatal(err)
	}

	v2, err := jsoncolor2.Marshal(value, jsontext.WithIndent("  "), stdjson2.Deterministic(true),
		jsoncolor2.WithPalette(palette))
	if err != nil {
		log.Fatal(err)
	}
	// The Encoder ends each value with a newline; Marshal doesn't.
	fmt.Println(bytes.Equal(bytes.TrimSuffix(v1.Bytes(), []byte("\n")), v2))
	// Output:
	// true
}
