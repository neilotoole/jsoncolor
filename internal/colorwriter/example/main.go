//go:build goexperiment.jsonv2

package main

import (
	"encoding/json/jsontext"
	stdjson "encoding/json/v2"
	"io"
	"log"
	"os"

	"github.com/neilotoole/jsoncolor"
	"github.com/neilotoole/jsoncolor/internal/colorwriter"
	json "github.com/neilotoole/jsoncolor/internal/v2"
)

type S struct{ Count int }

var _ stdjson.MarshalerTo = S{}

func (s S) MarshalJSONTo(enc *jsontext.Encoder) error {
	return stdjson.MarshalEncode(enc, map[string]int{"total": s.Count})
}

func main() {
	value := struct {
		S S `json:"s"`
	}{S: S{Count: 3}}

	out := colorwriter.New(os.Stdout, jsoncolor.DefaultColors())
	if err := json.MarshalWrite(out, value, jsontext.WithIndent("  ")); err != nil {
		log.Fatal(err)
	}
	if _, err := io.WriteString(out, "\n"); err != nil {
		log.Fatal(err)
	}
}
