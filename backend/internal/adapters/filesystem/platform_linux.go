package filesystem

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"strings"
	"syscall"

	"homelab/rsync-panel/internal/domain"
)

// Open each component from a pinned directory without following symlinks,
// even if another NFS client changed the tree since validation.
func openDirectory(ctx context.Context, anchor *os.File, name string) (*os.File, error) {
	const oPath = 0x200000 // Linux O_PATH is absent in syscall on some architectures.
	parent := int(anchor.Fd())
	parts := strings.Split(name, "/")
	for i, part := range parts {
		if err := ctx.Err(); err != nil {
			if i > 0 {
				syscall.Close(parent)
			}
			return nil, err
		}
		flags := syscall.O_DIRECTORY | syscall.O_NOFOLLOW | syscall.O_CLOEXEC
		if i < len(parts)-1 {
			flags |= oPath
		}
		fd, err := syscall.Openat(parent, part, flags, 0)
		if i > 0 {
			syscall.Close(parent)
		}
		if err != nil {
			switch {
			case errors.Is(err, syscall.ENOTDIR), errors.Is(err, syscall.ELOOP):
				err = domain.ErrInvalid
			case errors.Is(err, syscall.ENOENT):
				err = domain.ErrMissing
			}
			return nil, &os.PathError{Op: "openat", Path: name, Err: err}
		}
		parent = fd
	}
	return os.NewFile(uintptr(parent), path.Join(anchor.Name(), name)), nil
}

func mkdirAt(parent *os.File, name string) error {
	return syscall.Mkdirat(int(parent.Fd()), name, 0700)
}

func removeEntry(parent *os.File, fdPath, name string, directory bool) error {
	if directory {
		return syscall.Rmdir(fdPath + "/" + name)
	}
	return syscall.Unlinkat(int(parent.Fd()), name)
}

func replaceEmptyDirectory(parent *os.File, name, reservation string) error {
	fd := int(parent.Fd())
	return syscall.Renameat(fd, name, fd, reservation)
}

func fileAttributes(info fs.FileInfo) (uid, gid int, mode uint32) {
	stat := info.Sys().(*syscall.Stat_t)
	return int(stat.Uid), int(stat.Gid), uint32(stat.Mode) & 07777
}
