//go:build unix

package jsv

import (
	"os"
	"syscall"
)

// oNoFollow makes opening the log file fail on a symbolic link.
const oNoFollow = syscall.O_NOFOLLOW

// isPrivateFile tells whether the file belongs to the effective user of this
// process and has no second name. So the log is never written into a file
// another user prepared, and never through a hard link into another file of
// the same user.
func isPrivateFile(st os.FileInfo) bool {
	sys, ok := st.Sys().(*syscall.Stat_t)
	return ok && sys.Uid == uint32(os.Geteuid()) && sys.Nlink == 1
}
