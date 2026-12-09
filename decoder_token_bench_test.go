package jsoncolor

import (
	"bytes"
	stdjson "encoding/json"
	"io"
	"testing"
)

// BenchmarkDecoderToken reads codeJSON with Decoder.Token (#135): every token
// of it, compact and indented, the indented whitespace being what the
// Decoder skips between tokens (#144); and, as code that streams a large
// array does, an array of its nodes with Token for the brackets, More, and
// Decode for each element.
func BenchmarkDecoderToken(b *testing.B) {
	if codeJSON == nil {
		codeInit()
	}
	var indented bytes.Buffer
	if err := Indent(&indented, codeJSON, "", "  "); err != nil {
		b.Fatal(err)
	}
	for _, in := range []struct {
		name string
		data []byte
	}{
		{"compact", codeJSON},
		{"indented", indented.Bytes()},
	} {
		b.Run(in.name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(in.data)))
			for b.Loop() {
				dec := NewDecoder(bytes.NewReader(in.data))
				for {
					_, err := dec.Token()
					if err == io.EOF {
						break
					}
					if err != nil {
						b.Fatal(err)
					}
				}
			}
		})
	}

	b.Run("elements", func(b *testing.B) {
		// The corpus's nodes, without their kids, as one array.
		var nodes []codeNode
		var walk func(n *codeNode)
		walk = func(n *codeNode) {
			nodes = append(nodes, codeNode{
				Name: n.Name, CLWeight: n.CLWeight, Touches: n.Touches,
				MinT: n.MinT, MaxT: n.MaxT, MeanT: n.MeanT,
			})
			for _, k := range n.Kids {
				walk(k)
			}
		}
		walk(codeStruct.Tree)
		data, err := stdjson.MarshalIndent(nodes, "", "  ")
		if err != nil {
			b.Fatal(err)
		}

		b.ReportAllocs()
		b.SetBytes(int64(len(data)))
		for b.Loop() {
			dec := NewDecoder(bytes.NewReader(data))
			if _, err := dec.Token(); err != nil {
				b.Fatal(err)
			}
			for dec.More() {
				var n codeNode
				if err := dec.Decode(&n); err != nil {
					b.Fatal(err)
				}
			}
			if _, err := dec.Token(); err != nil {
				b.Fatal(err)
			}
		}
	})
}
