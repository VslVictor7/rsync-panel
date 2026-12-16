package filesystem

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"path"
	"strings"

	"homelab/rsync-panel/internal/domain"
)

func (l Library) Search(ctx context.Context, side, start, term string, resultLimit, entryLimit int) (domain.SearchResult, error) {
	const searchBatch = 64
	result := domain.SearchResult{Entries: []domain.SearchEntry{}}
	if err := l.CheckDirectory(side, start); err != nil {
		return result, err
	}
	if err := ctx.Err(); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			result.Truncated = true
			return result, nil
		}
		return result, err
	}

	anchor, err := l.root(side).Open(".")
	if err != nil {
		return result, err
	}
	defer anchor.Close()

	// ponytail: a FIFO scan stops at the read budget even if a later branch
	// contains a better match. Add an index only if narrowing the scope isn't enough.
	pending := []string{start}
	remaining := entryLimit
	scan := func(dir string) error {
		folder, err := openDirectory(ctx, anchor, dir)
		if err != nil {
			return err
		}
		defer folder.Close()
		for remaining > 0 && len(result.Entries) < resultLimit {
			if err := ctx.Err(); err != nil {
				return err
			}
			items, err := folder.ReadDir(min(searchBatch, remaining))
			remaining -= len(items)
			for _, item := range items {
				entry, visible := visibleEntry(side, dir, item)
				if !visible {
					continue
				}
				name := path.Join(dir, entry.Name)
				if entry.Kind == "folder" {
					pending = append(pending, name)
				}
				if strings.Contains(strings.ToLower(entry.Name), term) {
					result.Entries = append(result.Entries, domain.SearchEntry{Entry: entry, Path: name})
					if len(result.Entries) == resultLimit {
						break
					}
				}
			}
			if errors.Is(err, io.EOF) {
				return nil
			}
			if err != nil {
				return err
			}
		}
		return nil
	}
	for len(pending) > 0 {
		dir := pending[0]
		pending = pending[1:]
		err := scan(dir)
		if err := ctx.Err(); err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				result.Truncated = true
				break
			}
			return result, err
		}
		if err != nil {
			if dir == start {
				return result, err
			}
			// A queued directory can disappear, become a link, or deny access.
			if !errors.Is(err, domain.ErrMissing) && !errors.Is(err, fs.ErrPermission) && !errors.Is(err, domain.ErrInvalid) {
				return result, err
			}
			result.Truncated = true
		}
		if remaining == 0 || len(result.Entries) == resultLimit {
			result.Truncated = true
			break
		}
	}
	return result, nil
}
