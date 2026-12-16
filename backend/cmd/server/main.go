package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"homelab/rsync-panel/internal/adapters/filesystem"
	"homelab/rsync-panel/internal/adapters/httpapi"
	"homelab/rsync-panel/internal/adapters/rsync"
	"homelab/rsync-panel/internal/adapters/sqlite"
	"homelab/rsync-panel/internal/application"
)

func main() {
	spec := flag.Bool("openapi", false, "escreve o documento OpenAPI em stdout e encerra")
	flag.Parse()
	if err := run(*spec); err != nil {
		slog.Error("painel não pôde executar", "error", err)
		os.Exit(1)
	}
}

func run(spec bool) error {
	mux := http.NewServeMux()
	if spec {
		data, err := httpapi.Register(mux, nil).OpenAPI().MarshalJSON()
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(os.Stdout, string(data))
		return err
	}
	if runtime.GOOS != "linux" {
		return errors.New("o painel roda em Linux; use o container Docker neste host")
	}
	var level slog.Level
	if err := level.UnmarshalText([]byte(env("LOG_LEVEL", "INFO"))); err != nil {
		return fmt.Errorf("LOG_LEVEL: %w", err)
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level})))
	rsyncPath, err := exec.LookPath("rsync")
	if err != nil {
		return err
	}
	dirMode, err := destinationMode("DEST_DIR_MODE", "2770")
	if err != nil {
		return err
	}
	if dirMode&0700 != 0700 {
		return errors.New("DEST_DIR_MODE deve dar ao dono leitura, escrita e acesso à pasta")
	}
	fileMode, err := destinationMode("DEST_FILE_MODE", "0660")
	if err != nil {
		return err
	}
	sourceReadOnly, err := strconv.ParseBool(env("SOURCE_READ_ONLY", "true"))
	if err != nil {
		return fmt.Errorf("SOURCE_READ_ONLY deve ser true ou false: %w", err)
	}

	source, err := os.OpenRoot(env("SOURCE_DIR", "/data/source"))
	if err != nil {
		return fmt.Errorf("origem: %w", err)
	}
	defer source.Close()
	destination, err := os.OpenRoot(env("DESTINATION_DIR", "/data/destination"))
	if err != nil {
		return fmt.Errorf("destino: %w", err)
	}
	defer destination.Close()
	sourceInfo, err := source.Stat(".")
	if err != nil {
		return err
	}
	destInfo, err := destination.Stat(".")
	if err != nil {
		return err
	}
	if os.SameFile(sourceInfo, destInfo) {
		return errors.New("origem e destino não podem ser a mesma pasta")
	}

	dist := env("WEB_DIR", "../frontend/dist")
	if _, err := os.Stat(filepath.Join(dist, "index.html")); err != nil {
		return fmt.Errorf("frontend: compile o Vite ou configure WEB_DIR: %w", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	store, err := sqlite.Open(ctx, env("STATE_DIR", "/data/state"))
	if err != nil {
		return fmt.Errorf("histórico SQLite: %w", err)
	}
	defer store.Close()
	library := filesystem.Library{
		Source: source, Destination: destination, UID: os.Geteuid(), GID: os.Getegid(), DirMode: dirMode,
	}
	copier := rsync.Runner{
		Executable: rsyncPath, Source: source, Destination: destination,
		UID: os.Geteuid(), GID: os.Getegid(), DirMode: dirMode, FileMode: fileMode,
	}
	service, err := application.New(ctx, library, copier, sourceReadOnly, store)
	if err != nil {
		return fmt.Errorf("recuperar trabalhos pendentes: %w", err)
	}
	httpapi.Register(mux, service)
	mux.Handle("GET /", http.FileServer(http.Dir(dist)))
	protect := http.NewCrossOriginProtection()
	server := &http.Server{
		Addr: env("HTTP_ADDR", "127.0.0.1:8080"),
		Handler: protect.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				w.Header().Set("Cache-Control", "no-store")
			}
			mux.ServeHTTP(w, r)
		})),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	errs := make(chan error, 1)
	go func() {
		slog.Info("Dashboard OK", "addr", server.Addr, "uid", os.Geteuid(), "gid", os.Getegid(),
			"dir_mode", fmt.Sprintf("%04o", dirMode), "file_mode", fmt.Sprintf("%04o", fileMode))
		errs <- server.ListenAndServe()
	}()
	select {
	case err := <-errs:
		stop()
		service.Wait()
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err := server.Shutdown(shutdownCtx)
		if err == nil {
			service.Wait()
		}
		return err
	}
}

func destinationMode(name, fallback string) (uint32, error) {
	value := env(name, fallback)
	mode, err := strconv.ParseUint(value, 8, 12)
	if err != nil || len(value) < 3 || len(value) > 4 {
		return 0, fmt.Errorf("%s deve ser um modo octal de 3 ou 4 dígitos (ex.: %s)", name, fallback)
	}
	return uint32(mode), nil
}

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
