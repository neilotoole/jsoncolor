//go:build !unix

package outfile

import "io/fs"

// replaceable reports whether a new file can take the place of the file
// that fi describes. Outside Unix, ownership and links aren't checked.
func replaceable(fs.FileInfo) (gid int, ok bool) { return -1, true }
