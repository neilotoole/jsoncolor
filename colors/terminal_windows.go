package colors

import (
	"os"

	"golang.org/x/sys/windows"
)

// isColorTerminal reports whether f is a console that can show color, and
// enables virtual terminal processing on it if needed. It was contributed
// by @hermannm in https://github.com/neilotoole/jsoncolor/pull/27.
func isColorTerminal(f *os.File) bool {
	console := windows.Handle(f.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(console, &mode); err != nil {
		return false
	}

	var want uint32 = windows.ENABLE_PROCESSED_OUTPUT | windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING
	if (mode & want) == want {
		return true
	}

	mode |= want
	if err := windows.SetConsoleMode(console, mode); err != nil {
		return false
	}

	return true
}
