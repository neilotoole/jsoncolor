//go:build unix

package outfile_test

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// TestGroup checks that a replaced file keeps its group, which a new file
// in the directory might not get.
func TestGroup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.json")
	if err := os.WriteFile(path, []byte("old"), 0o640); err != nil {
		t.Fatal(err)
	}
	groups, err := os.Getgroups()
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	gid := -1
	for _, g := range groups {
		if g != int(fi.Sys().(*syscall.Stat_t).Gid) { //nolint:forcetypeassert,errcheck // Unix.
			gid = g
			break
		}
	}
	if gid < 0 || os.Chown(path, -1, gid) != nil {
		t.Skip("needs a second group to give the file")
	}
	write(t, path, true)
	check(t, path, "new")
	if fi, err = os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if got := int(fi.Sys().(*syscall.Stat_t).Gid); got != gid { //nolint:forcetypeassert,errcheck // Unix.
		t.Errorf("group = %d, want %d", got, gid)
	}
}
