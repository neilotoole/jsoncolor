package jsoncolor

import (
	"io"

	"github.com/neilotoole/jsoncolor/colors"
)

// IsColorTerminal reports whether w is a terminal that can show color. It
// honors the [NO_COLOR], [FORCE_COLOR] and TERM=dumb environment variables;
// FORCE_COLOR set to 0 or false turns color off. It calls [colors.IsColorTerminal].
//
// [NO_COLOR]: https://no-color.org/
// [FORCE_COLOR]: https://force-color.org/
func IsColorTerminal(w io.Writer) bool { return colors.IsColorTerminal(w) }
