package application

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"homelab/rsync-panel/internal/domain"
)

var ErrSearchBusy = errors.New("já há uma busca em subpastas em andamento; tente novamente")

func checkLocation(side, dir string) error {
	switch side {
	case "source":
		return nil
	case "destination":
		return domain.CheckDestination(dir)
	default:
		return domain.ErrInvalid
	}
}

func (s *Service) Browse(side, dir string) ([]domain.Entry, error) {
	if err := checkLocation(side, dir); err != nil {
		return nil, err
	}
	return s.library.Browse(side, dir)
}

func (s *Service) Search(ctx context.Context, side, dir, query string) (domain.SearchResult, error) {
	const minQuery, maxQuery = 3, 120
	term := strings.TrimSpace(query)
	if count := utf8.RuneCountInString(term); count < minQuery || count > maxQuery ||
		!utf8.ValidString(term) || strings.ContainsFunc(term, unicode.IsControl) {
		return domain.SearchResult{}, fmt.Errorf("%w: informe de %d a %d caracteres para buscar", domain.ErrInvalid, minQuery, maxQuery)
	}
	if err := checkLocation(side, dir); err != nil {
		return domain.SearchResult{}, err
	}
	if !s.searchMu.TryLock() {
		return domain.SearchResult{}, ErrSearchBusy
	}
	defer s.searchMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return s.library.Search(ctx, side, dir, strings.ToLower(term), 50, 3000)
}

func (s *Service) CanCreateFolder(side string) bool {
	return side == "destination" || (side == "source" && !s.sourceReadOnly)
}

func (s *Service) CreateFolder(ctx context.Context, side, dir, name string) error {
	if err := checkLocation(side, dir); err != nil {
		return err
	}
	if !s.CanCreateFolder(side) {
		return fmt.Errorf("%w: a origem está em somente leitura", domain.ErrForbidden)
	}
	if !validNewName(name) {
		return fmt.Errorf("%w: informe apenas um nome de pasta válido", domain.ErrInvalid)
	}
	if !s.startMu.TryLock() {
		return fmt.Errorf("%w: há outra operação em andamento", domain.ErrConflict)
	}
	defer s.startMu.Unlock()
	if err := s.library.CheckMutationParent(side, dir); err != nil {
		return err
	}
	target := path.Join(dir, name)
	if err := checkLocation(side, target); err != nil {
		return err
	}
	if err := s.checkReservations(side, target); err != nil {
		return err
	}
	return s.library.CreateFolder(ctx, side, dir, name)
}

func (s *Service) Organize(ctx context.Context, dir, name, kind, newName string, remove bool) error {
	if !domain.ValidName(name) || (!remove && !validNewName(newName)) {
		return fmt.Errorf("%w: informe um nome válido dentro da pasta aberta", domain.ErrInvalid)
	}
	if !s.startMu.TryLock() {
		return fmt.Errorf("%w: há outra operação sendo preparada; tente novamente", domain.ErrConflict)
	}
	defer s.startMu.Unlock()
	if err := domain.CheckDestination(dir); err != nil {
		return err
	}
	if err := s.library.CheckMutationParent("destination", dir); err != nil {
		return err
	}
	paths := []string{path.Join(dir, name)}
	if !remove {
		paths = append(paths, path.Join(dir, newName))
	}
	for _, item := range paths {
		if err := domain.CheckDestination(item); err != nil {
			return err
		}
	}
	if err := s.checkReservations("destination", paths...); err != nil {
		return err
	}
	return s.library.Organize(ctx, dir, name, kind, newName, remove)
}

func validNewName(name string) bool {
	return domain.ValidName(name) && strings.TrimSpace(name) != "" && len(name) <= 255
}
