//go:build !unix

package library

import (
	"io"
	"os"
	"unsafe"
)

// mapOpen reads size bytes of f where memory mapping is not used.
func mapOpen(f *os.File, size int64, _ bool) (string, bool) {
	b := make([]byte, size)
	if _, err := io.ReadFull(f, b); err != nil {
		return "", false
	}
	return unsafe.String(&b[0], len(b)), true
}
