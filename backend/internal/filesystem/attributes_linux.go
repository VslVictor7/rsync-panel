package filesystem

import (
	"io/fs"
	"syscall"
)

func fileAttributes(info fs.FileInfo) (uid, gid int, mode uint32) {
	stat := info.Sys().(*syscall.Stat_t)
	return int(stat.Uid), int(stat.Gid), uint32(stat.Mode) & 07777
}
