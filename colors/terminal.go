package colors

import (
	"io"
	"os"
)

// IsColorTerminal reports whether w is a terminal that can show color. It
// honors these environment variables, in this order:
//
//   - [NO_COLOR], if not empty, turns color off.
//   - [FORCE_COLOR], if not empty, turns color on, whatever w is: for
//     example, when output is piped to "less -R".
//   - TERM=dumb turns color off.
//
// Otherwise, it reports whether w is an *os.File for a terminal. On Windows,
// it enables virtual terminal processing on the console, and reports false
// if that fails. The jsoncolor and jsoncolor/v2 packages share it.
//
// [NO_COLOR]: https://no-color.org/
// [FORCE_COLOR]: https://force-color.org/
func IsColorTerminal(w io.Writer) bool {
	if enabled, ok := colorFromEnv(os.Getenv); ok {
		return enabled
	}
	f, ok := w.(*os.File)
	return ok && f != nil && isColorTerminal(f)
}

// colorFromEnv reports the color setting that the environment decides, if
// any: ok is false if the caller should check the terminal. getenv is
// typically os.Getenv.
func colorFromEnv(getenv func(string) string) (enabled, ok bool) {
	switch {
	case getenv("NO_COLOR") != "":
		return false, true
	case getenv("FORCE_COLOR") != "":
		return true, true
	case getenv("TERM") == "dumb":
		return false, true
	}
	return false, false
}
