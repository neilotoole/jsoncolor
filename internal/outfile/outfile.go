// Package outfile writes an output file so that a failed write leaves an
// existing file as it was. The example CLIs use it, since their output file
// may also be their input.
package outfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// File is an output file being written. Call Commit once the output is
// written, or Abort to drop it.
type File struct {
	f      *os.File
	target string // The file that Commit replaces, or "" if f is the file itself.
}

// Create opens path for writing. If path names an existing regular file,
// through any symlinks, File writes to a new file beside it, and Commit
// renames that over it, with its permissions. Otherwise, as for a new file
// or a device, File writes to path itself, as os.Create does.
func Create(path string) (*File, error) {
	fi, err := os.Stat(path)
	switch {
	case err == nil && fi.Mode().IsRegular():
		return replace(path, fi.Mode().Perm())
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return nil, err
	}
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	return &File{f: f}, nil
}

// replace opens a new file beside the regular file at path, with perm.
func replace(path string, perm fs.FileMode) (*File, error) {
	// Replace the file that the last symlink points to, not the link.
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	dir, base := filepath.Split(target)
	if dir == "" {
		dir = "."
	}
	tmp, err := os.CreateTemp(dir, "."+base+".*.tmp")
	if err != nil {
		return nil, err
	}
	if err = tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return nil, err
	}
	return &File{f: tmp, target: target}, nil
}

// Write writes p to the file.
func (f *File) Write(p []byte) (int, error) { return f.f.Write(p) }

// Commit closes the file, and puts it in place of the file it replaces.
func (f *File) Commit() error {
	if err := f.f.Close(); err != nil {
		f.remove()
		return err
	}
	if f.target == "" {
		return nil
	}
	if err := os.Rename(f.f.Name(), f.target); err != nil {
		f.remove()
		return err
	}
	return nil
}

// Abort closes the file and drops it, leaving the file it would replace as
// it was. A file written in place keeps what was written to it.
func (f *File) Abort() {
	_ = f.f.Close()
	f.remove()
}

func (f *File) remove() {
	if f.target != "" {
		_ = os.Remove(f.f.Name())
	}
}
