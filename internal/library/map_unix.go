//go:build unix

package library

import (
	"os"
	"syscall"
	"unsafe"
)

// mapOpen maps size bytes of f read-only. The mapping lives as long as the process.
func mapOpen(f *os.File, size int64, populate bool) (string, bool) {
	flags := syscall.MAP_SHARED
	if populate {
		flags |= populateFlag
	}
	b, err := syscall.Mmap(int(f.Fd()), 0, int(size), syscall.PROT_READ, flags)
	if err != nil {
		return "", false
	}
	return unsafe.String(&b[0], len(b)), true
}
