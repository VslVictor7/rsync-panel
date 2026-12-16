package filesystem

import (
	"fmt"
	"io/fs"
	"os"
)

func SetDirectoryAttributes(dir *os.File, name string, uid, gid int, mode uint32) error {
	info, err := dir.Stat()
	if err != nil {
		return err
	}
	actualUID, actualGID, _ := fileAttributes(info)
	if actualUID != uid {
		return CheckAttributes(info, name, uid, gid, mode)
	}
	if actualGID != gid {
		if err := dir.Chown(-1, gid); err != nil {
			return fmt.Errorf("ajustar grupo de %s: %w", name, err)
		}
	}
	permissions := fs.FileMode(mode & 0777)
	if mode&04000 != 0 {
		permissions |= fs.ModeSetuid
	}
	if mode&02000 != 0 {
		permissions |= fs.ModeSetgid
	}
	if mode&01000 != 0 {
		permissions |= fs.ModeSticky
	}
	if err := dir.Chmod(permissions); err != nil {
		return fmt.Errorf("ajustar modo de %s: %w", name, err)
	}
	info, err = dir.Stat()
	if err != nil {
		return err
	}
	return CheckAttributes(info, name, uid, gid, mode)
}

func CheckAttributes(info fs.FileInfo, name string, uid, gid int, mode uint32) error {
	actualUID, actualGID, actualMode := fileAttributes(info)
	if actualUID != uid || actualGID != gid || actualMode != mode {
		return fmt.Errorf("atributos de %s: esperado %d:%d %04o, encontrado %d:%d %04o",
			name, uid, gid, mode, actualUID, actualGID, actualMode)
	}
	return nil
}
