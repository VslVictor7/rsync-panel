//go:build !linux || !cgo

package filesystem

import (
	"os"
	"syscall"
)

func renameNoReplace(*os.File, string, string) error { return syscall.ENOSYS }
