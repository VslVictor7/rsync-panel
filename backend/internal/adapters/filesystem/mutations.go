package filesystem

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"strconv"
	"syscall"

	"homelab/rsync-panel/internal/domain"
)

func (l Library) openParent(ctx context.Context, side, dir string) (*os.File, error) {
	anchor, err := l.root(side).Open(".")
	if err != nil {
		return nil, mutationError(err, dir)
	}
	defer anchor.Close()
	parent, err := openDirectory(ctx, anchor, dir)
	if err != nil {
		return nil, mutationError(err, dir)
	}
	return parent, nil
}

func (l Library) CreateFolder(ctx context.Context, side, dir, name string) error {
	parent, err := l.openParent(ctx, side, dir)
	if err != nil {
		return err
	}
	defer parent.Close()
	if err := ctx.Err(); err != nil {
		return err
	}
	target := path.Join(dir, name)
	if err := mkdirAt(parent, name); err != nil {
		return mutationError(err, target)
	}
	// Finish permissions even if the browser closes after mkdir.
	folder, err := openDirectory(context.WithoutCancel(ctx), parent, name)
	if err == nil {
		defer folder.Close()
		err = SetDirectoryAttributes(folder, target, l.UID, l.GID, l.DirMode)
	}
	if err != nil {
		slog.Error("pasta criada sem confirmar atributos", "side", side, "path", target, "error", err)
		return fmt.Errorf("%w: a pasta %s foi criada, mas não foi possível aplicar ou confirmar suas permissões", domain.ErrFolderAttributes, target)
	}
	slog.Info("pasta criada", "side", side, "path", target)
	return nil
}

func (l Library) Organize(ctx context.Context, dir, name, kind, newName string, remove bool) error {
	parent, err := l.openParent(ctx, "destination", dir)
	if err != nil {
		return err
	}
	defer parent.Close()
	target := path.Join(dir, name)
	// Open a Root from the pinned directory, not a path the browser can redirect.
	fdPath := "/proc/self/fd/" + strconv.FormatUint(uint64(parent.Fd()), 10)
	at, err := os.OpenRoot(fdPath)
	if err != nil {
		return mutationError(err, dir)
	}
	defer at.Close()
	info, err := at.Lstat(name)
	if err != nil {
		return mutationError(err, target)
	}
	if found := entryKind(info.Mode()); found == "" || found != kind {
		return fmt.Errorf("%w: o item não é do tipo selecionado", domain.ErrInvalid)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if remove {
		if err := removeEntry(parent, fdPath, name, info.IsDir()); err != nil {
			if errors.Is(err, syscall.ENOTEMPTY) || (info.IsDir() && errors.Is(err, fs.ErrExist)) {
				return fmt.Errorf("%w: só é possível excluir pastas vazias", domain.ErrConflict)
			}
			return mutationError(err, target)
		}
		slog.Info("item excluído", "path", target, "kind", kind)
		return nil
	}
	if name == newName {
		return nil
	}
	err = renameNoReplace(parent, name, newName)
	if errors.Is(err, syscall.ENOSYS) || errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.EOPNOTSUPP) {
		err = renameOnNFS(at, parent, fdPath, info, name, newName)
	}
	if err != nil {
		return mutationError(err, path.Join(dir, newName))
	}
	slog.Info("item renomeado", "path", target, "new_path", path.Join(dir, newName), "kind", kind)
	return nil
}

// NFS may not implement RENAME_NOREPLACE. Reserve the new name before making
// changes; a client concurrently creating that name cannot be overwritten.
func renameOnNFS(root *os.Root, parent *os.File, fdPath string, info fs.FileInfo, name, newName string) error {
	if !info.IsDir() {
		if err := root.Link(name, newName); err != nil {
			return err
		}
		old, oldErr := root.Lstat(name)
		linked, linkErr := root.Lstat(newName)
		if oldErr != nil || linkErr != nil || !os.SameFile(info, old) || !os.SameFile(info, linked) {
			return fmt.Errorf("%w: não foi possível confirmar o novo nome; confira os dois caminhos", domain.ErrConflict)
		}
		if err := removeEntry(parent, fdPath, name, false); err != nil {
			slog.Warn("novo nome criado, mas o anterior não pôde ser removido", "name", name, "new_name", newName, "error", err)
			return fmt.Errorf("%w: o novo nome foi criado, mas o anterior permanece", domain.ErrConflict)
		}
		return nil
	}

	if err := root.Mkdir(newName, 0700); err != nil {
		return err
	}
	placeholder, err := root.Open(newName)
	if err != nil {
		return err
	}
	defer placeholder.Close()
	reserved, err := placeholder.Stat()
	if err != nil {
		return err
	}
	old, oldErr := root.Lstat(name)
	current, currentErr := root.Lstat(newName)
	if currentErr != nil || !os.SameFile(reserved, current) {
		return fmt.Errorf("%w: o destino mudou enquanto a pasta era renomeada", domain.ErrConflict)
	}
	if oldErr != nil || !os.SameFile(info, old) {
		err = fmt.Errorf("%w: a pasta mudou enquanto era renomeada", domain.ErrConflict)
	} else {
		// Root.Rename refuses even an empty target directory. POSIX rename
		// can replace the empty directory we just reserved, without a remove gap.
		err = replaceEmptyDirectory(parent, name, newName)
	}
	if err != nil {
		if current, statErr := root.Lstat(newName); statErr == nil && os.SameFile(reserved, current) {
			if cleanup := removeEntry(parent, fdPath, newName, true); cleanup != nil {
				slog.Warn("não foi possível remover a pasta vazia de reserva", "name", newName, "error", cleanup)
			}
		}
		if errors.Is(err, syscall.ENOTEMPTY) || errors.Is(err, syscall.EXDEV) {
			return fmt.Errorf("%w: o filesystem recusou renomear a pasta sem sobrescrever", domain.ErrConflict)
		}
	}
	return err
}

func mutationError(err error, name string) error {
	switch {
	case errors.Is(err, fs.ErrExist):
		return fmt.Errorf("%w: já existe um item em %s", domain.ErrConflict, name)
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("%w: %s", domain.ErrMissing, name)
	case errors.Is(err, fs.ErrPermission), errors.Is(err, syscall.EROFS):
		return fmt.Errorf("%w: %s", domain.ErrForbidden, name)
	default:
		return err
	}
}
