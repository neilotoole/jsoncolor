//go:build goexperiment.jsonv2

package main

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"io"
	"log"
	"os"

	json2 "github.com/neilotoole/jsoncolor/v2"
)

type S struct {
	Count int
}

var _ jsonv2.MarshalerTo = S{}

func (s S) MarshalJSONTo(enc *jsontext.Encoder) error {
	return jsonv2.MarshalEncode(enc, map[string]int{"total": s.Count})
}

func main() {
	value := struct {
		S S `json:"s"`
	}{S: S{Count: 3}}

	out := json2.NewColorWriter(os.Stdout, json2.DefaultColors())
	opts := json2.JoinOptions(jsontext.WithIndent("  "), jsonv2.Deterministic(true))

	if err := json2.MarshalWrite(out, value, opts); err != nil {
		log.Fatal(err)
	}
	if _, err := io.WriteString(out, "\n"); err != nil {
		log.Fatal(err)
	}
	if err := jsonv2.MarshalWrite(out, value, opts); err != nil {
		log.Fatal(err)
	}
	if _, err := io.WriteString(out, "\n"); err != nil {
		log.Fatal(err)
	}
}
