package sqlite

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"homelab/rsync-panel/internal/adapters/sqlite/internal/db"
	"homelab/rsync-panel/internal/application"
	"homelab/rsync-panel/internal/domain"
)

//go:embed schema.sql
var schema string

type Store struct {
	conn *sql.DB
	lock *os.File
	q    *db.Queries
}

func Open(ctx context.Context, directory string) (*Store, error) {
	directory, err := filepath.Abs(directory)
	if err != nil {
		return nil, err
	}
	lock, err := lockDirectory(directory)
	if err != nil {
		return nil, err
	}
	dsn := url.URL{Scheme: "file", Path: filepath.Join(directory, "transfers.db"),
		RawQuery: "_busy_timeout=5000&_journal_mode=WAL&_synchronous=FULL"}
	conn, err := sql.Open("sqlite3", dsn.String())
	if err != nil {
		lock.Close()
		return nil, err
	}
	conn.SetMaxOpenConns(1)
	store := &Store{conn: conn, lock: lock, q: db.New(conn)}
	if _, err := conn.ExecContext(ctx, schema); err != nil {
		store.Close()
		return nil, err
	}
	return store, nil
}

func (s *Store) Close() error {
	return errors.Join(s.conn.Close(), s.lock.Close())
}

func (s *Store) Enqueue(ctx context.Context, job application.StoredJob) error {
	snapshot, err := json.Marshal(job)
	if err != nil {
		return err
	}
	return s.q.InsertJob(ctx, db.InsertJobParams{ID: job.Job.ID, Snapshot: snapshot})
}

func (s *Store) Save(ctx context.Context, job application.StoredJob) error {
	snapshot, err := json.Marshal(job)
	if err != nil {
		return err
	}
	return s.q.UpdateJob(ctx, db.UpdateJobParams{
		ID: job.Job.ID, State: job.Job.State, Snapshot: snapshot, FinishedAt: job.Job.FinishedAt,
	})
}

func (s *Store) Recover(ctx context.Context) ([]application.StoredJob, error) {
	if err := s.q.InterruptRunningJobs(ctx, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return nil, err
	}
	rows, err := s.q.QueuedJobs(ctx)
	if err != nil {
		return nil, err
	}
	jobs := make([]application.StoredJob, 0, len(rows))
	for _, row := range rows {
		job, err := decode(row)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, nil
}

func (s *Store) Latest(ctx context.Context) (*domain.Job, error) {
	row, err := s.q.LatestJob(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	job, err := decode(row)
	return &job.Job, err
}

func (s *Store) Recent(ctx context.Context, before int64) (application.JobHistory, error) {
	out := application.JobHistory{Jobs: []domain.Job{}}
	if before == 0 {
		before = math.MaxInt64
	}
	rows, err := s.q.RecentJobs(ctx, before)
	if err != nil {
		return out, err
	}
	for i, row := range rows {
		if i == 20 {
			out.Next = row.Seq
			break
		}
		job, err := decode(row)
		if err != nil {
			return out, err
		}
		out.Jobs = append(out.Jobs, job.Job)
	}
	return out, nil
}

func decode(row db.Job) (application.StoredJob, error) {
	var job application.StoredJob
	err := json.Unmarshal(row.Snapshot, &job)
	if row.State == "interrupted" && job.Job.State != "interrupted" {
		job.Job.Error = "O painel foi reiniciado durante a cópia; confira o destino antes de tentar novamente."
	}
	job.Job.State, job.Job.FinishedAt = row.State, row.FinishedAt
	return job, err
}
