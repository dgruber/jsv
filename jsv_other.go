//go:build !unix

package jsv

import "os"

// oNoFollow is not available on this platform.
const oNoFollow = 0

// isPrivateFile cannot check the owner and the links on this platform.
func isPrivateFile(st os.FileInfo) bool {
	return true
}
