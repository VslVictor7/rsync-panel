package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"homelab/rsync-panel/internal/application"
	"homelab/rsync-panel/internal/domain"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
)

func Register(mux *http.ServeMux, service *application.Service) huma.API {
	api := humago.New(mux, huma.DefaultConfig("Painel rsync", "0.1.0"))
	api.UseMiddleware(logRequest)
	registerLibrary(api, service)
	registerJobs(api, service)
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
	case ctx.Operation().OperationID == "currentJob", ctx.Operation().OperationID == "activeJobs":
		level = slog.LevelDebug
	}
	slog.Log(ctx.Context(), level, "requisição HTTP", "method", ctx.Method(), "route", ctx.Operation().Path,
		"status", status, "duration_ms", time.Since(start).Milliseconds())
}

func problem(err error) error {
	switch {
	case errors.Is(err, domain.ErrInvalid):
		return huma.Error400BadRequest(err.Error())
	case errors.Is(err, domain.ErrMissing):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, domain.ErrConflict):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, domain.ErrForbidden):
		return huma.Error403Forbidden(err.Error())
	case errors.Is(err, domain.ErrFolderAttributes):
		return huma.Error500InternalServerError(err.Error())
	case errors.Is(err, application.ErrSearchBusy):
		return huma.Error429TooManyRequests(err.Error())
	default:
		slog.Error("erro no sistema de arquivos", "error", err)
		return huma.Error500InternalServerError("não foi possível acessar o sistema de arquivos; consulte os logs do servidor")
	}
}
