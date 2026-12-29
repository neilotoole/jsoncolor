package colors_test

import (
	"bytes"
	"os"
	"testing"

	"github.com/neilotoole/jsoncolor/colors"
)

func TestIsColorTerminal(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	t.Setenv("FORCE_COLOR", "")
	t.Setenv("TERM", "xterm-256color")

	if colors.IsColorTerminal(nil) {
		t.Error("nil writer: want false")
	}
	if colors.IsColorTerminal(&bytes.Buffer{}) {
		t.Error("buffer: want false")
	}
	if colors.IsColorTerminal((*os.File)(nil)) {
		t.Error("nil file: want false")
	}
	f, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if colors.IsColorTerminal(f) {
		t.Error("regular file: want false")
	}

	t.Setenv("FORCE_COLOR", "1")
	if !colors.IsColorTerminal(&bytes.Buffer{}) {
		t.Error("FORCE_COLOR with a buffer: want true")
	}
	t.Setenv("FORCE_COLOR", "0")
	if colors.IsColorTerminal(&bytes.Buffer{}) {
		t.Error("FORCE_COLOR=0: want false")
	}
	t.Setenv("FORCE_COLOR", "1")
	t.Setenv("NO_COLOR", "1")
	if colors.IsColorTerminal(&bytes.Buffer{}) {
		t.Error("NO_COLOR and FORCE_COLOR: want false")
	}
}
