package domain

import "errors"

var (
	ErrInvalid          = errors.New("seleção inválida")
	ErrConflict         = errors.New("conflito")
	ErrMissing          = errors.New("caminho não encontrado")
	ErrForbidden        = errors.New("sem permissão de escrita")
	ErrFolderAttributes = errors.New("permissões da nova pasta não confirmadas")
)

// Request, Job and Task also appear in existing SQLite snapshots.
type Request struct {
	Mode        string   `json:"mode"`
	Source      string   `json:"source"`
	Folders     []string `json:"folders,omitempty"`
	Files       []string `json:"files,omitempty"`
	Destination string   `json:"destination"`
	NewFolder   string   `json:"newFolder,omitempty"`
}

type Job struct {
	ID               string   `json:"id"`
	State            string   `json:"state"`
	Progress         int      `json:"progress"`
	Destination      string   `json:"destination"`
	Error            string   `json:"error,omitempty"`
	Folders          []string `json:"folders,omitempty"`
	CompletedFolders int      `json:"completedFolders,omitempty"`
	Source           string   `json:"source"`
	Files            []string `json:"files,omitempty"`
	CreatedAt        string   `json:"createdAt"`
	StartedAt        string   `json:"startedAt,omitempty"`
	FinishedAt       string   `json:"finishedAt,omitempty"`
}

type Task struct {
	Source, Destination string
	JobID               string
	Files               []string
	Folder, CreateDir   bool
}

type Entry struct {
	Name string
	Kind string
}

type SearchEntry struct {
	Entry
	Path string
}

type SearchResult struct {
	Entries   []SearchEntry
	Truncated bool
}
