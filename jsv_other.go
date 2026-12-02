//go:build !unix

package jsv

import "os"

// oNoFollow is not available on this platform.
const oNoFollow = 0

// ownedByMe cannot check the owner on this platform.
func ownedByMe(st os.FileInfo) bool {
	return true
}
