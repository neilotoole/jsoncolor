package outfile_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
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

// skipUnlessPermissions skips a test that relies on file permissions, which
// root and Windows don't enforce as the test expects.
func skipUnlessPermissions(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs Unix permissions, as a user other than root")
	}
}

// TestReadOnlyFile checks that a file that can't be written is an error,
// as it is for os.Create, and isn't replaced.
func TestReadOnlyFile(t *testing.T) {
	skipUnlessPermissions(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "out.json")
	if err := os.WriteFile(path, []byte("old"), 0o444); err != nil {
		t.Fatal(err)
	}
	if f, err := outfile.Create(path); err == nil {
		f.Abort()
		t.Fatal("Create succeeded for a read-only file")
	}
	check(t, path, "old")
	checkOnly(t, dir, "out.json")
}

// TestReadOnlyDir checks that a file in a directory that can't be written
// is written in place.
func TestReadOnlyDir(t *testing.T) {
	skipUnlessPermissions(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "out.json")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	write(t, path, true)
	check(t, path, "new")
}

// TestLongName checks that a file whose name is as long as most file
// systems allow can be replaced.
func TestLongName(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, strings.Repeat("a", 250))
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	write(t, path, true)
	check(t, path, "new")
	checkOnly(t, dir, filepath.Base(path))
}

// TestHardLink checks that a file with another hard link is written in
// place, so that both names still name it.
func TestHardLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("link counts aren't checked on Windows")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "out.json")
	other := filepath.Join(dir, "other.json")
	// Longer than the new text, so that the file must be cut back.
	if err := os.WriteFile(path, []byte("old content"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(path, other); err != nil {
		t.Fatal(err)
	}
	write(t, path, true)
	check(t, other, "new")
}

// TestModeBits checks that the sticky bit is kept, as well as the
// permissions.
func TestModeBits(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no such mode bits")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "out.json")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	want := os.FileMode(0o640) | os.ModeSticky
	if err := os.Chmod(path, want); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode()&os.ModeSticky == 0 {
		t.Skip("the file system doesn't keep the sticky bit on a file")
	}
	write(t, path, true)
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode() & (os.ModePerm | os.ModeSticky); got != want {
		t.Errorf("mode = %v, want %v", got, want)
	}
}
