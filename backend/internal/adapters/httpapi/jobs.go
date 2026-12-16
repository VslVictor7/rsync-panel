package httpapi

import (
	"context"
	"net/http"

	"homelab/rsync-panel/internal/application"
	"homelab/rsync-panel/internal/domain"

	"github.com/danielgtaylor/huma/v2"
)

type Request struct {
	Mode        string   `json:"mode" enum:"folder,folders,files"`
	Source      string   `json:"source" doc:"Pasta relativa à origem; . é a raiz."`
	Folders     []string `json:"folders,omitempty" doc:"Nomes das pastas diretamente dentro da origem, no modo folders." maxItems:"500"`
	Files       []string `json:"files,omitempty" doc:"Nomes dos arquivos na pasta de origem, no modo files." maxItems:"500"`
	Destination string   `json:"destination" doc:"Pasta existente relativa ao destino; . é a raiz."`
	NewFolder   string   `json:"newFolder,omitempty" doc:"Subpasta opcional no modo files."`
}

type Job struct {
	ID               string   `json:"id"`
	State            string   `json:"state" enum:"queued,running,succeeded,failed,interrupted"`
	Progress         int      `json:"progress" minimum:"0" maximum:"100" doc:"Progresso da cópia ou da pasta atual em um lote."`
	Destination      string   `json:"destination"`
	Error            string   `json:"error,omitempty"`
	Folders          []string `json:"folders,omitempty" doc:"Pastas selecionadas, na ordem de cópia."`
	CompletedFolders int      `json:"completedFolders,omitempty" doc:"Quantidade de pastas concluídas no início da lista; omitida quando zero."`
	Source           string   `json:"source"`
	Files            []string `json:"files,omitempty"`
	CreatedAt        string   `json:"createdAt" format:"date-time"`
	StartedAt        string   `json:"startedAt,omitempty" format:"date-time"`
	FinishedAt       string   `json:"finishedAt,omitempty" format:"date-time"`
}

type ActiveJobs struct {
	Jobs      []Job `json:"jobs" nullable:"false"`
	QueueFull bool  `json:"queueFull"`
}

type JobHistory struct {
	Jobs []Job `json:"jobs" nullable:"false"`
	Next int64 `json:"next,omitempty"`
}

type copyInput struct{ Body Request }
type copyOutput struct{ Body Job }
type activeJobsOutput struct{ Body ActiveJobs }

type jobHistoryInput struct {
	Before int64 `query:"before" minimum:"0" doc:"Cursor retornado na página anterior."`
}
type jobHistoryOutput struct{ Body JobHistory }

type jobOutput struct {
	Body struct {
		Job *Job `json:"job,omitempty"`
	}
}

func registerJobs(api huma.API, service *application.Service) {
	huma.Register(api, huma.Operation{
		OperationID: "startCopy", Method: http.MethodPost, Path: "/api/jobs",
		Summary: "Aceita uma cópia na fila persistente", DefaultStatus: http.StatusAccepted, MaxBodyBytes: 262144,
		Errors: []int{400, 404, 409, 500},
	}, func(ctx context.Context, in *copyInput) (*copyOutput, error) {
		job, err := service.Start(ctx, domain.Request(in.Body))
		if err != nil {
			return nil, problem(err)
		}
		return &copyOutput{Body: Job(job)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "activeJobs", Method: http.MethodGet, Path: "/api/jobs/active",
		Summary: "Lista as cópias em andamento e na fila",
	}, func(_ context.Context, _ *struct{}) (*activeJobsOutput, error) {
		active := service.Active()
		return &activeJobsOutput{Body: ActiveJobs{Jobs: jobList(active.Jobs), QueueFull: active.QueueFull}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "jobHistory", Method: http.MethodGet, Path: "/api/jobs",
		Summary: "Consulta o histórico de cópias", Errors: []int{500},
	}, func(ctx context.Context, in *jobHistoryInput) (*jobHistoryOutput, error) {
		history, err := service.History(ctx, in.Before)
		if err != nil {
			return nil, problem(err)
		}
		return &jobHistoryOutput{Body: JobHistory{Jobs: jobList(history.Jobs), Next: history.Next}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "currentJob", Method: http.MethodGet, Path: "/api/jobs/current",
		Summary: "Consulta a última cópia solicitada", Errors: []int{500},
	}, func(ctx context.Context, _ *struct{}) (*jobOutput, error) {
		job, err := service.Current(ctx)
		if err != nil {
			return nil, problem(err)
		}
		out := &jobOutput{}
		out.Body.Job = (*Job)(job)
		return out, nil
	})
}

func jobList(jobs []domain.Job) []Job {
	out := make([]Job, 0, len(jobs))
	for _, job := range jobs {
		out = append(out, Job(job))
	}
	return out
}
