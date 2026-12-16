//go:build !linux

package transfer

import (
	"context"
	"errors"
	"os"
)

// The server only runs on Linux; other platforms can still generate OpenAPI.
func openDirectory(context.Context, *os.File, string) (*os.File, error) {
	return nil, errors.New("o acesso a diretórios requer Linux")
}

func mkdirAt(*os.File, string) error { return errors.New("criar pastas requer Linux") }
