package outfile

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func failRename(t *testing.T) {
	t.Helper()
	rename = func(string, string) error { return errors.New("device or resource busy") }
	t.Cleanup(func() { rename = os.Rename })
}

func create(t *testing.T, path string) *File {
	t.Helper()
	f, err := Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if f.target == "" {
		t.Fatal("Create didn't make a new file to replace the file with")
	}
	if _, err = f.Write([]byte("new")); err != nil {
		t.Fatal(err)
	}
	return f
}

// TestRenameFails checks that Commit copies the new file over the file in
// place when it can't rename it, and removes the new file.
func TestRenameFails(t *testing.T) {
	failRename(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "out.json")
	if err := os.WriteFile(path, []byte("old content"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := create(t, path).Commit(); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "new" {
		t.Errorf("file = %q, %v, want %q", got, err, "new")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("dir holds %d files, want 1", len(entries))
	}
}

// TestCopyFails checks that when the new file can be neither renamed nor
// copied over the file, Commit keeps it and names it in the error.
func TestCopyFails(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs Unix permissions, as a user other than root")
	}
	failRename(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "out.json")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := create(t, path)
	if err := os.Chmod(path, 0o400); err != nil {
		t.Fatal(err)
	}
	err := f.Commit()
	if err == nil || !strings.Contains(err.Error(), f.f.Name()) {
		t.Fatalf("Commit error = %v, want one naming %s", err, f.f.Name())
	}
	if got, err := os.ReadFile(f.f.Name()); err != nil || string(got) != "new" {
		t.Errorf("new file = %q, %v, want %q", got, err, "new")
	}
}

// TestStdout checks that the file that standard output or error writes to
// is written in place.
func TestStdout(t *testing.T) {
	t.Run("stdout", func(t *testing.T) { testStdio(t, &os.Stdout) })
	t.Run("stderr", func(t *testing.T) { testStdio(t, &os.Stderr) })
}

func testStdio(t *testing.T, stdio **os.File) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.json")
	if err := os.WriteFile(path, []byte("old content"), 0o600); err != nil {
		t.Fatal(err)
	}
	stdout, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer stdout.Close()
	saved := *stdio
	*stdio = stdout
	defer func() { *stdio = saved }()

	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	f, err := Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Write([]byte("new")); err != nil {
		t.Fatal(err)
	}
	if err = f.Commit(); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) {
		t.Error("the file was replaced, not written in place")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "new" {
		t.Errorf("file = %q, %v, want %q", got, err, "new")
	}
}
