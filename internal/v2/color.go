//go:build goexperiment.jsonv2

package json

import (
	"bytes"

	"github.com/neilotoole/jsoncolor"
	"github.com/neilotoole/jsoncolor/internal/colorwriter"
)

// colorize applies the same token colors as the writer to a complete result.
func colorize(plain []byte, palette *jsoncolor.Colors) ([]byte, error) {
	var out bytes.Buffer
	out.Grow(len(plain))
	if _, err := colorwriter.New(&out, palette).Write(plain); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
