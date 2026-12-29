// Package outfile writes an output file so that a failed write leaves an
// existing file as it was, where it can. The example CLIs use it, since
// their output file may also be their input.
package outfile

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// File is an output file being written. Call Commit once the output is
// written, or Abort to drop it.
type File struct {
	f      *os.File
	target string      // The file that Commit replaces, or "" if f is the file itself.
	mode   fs.FileMode // The target's mode, which Commit gives f.
}

// Create opens path for writing. If path names an existing regular file,
// through any symlinks, and a new file can take its place with the same
// owner, group and mode, and without breaking a hard link, File writes to a
// new file beside it, which Commit renames over it. The file is then a new
// one: a handle already open on the old file still reads the old content,
// and what is written through it later is lost. Other metadata, such as
// extended attributes, isn't kept.
//
// Otherwise File writes to path itself, as os.Create does, so a failed write
// can leave the file cut short. That is so for a new file, a device, a file
// in a directory that can't be written, and the file that this process's
// standard output or error writes to, which a script may go on writing.
//
// As with os.Create, a file that can't be opened for writing is an error.
func Create(path string) (*File, error) {
	fi, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist) || err == nil && (!fi.Mode().IsRegular() || isStdio(fi)):
		return inPlace(os.Create(path))
	case err != nil:
		return nil, err
	}
	// Open the file as os.Create does, but without truncating it yet.
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	if replacement := replace(path, fi); replacement != nil {
		_ = f.Close()
		return replacement, nil
	}
	if err = f.Truncate(0); err != nil {
		_ = f.Close()
		return nil, err
	}
	return &File{f: f}, nil
}

// isStdio reports whether fi is the file of standard output or error.
func isStdio(fi fs.FileInfo) bool {
	for _, f := range []*os.File{os.Stdout, os.Stderr} {
		if sfi, err := f.Stat(); err == nil && os.SameFile(fi, sfi) {
			return true
		}
	}
	return false
}

func inPlace(f *os.File, err error) (*File, error) {
	if err != nil {
		return nil, err
	}
	return &File{f: f}, nil
}

// replace returns a new file beside the regular file at path, or nil if one
// can't take its place.
func replace(path string, fi fs.FileInfo) *File {
	gid, ok := replaceable(fi)
	if !ok {
		return nil
	}
	// Replace the file that the last symlink points to, not the link.
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil
	}
	// A short name, so that it is valid wherever the target's name is. It
	// is private until Commit gives it the target's mode.
	tmp, err := os.CreateTemp(filepath.Dir(target), ".jc-*.tmp")
	if err != nil {
		return nil
	}
	if gid >= 0 {
		if err = tmp.Chown(-1, gid); err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
			return nil
		}
	}
	mode := fi.Mode() & (fs.ModePerm | fs.ModeSetuid | fs.ModeSetgid | fs.ModeSticky)
	return &File{f: tmp, target: target, mode: mode}
}

// Write writes p to the file.
func (f *File) Write(p []byte) (int, error) { return f.f.Write(p) }

// rename is os.Rename, which a test can replace.
var rename = os.Rename

// Commit closes the file, and puts it in place of the file it replaces. If
// the new file can't be renamed over that file, as for a file that is a
// mount point, Commit copies it over that file in place. If the copy fails,
// the new file is kept, and the error names it.
func (f *File) Commit() error {
	if f.target == "" {
		return f.f.Close()
	}
	err := f.f.Chmod(f.mode)
	if closeErr := f.f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(f.f.Name())
		return err
	}
	if err = rename(f.f.Name(), f.target); err == nil {
		return nil
	}
	if err = copyFile(f.target, f.f.Name()); err != nil {
		return fmt.Errorf("%w; the output is in %s", err, f.f.Name())
	}
	return os.Remove(f.f.Name())
}

// copyFile copies the file src over the file dst, in place.
func copyFile(dst, src string) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := out.Close(); err == nil {
			err = closeErr
		}
	}()
	_, err = io.Copy(out, in)
	return err
}

// Abort closes the file and drops it, leaving the file it would replace as
// it was. A file written in place keeps what was written to it.
func (f *File) Abort() {
	_ = f.f.Close()
	if f.target != "" {
		_ = os.Remove(f.f.Name())
	}
}
