package httpapi

import (
	"context"
	"net/http"

	"homelab/rsync-panel/internal/application"

	"github.com/danielgtaylor/huma/v2"
)

type Entry struct {
	Name string `json:"name"`
	Kind string `json:"kind" enum:"folder,file"`
}

type foldersInput struct {
	Side string `query:"side" required:"true" enum:"source,destination"`
	Path string `query:"path" default:"."`
}

type foldersOutput struct {
	Body struct {
		Entries         []Entry `json:"entries" nullable:"false"`
		CanCreateFolder bool    `json:"canCreateFolder" doc:"A criação de pastas está habilitada neste painel; o filesystem ainda verifica permissões."`
	}
}

type createFolderInput struct {
	Body struct {
		Side string `json:"side" enum:"source,destination"`
		Path string `json:"path" doc:"Pasta pai relativa à raiz do painel; . é a raiz."`
		Name string `json:"name" minLength:"1" maxLength:"255"`
	}
}

type createFolderOutput struct{ Body Entry }

type renameEntryInput struct {
	Body struct {
		Path    string `json:"path" doc:"Pasta do item relativa ao destino; . é a raiz."`
		Name    string `json:"name" minLength:"1" maxLength:"255"`
		Kind    string `json:"kind" enum:"file,folder"`
		NewName string `json:"newName" minLength:"1" maxLength:"255"`
	}
}

type deleteEntryInput struct {
	Path string `query:"path" default:"."`
	Name string `query:"name" required:"true" minLength:"1" maxLength:"255"`
	Kind string `query:"kind" required:"true" enum:"file,folder"`
}

type searchInput struct {
	Side string `query:"side" required:"true" enum:"source,destination"`
	Path string `query:"path" default:"."`
	Q    string `query:"q" required:"true" minLength:"3" maxLength:"120" doc:"Trecho do nome da pasta ou do arquivo."`
}

type SearchEntry struct {
	Entry
	Path string `json:"path" doc:"Caminho relativo à raiz do painel."`
}

type SearchResult struct {
	Entries   []SearchEntry `json:"entries" nullable:"false" maxItems:"50"`
	Truncated bool          `json:"truncated" doc:"A busca não pôde examinar todo o conteúdo."`
}

type searchOutput struct{ Body SearchResult }

func registerLibrary(api huma.API, service *application.Service) {
	huma.Register(api, huma.Operation{
		OperationID: "browse", Method: http.MethodGet, Path: "/api/folders",
		Summary: "Lista o conteúdo de uma pasta", Errors: []int{400, 404, 500},
	}, func(_ context.Context, in *foldersInput) (*foldersOutput, error) {
		entries, err := service.Browse(in.Side, in.Path)
		if err != nil {
			return nil, problem(err)
		}
		out := &foldersOutput{}
		out.Body.Entries = make([]Entry, 0, len(entries))
		for _, entry := range entries {
			out.Body.Entries = append(out.Body.Entries, Entry(entry))
		}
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
		return &createFolderOutput{Body: Entry{Name: in.Body.Name, Kind: "folder"}}, nil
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
		out := SearchResult{Entries: make([]SearchEntry, 0, len(result.Entries)), Truncated: result.Truncated}
		for _, entry := range result.Entries {
			out.Entries = append(out.Entries, SearchEntry{Entry: Entry(entry.Entry), Path: entry.Path})
		}
		return &searchOutput{Body: out}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "renameEntry", Method: http.MethodPatch, Path: "/api/destination/entries",
		Summary: "Renomeia um item do destino", DefaultStatus: http.StatusNoContent, MaxBodyBytes: 16384,
		Errors: []int{400, 403, 404, 409, 500},
	}, func(ctx context.Context, in *renameEntryInput) (*struct{}, error) {
		err := service.Organize(ctx, in.Body.Path, in.Body.Name, in.Body.Kind, in.Body.NewName, false)
		if err != nil {
			return nil, problem(err)
		}
		return nil, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "deleteEntry", Method: http.MethodDelete, Path: "/api/destination/entries",
		Summary: "Exclui um arquivo ou uma pasta vazia do destino", DefaultStatus: http.StatusNoContent,
		Errors: []int{400, 403, 404, 409, 500},
	}, func(ctx context.Context, in *deleteEntryInput) (*struct{}, error) {
		if err := service.Organize(ctx, in.Path, in.Name, in.Kind, "", true); err != nil {
			return nil, problem(err)
		}
		return nil, nil
	})
}
