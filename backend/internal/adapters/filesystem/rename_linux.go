//go:build cgo

package filesystem

/*
#define _GNU_SOURCE
#include <errno.h>
#include <stdlib.h>
#include <sys/syscall.h>
#include <unistd.h>

static int rename_no_replace(int parent, const char *oldname, const char *newname) {
	// RENAME_NOREPLACE, using SYS_renameat2 on both musl and glibc.
	return syscall(SYS_renameat2, parent, oldname, parent, newname, 1U) == 0 ? 0 : errno;
}
*/
import "C"

import (
	"os"
	"syscall"
	"unsafe"
)

func renameNoReplace(parent *os.File, name, newName string) error {
	from, to := C.CString(name), C.CString(newName)
	defer C.free(unsafe.Pointer(from))
	defer C.free(unsafe.Pointer(to))
	if errno := C.rename_no_replace(C.int(parent.Fd()), from, to); errno != 0 {
		return syscall.Errno(errno)
	}
	return nil
}
