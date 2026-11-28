package transfer

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const ScratchPrefix = ".rsync-panel-"

var (
	ErrInvalid  = errors.New("seleção inválida")
	ErrConflict = errors.New("conflito")
	ErrMissing  = errors.New("caminho não encontrado")
)

type Request struct {
	Mode        string   `json:"mode" enum:"folder,files"`
	Source      string   `json:"source" doc:"Pasta relativa à origem; . é a raiz."`
	Files       []string `json:"files,omitempty" doc:"Nomes dos arquivos na pasta de origem, no modo files." maxItems:"500"`
	Destination string   `json:"destination" doc:"Pasta existente relativa ao destino; . é a raiz."`
	NewFolder   string   `json:"newFolder,omitempty" doc:"Subpasta opcional no modo files."`
}

type Entry struct {
	Name string `json:"name"`
	Kind string `json:"kind" enum:"folder,file"`
}

type Job struct {
	ID          string `json:"id"`
	State       string `json:"state" enum:"running,succeeded,failed"`
	Progress    int    `json:"progress" minimum:"0" maximum:"100"`
	Destination string `json:"destination"`
	Error       string `json:"error,omitempty"`
}

type Task struct {
	Source, Destination string
	Files               []string
	Folder, CreateDir   bool
}

type Copier interface {
	Copy(context.Context, Task, func(int)) error
}

type Service struct {
	ctx                 context.Context
	source, destination *os.Root
	copier              Copier
	mu                  sync.Mutex
	searchMu            sync.Mutex
	job                 *Job
	wg                  sync.WaitGroup
}

func New(ctx context.Context, source, destination *os.Root, copier Copier) *Service {
	return &Service{ctx: ctx, source: source, destination: destination, copier: copier}
}

func (s *Service) Wait() { s.wg.Wait() }

func validName(name string) bool {
	return name != "." && name != ".." && utf8.ValidString(name) && fs.ValidPath(name) &&
		!strings.ContainsAny(name, `/\`) && !strings.ContainsFunc(name, unicode.IsControl) &&
		!strings.HasPrefix(name, ScratchPrefix)
}

// validateDir verifies all components without accepting symlinks, even within the export.
func validateDir(root *os.Root, name string) error {
	if !fs.ValidPath(name) {
		return fmt.Errorf("%w: caminho relativo inválido", ErrInvalid)
	}
	if name == "." {
		return nil
	}
	prefix := "."
	for part := range strings.SplitSeq(name, "/") {
		if !validName(part) {
			return fmt.Errorf("%w: componente inválido no caminho", ErrInvalid)
		}
		prefix = path.Join(prefix, part)
		info, err := root.Lstat(prefix)
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%w: %s", ErrMissing, prefix)
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("%w: %s não é uma pasta navegável", ErrInvalid, prefix)
		}
	}
	return nil
}

func reservedDestination(name string) bool {
	first, _, _ := strings.Cut(name, "/")
	return strings.EqualFold(first, "qbittorrent")
}

func checkDestination(name string) error {
	if reservedDestination(name) {
		return fmt.Errorf("%w: qbittorrent é reservado para o cliente de torrent", ErrInvalid)
	}
	return nil
}

func (s *Service) browseRoot(side, dir string) (*os.Root, error) {
	switch side {
	case "source":
		return s.source, nil
	case "destination":
		if err := checkDestination(dir); err != nil {
			return nil, err
		}
		return s.destination, nil
	default:
		return nil, ErrInvalid
	}
}

func browsableKind(side, dir string, item fs.DirEntry) string {
	if !validName(item.Name()) || (side == "destination" && dir == "." && reservedDestination(item.Name())) {
		return ""
	}
	switch {
	case item.IsDir():
		return "folder"
	case item.Type().IsRegular():
		return "file"
	default:
		return ""
	}
}

func (s *Service) Browse(side, dir string) ([]Entry, error) {
	root, err := s.browseRoot(side, dir)
	if err != nil {
		return nil, err
	}
	if err := validateDir(root, dir); err != nil {
		return nil, err
	}
	items, err := fs.ReadDir(root.FS(), dir)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(items))
	for _, item := range items {
		if kind := browsableKind(side, dir, item); kind != "" {
			out = append(out, Entry{item.Name(), kind})
		}
	}
	return out, nil
}

func (s *Service) Current() *Job {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.job == nil {
		return nil
	}
	job := *s.job
	return &job
}

func (s *Service) Start(req Request) (Job, error) {
	s.mu.Lock()
	busy := s.job != nil && s.job.State == "running"
	s.mu.Unlock()
	if busy {
		return Job{}, fmt.Errorf("%w: já há uma cópia em andamento", ErrConflict)
	}

	task, err := s.prepare(req)
	if err != nil {
		return Job{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.job != nil && s.job.State == "running" {
		return Job{}, fmt.Errorf("%w: já há uma cópia em andamento", ErrConflict)
	}
	job := Job{ID: rand.Text(), State: "running", Destination: task.Destination}
	current := job
	s.job = &current
	logger := slog.With("job_id", job.ID)
	logger.Info("cópia iniciada", "mode", req.Mode, "source", task.Source,
		"destination", task.Destination, "selected_files", len(task.Files))
	s.wg.Go(func() {
		start := time.Now()
		lastLog := time.Time{}
		err := s.copier.Copy(s.ctx, task, func(percent int) {
			s.mu.Lock()
			current.Progress = max(current.Progress, min(percent, 99))
			now := time.Now()
			logProgress := now.Sub(lastLog) >= 5*time.Second
			if logProgress {
				lastLog = now
			}
			progress := current.Progress
			s.mu.Unlock()
			if logProgress {
				logger.Info("progresso da cópia", "progress", progress)
			}
		})
		s.mu.Lock()
		defer s.mu.Unlock()
		if err != nil {
			current.State, current.Error = "failed", err.Error()
			logger.Error("cópia falhou", "duration_ms", time.Since(start).Milliseconds(), "error", err)
		} else {
			current.State, current.Progress = "succeeded", 100
			logger.Info("cópia concluída", "duration_ms", time.Since(start).Milliseconds())
		}
	})
	return job, nil
}

func (s *Service) prepare(req Request) (Task, error) {
	task := Task{Source: req.Source, Destination: req.Destination}
	if err := validateDir(s.source, req.Source); err != nil {
		return task, err
	}
	if err := checkDestination(req.Destination); err != nil {
		return task, err
	}
	if err := validateDir(s.destination, req.Destination); err != nil {
		return task, err
	}
	switch req.Mode {
	case "folder":
		if req.Source == "." || len(req.Files) != 0 || req.NewFolder != "" {
			return task, fmt.Errorf("%w: escolha uma pasta de origem, não a raiz", ErrInvalid)
		}
		task.Folder, task.CreateDir = true, true
		task.Destination = path.Join(req.Destination, path.Base(req.Source))
	case "files":
		if len(req.Files) == 0 || len(req.Files) > 500 {
			return task, fmt.Errorf("%w: selecione de 1 a 500 arquivos", ErrInvalid)
		}
		task.Files = slices.Clone(req.Files)
		slices.Sort(task.Files)
		task.Files = slices.Compact(task.Files)
		for _, name := range task.Files {
			if !validName(name) {
				return task, fmt.Errorf("%w: nome de arquivo inválido", ErrInvalid)
			}
			info, err := s.source.Lstat(path.Join(req.Source, name))
			if errors.Is(err, fs.ErrNotExist) {
				return task, fmt.Errorf("%w: %s", ErrMissing, name)
			}
			if err != nil {
				return task, err
			}
			if !info.Mode().IsRegular() {
				return task, fmt.Errorf("%w: %s não é um arquivo regular", ErrInvalid, name)
			}
		}
		if req.NewFolder != "" {
			if !validName(req.NewFolder) {
				return task, fmt.Errorf("%w: informe apenas o nome da subpasta", ErrInvalid)
			}
			task.CreateDir = true
			task.Destination = path.Join(req.Destination, req.NewFolder)
		}
	default:
		return task, ErrInvalid
	}

	var conflicts []string
	paths := []string{task.Destination}
	if !task.CreateDir {
		paths = nil
		for _, name := range task.Files {
			paths = append(paths, path.Join(task.Destination, name))
		}
	}
	for _, name := range paths {
		if err := checkDestination(name); err != nil {
			return task, err
		}
		_, err := s.destination.Lstat(name)
		switch {
		case err == nil:
			conflicts = append(conflicts, name)
		case !errors.Is(err, fs.ErrNotExist):
			return task, err
		}
	}
	if len(conflicts) > 0 {
		return task, fmt.Errorf("%w: já existe no destino: %s", ErrConflict, strings.Join(conflicts, ", "))
	}
	return task, nil
}
