package application

import (
	"context"
	"sync"

	"homelab/rsync-panel/internal/domain"
)

type Library interface {
	CheckDirectory(side, path string) error
	CheckMutationParent(side, path string) error
	Kind(side, path string) (string, error)
	Browse(side, path string) ([]domain.Entry, error)
	Search(ctx context.Context, side, path, term string, resultLimit, entryLimit int) (domain.SearchResult, error)
	CreateFolder(ctx context.Context, side, path, name string) error
	Organize(ctx context.Context, path, name, kind, newName string, remove bool) error
}

type Copier interface {
	Copy(context.Context, domain.Task, func(int)) error
}

type JobStore interface {
	Recover(context.Context) ([]StoredJob, error)
	Enqueue(context.Context, StoredJob) error
	Save(context.Context, StoredJob) error
	Latest(context.Context) (*domain.Job, error)
	Recent(context.Context, int64) (JobHistory, error)
}

type Service struct {
	ctx            context.Context
	library        Library
	copier         Copier
	sourceReadOnly bool
	mu             sync.Mutex
	startMu        sync.Mutex
	searchMu       sync.Mutex
	store          JobStore
	active         []*StoredJob
	pending        []*StoredJob
	wake           chan struct{}
	wg             sync.WaitGroup
}

func New(ctx context.Context, library Library, copier Copier, sourceReadOnly bool, store JobStore) (*Service, error) {
	queued, err := store.Recover(ctx)
	if err != nil {
		return nil, err
	}
	s := &Service{ctx: ctx, library: library, copier: copier, sourceReadOnly: sourceReadOnly,
		store: store, wake: make(chan struct{}, 1)}
	for i := range queued {
		s.pending = append(s.pending, &queued[i])
	}
	s.wg.Go(s.runQueue)
	return s, nil
}

func (s *Service) Wait() { s.wg.Wait() }
