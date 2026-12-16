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
	ErrInvalid   = errors.New("seleção inválida")
	ErrConflict  = errors.New("conflito")
	ErrMissing   = errors.New("caminho não encontrado")
	ErrForbidden = errors.New("sem permissão de escrita")
)

type Request struct {
	Mode        string   `json:"mode" enum:"folder,folders,files"`
	Source      string   `json:"source" doc:"Pasta relativa à origem; . é a raiz."`
	Folders     []string `json:"folders,omitempty" doc:"Nomes das pastas diretamente dentro da origem, no modo folders." maxItems:"500"`
	Files       []string `json:"files,omitempty" doc:"Nomes dos arquivos na pasta de origem, no modo files." maxItems:"500"`
	Destination string   `json:"destination" doc:"Pasta existente relativa ao destino; . é a raiz."`
	NewFolder   string   `json:"newFolder,omitempty" doc:"Subpasta opcional no modo files."`
}

type Entry struct {
	Name string `json:"name"`
	Kind string `json:"kind" enum:"folder,file"`
}

type Job struct {
	ID               string   `json:"id"`
	State            string   `json:"state" enum:"running,succeeded,failed"`
	Progress         int      `json:"progress" minimum:"0" maximum:"100" doc:"Progresso da cópia ou da pasta atual em um lote."`
	Destination      string   `json:"destination"`
	Error            string   `json:"error,omitempty"`
	Folders          []string `json:"folders,omitempty" doc:"Pastas selecionadas, na ordem de cópia."`
	CompletedFolders int      `json:"completedFolders,omitempty" doc:"Quantidade de pastas concluídas no início da lista; omitida quando zero."`
}

type Task struct {
	Source, Destination string
	JobID               string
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
	dirMode             uint32
	sourceReadOnly      bool
	mu                  sync.Mutex
	startMu             sync.Mutex
	searchMu            sync.Mutex
	job                 *Job
	wg                  sync.WaitGroup
}

func New(ctx context.Context, source, destination *os.Root, copier Copier, dirMode uint32, sourceReadOnly bool) *Service {
	return &Service{ctx: ctx, source: source, destination: destination, copier: copier, dirMode: dirMode, sourceReadOnly: sourceReadOnly}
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
	// Keep preflight checks serialized without blocking status polling on NFS.
	if !s.startMu.TryLock() {
		return Job{}, fmt.Errorf("%w: já há uma cópia sendo preparada", ErrConflict)
	}
	defer s.startMu.Unlock()

	s.mu.Lock()
	busy := s.job != nil && s.job.State == "running"
	s.mu.Unlock()
	if busy {
		return Job{}, fmt.Errorf("%w: já há uma cópia em andamento", ErrConflict)
	}

	preparation := time.Now()
	tasks, err := s.prepare(req)
	preparationDuration := time.Since(preparation)
	if err != nil {
		return Job{}, err
	}

	job := Job{ID: rand.Text(), State: "running", Destination: tasks[0].Destination}
	if req.Mode == "folders" {
		job.Destination = req.Destination
		job.Folders = make([]string, 0, len(tasks))
		for _, task := range tasks {
			job.Folders = append(job.Folders, path.Base(task.Source))
		}
	}
	current := job
	s.mu.Lock()
	s.job = &current
	s.mu.Unlock()
	logger := slog.With("job_id", job.ID)
	logger.Info("cópia iniciada", "mode", req.Mode, "source", req.Source,
		"destination", job.Destination, "selected_files", len(tasks[0].Files), "selected_folders", len(job.Folders),
		"validation_ms", preparationDuration.Milliseconds())
	s.wg.Go(func() { s.runJob(&current, tasks, logger) })
	return job, nil
}

func (s *Service) runJob(job *Job, tasks []Task, logger *slog.Logger) {
	start := time.Now()
	for i, task := range tasks {
		task.JobID = job.ID
		taskLogger := logger
		if len(job.Folders) > 0 {
			taskLogger = logger.With("folder", job.Folders[i], "position", i+1, "total", len(tasks))
			taskLogger.Info("cópia da pasta iniciada")
		}
		lastLog := time.Time{}
		err := s.copier.Copy(s.ctx, task, func(percent int) {
			s.mu.Lock()
			job.Progress = max(job.Progress, min(percent, 99))
			now := time.Now()
			logProgress := now.Sub(lastLog) >= 5*time.Second
			if logProgress {
				lastLog = now
			}
			progress := job.Progress
			s.mu.Unlock()
			if logProgress {
				taskLogger.Info("progresso da cópia", "progress", progress)
			}
		})
		s.mu.Lock()
		if err != nil {
			job.State, job.Error = "failed", err.Error()
			s.mu.Unlock()
			taskLogger.Error("cópia falhou", "duration_ms", time.Since(start).Milliseconds(), "error", err)
			return
		}
		if len(job.Folders) > 0 {
			job.CompletedFolders++
		}
		job.Progress = 0
		if i == len(tasks)-1 {
			job.State, job.Progress = "succeeded", 100
		}
		s.mu.Unlock()
		if len(job.Folders) > 0 {
			taskLogger.Info("cópia da pasta concluída")
		}
	}
	logger.Info("cópia concluída", "duration_ms", time.Since(start).Milliseconds())
}

func (s *Service) prepare(req Request) ([]Task, error) {
	task := Task{Source: req.Source, Destination: req.Destination}
	if err := validateDir(s.source, req.Source); err != nil {
		return nil, err
	}
	if err := checkDestination(req.Destination); err != nil {
		return nil, err
	}
	if err := validateDir(s.destination, req.Destination); err != nil {
		return nil, err
	}
	if req.Mode != "folders" && len(req.Folders) != 0 {
		return nil, fmt.Errorf("%w: folders só pode ser usado no modo folders", ErrInvalid)
	}
	switch req.Mode {
	case "folder":
		if req.Source == "." || len(req.Files) != 0 || req.NewFolder != "" {
			return nil, fmt.Errorf("%w: escolha uma pasta de origem, não a raiz", ErrInvalid)
		}
		task.Folder, task.CreateDir = true, true
		task.Destination = path.Join(req.Destination, path.Base(req.Source))
	case "folders":
		return s.prepareFolders(req)
	case "files":
		if len(req.Files) == 0 || len(req.Files) > 500 {
			return nil, fmt.Errorf("%w: selecione de 1 a 500 arquivos", ErrInvalid)
		}
		task.Files = slices.Clone(req.Files)
		slices.Sort(task.Files)
		task.Files = slices.Compact(task.Files)
		for _, name := range task.Files {
			if !validName(name) {
				return nil, fmt.Errorf("%w: nome de arquivo inválido", ErrInvalid)
			}
			info, err := s.source.Lstat(path.Join(req.Source, name))
			if errors.Is(err, fs.ErrNotExist) {
				return nil, fmt.Errorf("%w: %s", ErrMissing, name)
			}
			if err != nil {
				return nil, err
			}
			if !info.Mode().IsRegular() {
				return nil, fmt.Errorf("%w: %s não é um arquivo regular", ErrInvalid, name)
			}
		}
		if req.NewFolder != "" {
			if !validName(req.NewFolder) {
				return nil, fmt.Errorf("%w: informe apenas o nome da subpasta", ErrInvalid)
			}
			task.CreateDir = true
			task.Destination = path.Join(req.Destination, req.NewFolder)
		}
	default:
		return nil, ErrInvalid
	}

	paths := []string{task.Destination}
	if !task.CreateDir {
		paths = nil
		for _, name := range task.Files {
			paths = append(paths, path.Join(task.Destination, name))
		}
	}
	return []Task{task}, s.checkConflicts(paths)
}

func (s *Service) prepareFolders(req Request) ([]Task, error) {
	if len(req.Folders) == 0 || len(req.Folders) > 500 || len(req.Files) != 0 || req.NewFolder != "" {
		return nil, fmt.Errorf("%w: selecione de 1 a 500 pastas da origem aberta", ErrInvalid)
	}
	tasks := make([]Task, 0, len(req.Folders))
	paths := make([]string, 0, len(req.Folders))
	seen := make(map[string]bool, len(req.Folders))
	for _, name := range req.Folders {
		if !validName(name) {
			return nil, fmt.Errorf("%w: informe apenas nomes de pastas da origem aberta", ErrInvalid)
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		source := path.Join(req.Source, name)
		info, err := s.source.Lstat(source)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s", ErrMissing, source)
		}
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("%w: %s não é uma pasta navegável", ErrInvalid, source)
		}
		destination := path.Join(req.Destination, name)
		tasks = append(tasks, Task{Source: source, Destination: destination, Folder: true, CreateDir: true})
		paths = append(paths, destination)
	}
	return tasks, s.checkConflicts(paths)
}

func (s *Service) checkConflicts(paths []string) error {
	var conflicts []string
	for _, name := range paths {
		if err := checkDestination(name); err != nil {
			return err
		}
		_, err := s.destination.Lstat(name)
		switch {
		case err == nil:
			conflicts = append(conflicts, name)
		case !errors.Is(err, fs.ErrNotExist):
			return err
		}
	}
	if len(conflicts) > 0 {
		return fmt.Errorf("%w: já existe no destino: %s", ErrConflict, strings.Join(conflicts, ", "))
	}
	return nil
}
