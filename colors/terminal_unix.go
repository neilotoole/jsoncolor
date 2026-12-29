//go:build !windows

package colors

import (
	"os"

	"golang.org/x/term"
)

// isColorTerminal reports whether f is a terminal.
func isColorTerminal(f *os.File) bool {
	return term.IsTerminal(int(f.Fd()))
}
