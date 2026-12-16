package application

import (
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	"path"
	"slices"
	"time"

	"homelab/rsync-panel/internal/domain"
)

const activeLimit = 2
const queueLimit = 8

type StoredJob struct {
	Job     domain.Job
	Request domain.Request
	Tasks   []domain.Task
}

type JobHistory struct {
	Jobs []domain.Job
	Next int64
}

type ActiveJobs struct {
	Jobs      []domain.Job
	QueueFull bool
}

func timestamp() string { return time.Now().UTC().Format(time.RFC3339Nano) }

func (s *Service) Current(ctx context.Context) (*domain.Job, error) {
	job, err := s.store.Latest(ctx)
	if err != nil || job == nil {
		return job, err
	}
	for _, live := range s.Active().Jobs {
		if live.ID == job.ID {
			return &live, nil
		}
	}
	return job, nil
}

func (s *Service) Active() ActiveJobs {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := ActiveJobs{Jobs: make([]domain.Job, 0, len(s.active)+len(s.pending)), QueueFull: len(s.pending) >= queueLimit}
	for _, group := range [][]*StoredJob{s.active, s.pending} {
		for _, work := range group {
			out.Jobs = append(out.Jobs, work.Job)
		}
	}
	return out
}

func (s *Service) History(ctx context.Context, before int64) (JobHistory, error) {
	return s.store.Recent(ctx, before)
}

func (s *Service) Start(ctx context.Context, req domain.Request) (domain.Job, error) {
	// Serialize admission and destination changes, without blocking status reads on NFS.
	s.startMu.Lock()
	defer s.startMu.Unlock()
	if err := ctx.Err(); err != nil {
		return domain.Job{}, err
	}
	s.mu.Lock()
	full := len(s.pending) >= queueLimit
	s.mu.Unlock()
	if full {
		return domain.Job{}, fmt.Errorf("%w: fila de cópias cheia", domain.ErrConflict)
	}

	start := time.Now()
	tasks, err := s.prepare(req)
	if err != nil {
		return domain.Job{}, err
	}
	if err := s.checkReservations("destination", domain.DestinationPaths(tasks)...); err != nil {
		return domain.Job{}, err
	}
	validation := time.Since(start)
	if err := s.ctx.Err(); err != nil {
		return domain.Job{}, err
	}
	job := domain.Job{ID: rand.Text(), State: "queued", Destination: tasks[0].Destination,
		Source: req.Source, Files: tasks[0].Files, CreatedAt: timestamp()}
	if req.Mode == "folders" {
		job.Destination = req.Destination
		for _, task := range tasks {
			job.Folders = append(job.Folders, path.Base(task.Source))
		}
	}
	work := &StoredJob{Job: job, Request: req, Tasks: tasks}
	if err := s.store.Enqueue(ctx, *work); err != nil {
		return domain.Job{}, fmt.Errorf("registrar cópia: %w", err)
	}
	s.mu.Lock()
	s.pending = append(s.pending, work)
	s.mu.Unlock()
	slog.Info("cópia recebida", "job_id", job.ID, "mode", req.Mode, "source", req.Source,
		"destination", job.Destination, "validation_ms", validation.Milliseconds())
	s.wakeQueue()
	return job, nil
}

func (s *Service) wakeQueue() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Service) runQueue() {
	retry := time.NewTicker(5 * time.Second)
	defer retry.Stop()
	for s.ctx.Err() == nil {
		s.dispatch()
		select {
		case <-s.ctx.Done():
			return
		case <-s.wake:
		case <-retry.C:
		}
	}
}

func (s *Service) dispatch() {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Retry final writes without rerunning the copies.
	s.active = slices.DeleteFunc(s.active, func(work *StoredJob) bool {
		return work.Job.FinishedAt != "" && s.saveJob(*work) == nil
	})
	for len(s.active) < activeLimit && len(s.pending) > 0 && s.ctx.Err() == nil {
		work := s.pending[0]
		next := *work
		next.Job.State, next.Job.StartedAt = "running", timestamp()
		if err := s.saveJob(next); err != nil {
			return
		}
		work.Job = next.Job
		s.pending[0] = nil
		s.pending = s.pending[1:]
		s.active = append(s.active, work)
		s.wg.Go(func() { s.runJob(work) })
	}
}

func (s *Service) saveJob(work StoredJob) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := s.store.Save(ctx, work)
	if err != nil {
		slog.Error("não foi possível registrar estado da cópia", "job_id", work.Job.ID, "state", work.Job.State, "error", err)
	}
	return err
}

func (s *Service) runJob(work *StoredJob) {
	job := &work.Job
	logger := slog.With("job_id", job.ID)
	start := time.Now()
	logger.Info("cópia iniciada")
	err := s.copyJob(work, logger)
	s.mu.Lock()
	job.FinishedAt = timestamp()
	switch {
	case err == nil:
		job.State, job.Progress = "succeeded", 100
	case s.ctx.Err() != nil:
		job.State, job.Error = "interrupted", "O painel foi desligado durante a cópia; confira o destino."
	default:
		job.State, job.Error = "failed", err.Error()
	}
	state := job.State
	// Flush here too: the dispatcher may have exited during shutdown.
	if index := slices.Index(s.active, work); index >= 0 && s.saveJob(*work) == nil {
		s.active = slices.Delete(s.active, index, index+1)
	}
	s.mu.Unlock()
	if err != nil {
		logger.Error("cópia encerrada", "state", state, "duration_ms", time.Since(start).Milliseconds(), "error", err)
	} else {
		logger.Info("cópia concluída", "duration_ms", time.Since(start).Milliseconds())
	}
	s.wakeQueue()
}

func (s *Service) copyJob(work *StoredJob, logger *slog.Logger) error {
	job := &work.Job
	// A queued job may have outlived its original filesystem checks.
	tasks, err := s.prepare(work.Request)
	if err != nil {
		return err
	}
	for i, task := range tasks {
		if err := s.ctx.Err(); err != nil {
			return err
		}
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
			progress := job.Progress
			s.mu.Unlock()
			if time.Since(lastLog) >= 5*time.Second {
				lastLog = time.Now()
				taskLogger.Info("progresso da cópia", "progress", progress)
			}
		})
		if err != nil {
			return fmt.Errorf("%s: %w", task.Destination, err)
		}
		if len(job.Folders) > 0 {
			s.mu.Lock()
			job.CompletedFolders++
			job.Progress = 0
			checkpoint := *work
			s.mu.Unlock()
			taskLogger.Info("cópia da pasta concluída")
			if i < len(tasks)-1 {
				if err := s.saveJob(checkpoint); err != nil {
					return fmt.Errorf("registrar progresso do lote: %w", err)
				}
			}
		}
	}
	return nil
}

func (s *Service) checkReservations(side string, paths ...string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	// ponytail: linear scans over two active jobs and a short queue; index paths if limits grow.
	for _, group := range [][]*StoredJob{s.active, s.pending} {
		for _, work := range group {
			reserved := domain.DestinationPaths(work.Tasks)
			if side == "source" {
				reserved = nil
				for _, task := range work.Tasks {
					if task.Folder {
						reserved = append(reserved, task.Source)
					}
				}
			}
			for _, target := range paths {
				for _, copyPath := range reserved {
					if domain.PathsOverlap(target, copyPath) {
						return fmt.Errorf("%w: %s está reservado por uma cópia", domain.ErrConflict, target)
					}
				}
			}
		}
	}
	return nil
}
