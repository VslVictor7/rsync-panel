package application

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"homelab/rsync-panel/internal/domain"
)

func (s *Service) prepare(req domain.Request) ([]domain.Task, error) {
	task := domain.Task{Source: req.Source, Destination: req.Destination}
	if err := s.library.CheckDirectory("source", req.Source); err != nil {
		return nil, err
	}
	if err := domain.CheckDestination(req.Destination); err != nil {
		return nil, err
	}
	if err := s.library.CheckDirectory("destination", req.Destination); err != nil {
		return nil, err
	}
	if req.Mode != "folders" && len(req.Folders) != 0 {
		return nil, fmt.Errorf("%w: folders só pode ser usado no modo folders", domain.ErrInvalid)
	}
	switch req.Mode {
	case "folder":
		if req.Source == "." || len(req.Files) != 0 || req.NewFolder != "" {
			return nil, fmt.Errorf("%w: escolha uma pasta de origem, não a raiz", domain.ErrInvalid)
		}
		task.Folder, task.CreateDir = true, true
		task.Destination = path.Join(req.Destination, path.Base(req.Source))
	case "folders":
		return s.prepareFolders(req)
	case "files":
		if len(req.Files) == 0 || len(req.Files) > 500 {
			return nil, fmt.Errorf("%w: selecione de 1 a 500 arquivos", domain.ErrInvalid)
		}
		task.Files = slices.Clone(req.Files)
		slices.Sort(task.Files)
		task.Files = slices.Compact(task.Files)
		for _, name := range task.Files {
			if !domain.ValidName(name) {
				return nil, fmt.Errorf("%w: nome de arquivo inválido", domain.ErrInvalid)
			}
			kind, err := s.library.Kind("source", path.Join(req.Source, name))
			if errors.Is(err, domain.ErrMissing) {
				return nil, fmt.Errorf("%w: %s", domain.ErrMissing, name)
			}
			if err != nil {
				return nil, err
			}
			if kind != "file" {
				return nil, fmt.Errorf("%w: %s não é um arquivo regular", domain.ErrInvalid, name)
			}
		}
		if req.NewFolder != "" {
			if !domain.ValidName(req.NewFolder) {
				return nil, fmt.Errorf("%w: informe apenas o nome da subpasta", domain.ErrInvalid)
			}
			task.CreateDir = true
			task.Destination = path.Join(req.Destination, req.NewFolder)
		}
	default:
		return nil, domain.ErrInvalid
	}
	tasks := []domain.Task{task}
	return tasks, s.checkConflicts(domain.DestinationPaths(tasks))
}

func (s *Service) prepareFolders(req domain.Request) ([]domain.Task, error) {
	if len(req.Folders) == 0 || len(req.Folders) > 500 || len(req.Files) != 0 || req.NewFolder != "" {
		return nil, fmt.Errorf("%w: selecione de 1 a 500 pastas da origem aberta", domain.ErrInvalid)
	}
	tasks := make([]domain.Task, 0, len(req.Folders))
	seen := make(map[string]bool, len(req.Folders))
	for _, name := range req.Folders {
		if !domain.ValidName(name) {
			return nil, fmt.Errorf("%w: informe apenas nomes de pastas da origem aberta", domain.ErrInvalid)
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		source := path.Join(req.Source, name)
		kind, err := s.library.Kind("source", source)
		if errors.Is(err, domain.ErrMissing) {
			return nil, fmt.Errorf("%w: %s", domain.ErrMissing, source)
		}
		if err != nil {
			return nil, err
		}
		if kind != "folder" {
			return nil, fmt.Errorf("%w: %s não é uma pasta navegável", domain.ErrInvalid, source)
		}
		tasks = append(tasks, domain.Task{Source: source, Destination: path.Join(req.Destination, name), Folder: true, CreateDir: true})
	}
	return tasks, s.checkConflicts(domain.DestinationPaths(tasks))
}

func (s *Service) checkConflicts(paths []string) error {
	var conflicts []string
	for _, name := range paths {
		if err := domain.CheckDestination(name); err != nil {
			return err
		}
		_, err := s.library.Kind("destination", name)
		switch {
		case err == nil:
			conflicts = append(conflicts, name)
		case !errors.Is(err, domain.ErrMissing):
			return err
		}
	}
	if len(conflicts) > 0 {
		return fmt.Errorf("%w: já existe no destino: %s", domain.ErrConflict, strings.Join(conflicts, ", "))
	}
	return nil
}
