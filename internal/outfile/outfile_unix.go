//go:build unix

package outfile

import (
	"io/fs"
	"os"
	"syscall"
)

// replaceable reports whether a new file can take the place of the file
// that fi describes: the process owns it, and it has no other hard link.
// It returns the file's group, which the new file must be given.
func replaceable(fi fs.FileInfo) (gid int, ok bool) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || st.Nlink != 1 || int(st.Uid) != os.Geteuid() {
		return 0, false
	}
	return int(st.Gid), true
}
