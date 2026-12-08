//go:build unix

package jsv

import (
	"os"
	"syscall"
)

// oNoFollow makes opening the log file fail on a symbolic link.
const oNoFollow = syscall.O_NOFOLLOW

// ownedByMe tells whether the file belongs to the effective user of this
// process, so the log is never written into a file another user prepared.
func ownedByMe(st os.FileInfo) bool {
	sys, ok := st.Sys().(*syscall.Stat_t)
	return ok && sys.Uid == uint32(os.Geteuid())
}
