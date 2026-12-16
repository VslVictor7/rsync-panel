//go:build !linux

package sqlite

import (
	"errors"
	"os"
)

func lockDirectory(string) (*os.File, error) {
	return nil, errors.New("o histórico requer Linux")
}
