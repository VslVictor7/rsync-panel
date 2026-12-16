package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"homelab/rsync-panel/internal/transfer"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
)

type foldersInput struct {
	Side string `query:"side" required:"true" enum:"source,destination"`
	Path string `query:"path" default:"."`
}

type foldersOutput struct {
	Body struct {
		Entries         []transfer.Entry `json:"entries" nullable:"false"`
		CanCreateFolder bool             `json:"canCreateFolder" doc:"A criação de pastas está habilitada neste painel; o filesystem ainda verifica permissões."`
	}
}

type createFolderInput struct {
	Body struct {
		Side string `json:"side" enum:"source,destination"`
		Path string `json:"path" doc:"Pasta pai relativa à raiz do painel; . é a raiz."`
		Name string `json:"name" minLength:"1" maxLength:"255"`
	}
}

type createFolderOutput struct{ Body transfer.Entry }

type searchInput struct {
	Side string `query:"side" required:"true" enum:"source,destination"`
	Path string `query:"path" default:"."`
	Q    string `query:"q" required:"true" minLength:"3" maxLength:"120" doc:"Trecho do nome da pasta ou do arquivo."`
}

type searchOutput struct{ Body transfer.SearchResult }

type copyInput struct{ Body transfer.Request }

type copyOutput struct{ Body transfer.Job }

type jobOutput struct {
	Body struct {
		Job *transfer.Job `json:"job,omitempty"`
	}
}

func Register(mux *http.ServeMux, service *transfer.Service) huma.API {
	api := humago.New(mux, huma.DefaultConfig("Painel rsync", "0.1.0"))
	api.UseMiddleware(logRequest)

	huma.Register(api, huma.Operation{
		OperationID: "browse", Method: http.MethodGet, Path: "/api/folders",
		Summary: "Lista o conteúdo de uma pasta", Errors: []int{400, 404, 500},
	}, func(_ context.Context, in *foldersInput) (*foldersOutput, error) {
		entries, err := service.Browse(in.Side, in.Path)
		if err != nil {
			return nil, problem(err)
		}
		out := &foldersOutput{}
		out.Body.Entries = entries
		out.Body.CanCreateFolder = service.CanCreateFolder(in.Side)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "createFolder", Method: http.MethodPost, Path: "/api/folders",
		Summary: "Cria uma subpasta", DefaultStatus: http.StatusCreated, MaxBodyBytes: 16384,
		Errors: []int{400, 403, 404, 409, 500},
	}, func(ctx context.Context, in *createFolderInput) (*createFolderOutput, error) {
		if err := service.CreateFolder(ctx, in.Body.Side, in.Body.Path, in.Body.Name); err != nil {
			return nil, problem(err)
		}
		return &createFolderOutput{Body: transfer.Entry{Name: in.Body.Name, Kind: "folder"}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "search", Method: http.MethodGet, Path: "/api/search",
		Summary: "Busca pastas e arquivos incluindo subpastas",
		Errors:  []int{400, 404, 429, 500},
	}, func(ctx context.Context, in *searchInput) (*searchOutput, error) {
		result, err := service.Search(ctx, in.Side, in.Path, in.Q)
		if err != nil {
			return nil, problem(err)
		}
		return &searchOutput{Body: result}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "startCopy", Method: http.MethodPost, Path: "/api/jobs",
		Summary: "Inicia uma cópia", DefaultStatus: http.StatusAccepted, MaxBodyBytes: 262144,
		Errors: []int{400, 404, 409, 500},
	}, func(_ context.Context, in *copyInput) (*copyOutput, error) {
		job, err := service.Start(in.Body)
		if err != nil {
			return nil, problem(err)
		}
		return &copyOutput{Body: job}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "currentJob", Method: http.MethodGet, Path: "/api/jobs/current",
		Summary: "Consulta a cópia atual ou a última concluída",
	}, func(_ context.Context, _ *struct{}) (*jobOutput, error) {
		out := &jobOutput{}
		out.Body.Job = service.Current()
		return out, nil
	})
	return api
}

func logRequest(ctx huma.Context, next func(huma.Context)) {
	start := time.Now()
	next(ctx)
	status := ctx.Status()
	level := slog.LevelInfo
	switch {
	case status >= 500:
		level = slog.LevelError
	case status >= 400:
		level = slog.LevelWarn
	case ctx.Operation().OperationID == "currentJob":
		level = slog.LevelDebug
	}
	slog.Log(ctx.Context(), level, "requisição HTTP", "method", ctx.Method(), "route", ctx.Operation().Path,
		"status", status, "duration_ms", time.Since(start).Milliseconds())
}

func problem(err error) error {
	switch {
	case errors.Is(err, transfer.ErrInvalid):
		return huma.Error400BadRequest(err.Error())
	case errors.Is(err, transfer.ErrMissing):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, transfer.ErrConflict):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, transfer.ErrForbidden):
		return huma.Error403Forbidden(err.Error())
	case errors.Is(err, transfer.ErrFolderAttributes):
		return huma.Error500InternalServerError(err.Error())
	case errors.Is(err, transfer.ErrSearchBusy):
		return huma.Error429TooManyRequests(err.Error())
	default:
		slog.Error("erro no sistema de arquivos", "error", err)
		return huma.Error500InternalServerError("não foi possível acessar o sistema de arquivos; consulte os logs do servidor")
	}
}
