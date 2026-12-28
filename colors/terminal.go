package colors

import (
	"io"
	"os"
	"strings"
)

// IsColorTerminal reports whether w is a terminal that can show color. It
// honors these environment variables, in this order:
//
//   - [NO_COLOR], if not empty, turns color off.
//   - [FORCE_COLOR] set to "0" or "false", in any case and ignoring spaces
//     around it, turns color off. Set to any other value that isn't empty, it
//     turns color on, whatever w is: for example, when output is piped to
//     "less -R".
//   - TERM=dumb turns color off.
//
// force-color.org says that any value of FORCE_COLOR that isn't empty turns
// color on. Treating "0" and "false" as off follows sq and the npm package
// [supports-color], which much Node tooling uses: someone who sets
// FORCE_COLOR=0 means color to be off. (supports-color takes only those
// exact values, without the case and spaces.)
//
// Otherwise, it reports whether w is an *os.File for a terminal. On Windows,
// it enables virtual terminal processing on the console, and reports false
// if that fails. Use it with jsoncolor or jsoncolor/v2.
//
// [NO_COLOR]: https://no-color.org/
// [FORCE_COLOR]: https://force-color.org/
// [supports-color]: https://github.com/chalk/supports-color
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
	if getenv("NO_COLOR") != "" {
		return false, true
	}
	if force := getenv("FORCE_COLOR"); force != "" {
		switch strings.ToLower(strings.TrimSpace(force)) {
		case "0", "false":
			return false, true
		}
		return true, true
	}
	if getenv("TERM") == "dumb" {
		return false, true
	}
	return false, false
}
