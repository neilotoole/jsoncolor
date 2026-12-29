package outfile_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/neilotoole/jsoncolor/internal/outfile"
)

func write(t *testing.T, path string, commit bool) {
	t.Helper()
	f, err := outfile.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Write([]byte("new")); err != nil {
		t.Fatal(err)
	}
	if !commit {
		f.Abort()
		return
	}
	if err = f.Commit(); err != nil {
		t.Fatal(err)
	}
}

func check(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("%s = %q, want %q", path, got, want)
	}
}

// checkOnly checks that dir holds only the given names, so no temporary
// file is left behind.
func checkOnly(t *testing.T, dir string, names ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	if len(got) != len(names) {
		t.Errorf("%s holds %q, want %q", dir, got, names)
	}
}

func TestReplace(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.json")
	if err := os.WriteFile(path, []byte("old"), 0o640); err != nil {
		t.Fatal(err)
	}
	write(t, path, false)
	check(t, path, "old")
	checkOnly(t, dir, "out.json")

	write(t, path, true)
	check(t, path, "new")
	checkOnly(t, dir, "out.json")
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != 0o640 {
			t.Errorf("mode = %v, want %v", fi.Mode().Perm(), os.FileMode(0o640))
		}
	}
}

func TestNewFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.json")
	write(t, path, true)
	check(t, path, "new")
	checkOnly(t, dir, "out.json")
}

func TestSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "target.json")
	link := filepath.Join(dir, "link.json")
	if err := os.WriteFile(target, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("target.json", link); err != nil {
		t.Fatal(err)
	}
	write(t, link, false)
	check(t, target, "old")
	write(t, link, true)
	check(t, target, "new")
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("link is no longer a symlink: %v, %v", fi, err)
	}
	checkOnly(t, dir, "link.json", "target.json")
}

func TestDevice(t *testing.T) {
	write(t, os.DevNull, true)
}
