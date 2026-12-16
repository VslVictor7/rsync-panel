package transfer

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"strings"
	"syscall"

	"homelab/rsync-panel/internal/filesystem"
)

func (s *Service) CanCreateFolder(side string) bool {
	return side == "destination" || (side == "source" && !s.sourceReadOnly)
}

func (s *Service) CreateFolder(ctx context.Context, side, dir, name string) error {
	root, err := s.browseRoot(side, dir)
	if err != nil {
		return err
	}
	if !s.CanCreateFolder(side) {
		return fmt.Errorf("%w: a origem está em somente leitura", ErrForbidden)
	}
	if !validName(name) || strings.TrimSpace(name) == "" || len(name) > 255 {
		return fmt.Errorf("%w: informe apenas um nome de pasta válido", ErrInvalid)
	}
	if !s.startMu.TryLock() {
		return fmt.Errorf("%w: há outra operação em andamento", ErrConflict)
	}
	defer s.startMu.Unlock()
	if job := s.Current(); job != nil && job.State == "running" {
		return fmt.Errorf("%w: aguarde o fim da cópia para criar uma pasta", ErrConflict)
	}

	if err := validateDir(root, dir); err != nil {
		return folderError(err, dir)
	}
	target := path.Join(dir, name)
	if side == "destination" {
		if err := checkDestination(target); err != nil {
			return err
		}
	}
	anchor, err := root.Open(".")
	if err != nil {
		return folderError(err, dir)
	}
	defer anchor.Close()
	parent, err := openDirectory(ctx, anchor, dir)
	if err != nil {
		return folderError(err, dir)
	}
	defer parent.Close()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := mkdirAt(parent, name); err != nil {
		return folderError(err, target)
	}
	// Finish permissions even if the browser closes after mkdir.
	folder, err := openDirectory(context.WithoutCancel(ctx), parent, name)
	if err == nil {
		defer folder.Close()
		err = filesystem.SetDirectoryAttributes(folder, target, os.Geteuid(), os.Getegid(), s.dirMode)
	}
	if err != nil {
		slog.Error("pasta criada sem confirmar atributos", "side", side, "path", target, "error", err)
		return fmt.Errorf("%w: a pasta %s foi criada, mas não foi possível aplicar ou confirmar suas permissões", ErrFolderAttributes, target)
	}
	slog.Info("pasta criada", "side", side, "path", target)
	return nil
}

var ErrFolderAttributes = errors.New("permissões da nova pasta não confirmadas")

func folderError(err error, name string) error {
	switch {
	case errors.Is(err, fs.ErrExist):
		return fmt.Errorf("%w: já existe um item em %s", ErrConflict, name)
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("%w: %s", ErrMissing, name)
	case errors.Is(err, fs.ErrPermission), errors.Is(err, syscall.EROFS):
		return fmt.Errorf("%w: %s", ErrForbidden, name)
	default:
		return err
	}
}
