package transfer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	searchMinQuery = 3
	searchMaxQuery = 120
	searchResults  = 50
	searchEntries  = 3000
	searchBatch    = 64
	searchTimeout  = 3 * time.Second
)

var ErrSearchBusy = errors.New("já há uma busca em subpastas em andamento; tente novamente")

type SearchEntry struct {
	Entry
	Path string `json:"path" doc:"Caminho relativo à raiz do painel."`
}

type SearchResult struct {
	Entries   []SearchEntry `json:"entries" nullable:"false" maxItems:"50"`
	Truncated bool          `json:"truncated" doc:"A busca não pôde examinar todo o conteúdo."`
}

func (s *Service) Search(ctx context.Context, side, start, query string) (SearchResult, error) {
	result := SearchResult{Entries: []SearchEntry{}}
	term := strings.TrimSpace(query)
	if count := utf8.RuneCountInString(term); count < searchMinQuery || count > searchMaxQuery ||
		!utf8.ValidString(term) || strings.ContainsFunc(term, unicode.IsControl) {
		return result, fmt.Errorf("%w: informe de %d a %d caracteres para buscar", ErrInvalid, searchMinQuery, searchMaxQuery)
	}
	root, err := s.browseRoot(side, start)
	if err != nil {
		return result, err
	}
	if !s.searchMu.TryLock() {
		return result, ErrSearchBusy
	}
	defer s.searchMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, searchTimeout)
	defer cancel()
	if err := validateDir(root, start); err != nil {
		return result, err
	}
	if err := ctx.Err(); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			result.Truncated = true
			return result, nil
		}
		return result, err
	}

	anchor, err := root.Open(".")
	if err != nil {
		return result, err
	}
	defer anchor.Close()

	// ponytail: a FIFO scan stops at the read budget even if a later branch
	// contains a better match. Add an index only if narrowing the scope isn't enough.
	term = strings.ToLower(term)
	pending := []string{start}
	remaining := searchEntries
	scan := func(dir string) error {
		folder, err := openSearchDir(ctx, anchor, dir)
		if err != nil {
			return err
		}
		defer folder.Close()
		for remaining > 0 && len(result.Entries) < searchResults {
			if err := ctx.Err(); err != nil {
				return err
			}
			items, err := folder.ReadDir(min(searchBatch, remaining))
			remaining -= len(items)
			for _, item := range items {
				kind := browsableKind(side, dir, item)
				if kind == "" {
					continue
				}
				name := path.Join(dir, item.Name())
				if kind == "folder" {
					pending = append(pending, name)
				}
				if strings.Contains(strings.ToLower(item.Name()), term) {
					result.Entries = append(result.Entries, SearchEntry{Entry{item.Name(), kind}, name})
					if len(result.Entries) == searchResults {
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
			if !errors.Is(err, ErrMissing) && !errors.Is(err, fs.ErrPermission) && !errors.Is(err, ErrInvalid) {
				return result, err
			}
			result.Truncated = true
		}
		if remaining == 0 || len(result.Entries) == searchResults {
			result.Truncated = true
			break
		}
	}
	return result, nil
}
