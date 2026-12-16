//go:build !linux

package filesystem

import (
	"context"
	"errors"
	"io/fs"
	"os"
)

// The server only runs on Linux; other platforms can still generate OpenAPI.
func openDirectory(context.Context, *os.File, string) (*os.File, error) {
	return nil, errors.New("o acesso a diretórios requer Linux")
}

func mkdirAt(*os.File, string) error { return errors.New("criar pastas requer Linux") }

func removeEntry(*os.File, string, string, bool) error {
	return errors.New("excluir itens requer Linux")
}

func replaceEmptyDirectory(*os.File, string, string) error {
	return errors.New("renomear pastas requer Linux")
}

func fileAttributes(fs.FileInfo) (int, int, uint32) { panic("filesystem attributes require Linux") }
