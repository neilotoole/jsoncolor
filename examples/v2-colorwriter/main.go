//go:build goexperiment.jsonv2

package main

import (
	"encoding/json/jsontext"
	stdjson2 "encoding/json/v2"
	"io"
	"log"
	"os"

	"github.com/neilotoole/jsoncolor"
	"github.com/neilotoole/jsoncolor/internal/colorwriter"
	jsoncolor2 "github.com/neilotoole/jsoncolor/v2"
)

type S struct {
	Count int
}

var _ stdjson2.MarshalerTo = S{}

func (s S) MarshalJSONTo(enc *jsontext.Encoder) error {
	return stdjson2.MarshalEncode(enc, map[string]int{"total": s.Count})
}

func main() {
	value := struct {
		S S `json:"s"`
	}{S: S{Count: 3}}

	out := colorwriter.New(os.Stdout, jsoncolor.DefaultColors())
	opts := jsoncolor2.JoinOptions(jsontext.WithIndent("  "), stdjson2.Deterministic(true))

	if err := jsoncolor2.MarshalWrite(out, value, opts); err != nil {
		log.Fatal(err)
	}
	if _, err := io.WriteString(out, "\n"); err != nil {
		log.Fatal(err)
	}
	if err := stdjson2.MarshalWrite(out, value, opts); err != nil {
		log.Fatal(err)
	}
	if _, err := io.WriteString(out, "\n"); err != nil {
		log.Fatal(err)
	}
}
