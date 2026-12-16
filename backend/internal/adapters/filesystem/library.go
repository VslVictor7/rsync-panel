package filesystem

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"

	"homelab/rsync-panel/internal/domain"
)

type Library struct {
	Source, Destination *os.Root
	UID, GID            int
	DirMode             uint32
}

func (l Library) root(side string) *os.Root {
	if side == "source" {
		return l.Source
	}
	return l.Destination
}

func (l Library) CheckDirectory(side, name string) error {
	if !fs.ValidPath(name) {
		return fmt.Errorf("%w: caminho relativo inválido", domain.ErrInvalid)
	}
	if name == "." {
		return nil
	}
	prefix := "."
	for part := range strings.SplitSeq(name, "/") {
		if !domain.ValidName(part) {
			return fmt.Errorf("%w: componente inválido no caminho", domain.ErrInvalid)
		}
		prefix = path.Join(prefix, part)
		kind, err := l.Kind(side, prefix)
		if errors.Is(err, domain.ErrMissing) {
			return fmt.Errorf("%w: %s", domain.ErrMissing, prefix)
		}
		if err != nil {
			return err
		}
		if kind != "folder" {
			return fmt.Errorf("%w: %s não é uma pasta navegável", domain.ErrInvalid, prefix)
		}
	}
	return nil
}

func (l Library) CheckMutationParent(side, name string) error {
	return mutationError(l.CheckDirectory(side, name), name)
}

func (l Library) Kind(side, name string) (string, error) {
	info, err := l.root(side).Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return "", domain.ErrMissing
	}
	if err != nil {
		return "", err
	}
	return entryKind(info.Mode()), nil
}

func (l Library) Browse(side, dir string) ([]domain.Entry, error) {
	if err := l.CheckDirectory(side, dir); err != nil {
		return nil, err
	}
	items, err := fs.ReadDir(l.root(side).FS(), dir)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Entry, 0, len(items))
	for _, item := range items {
		if entry, visible := visibleEntry(side, dir, item); visible {
			out = append(out, entry)
		}
	}
	return out, nil
}

func visibleEntry(side, dir string, item fs.DirEntry) (domain.Entry, bool) {
	name := item.Name()
	if !domain.ValidName(name) || (side == "destination" && dir == "." && domain.ReservedDestination(name)) {
		return domain.Entry{}, false
	}
	kind := entryKind(item.Type())
	return domain.Entry{Name: name, Kind: kind}, kind != ""
}

func entryKind(mode fs.FileMode) string {
	switch {
	case mode.IsDir():
		return "folder"
	case mode.IsRegular():
		return "file"
	default:
		return ""
	}
}
