package sqlite

import (
	"fmt"
	"os"
	"syscall"

	_ "github.com/mattn/go-sqlite3"
)

func lockDirectory(path string) (*os.File, error) {
	dir, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		dir.Close()
		return nil, fmt.Errorf("obter acesso exclusivo ao diretório de histórico: %w", err)
	}
	return dir, nil
}
