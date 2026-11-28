//go:build !linux

package transfer

import (
	"context"
	"errors"
	"os"
)

// The server only runs on Linux; other platforms can still generate OpenAPI.
func openSearchDir(context.Context, *os.File, string) (*os.File, error) {
	return nil, errors.New("a busca requer Linux")
}
