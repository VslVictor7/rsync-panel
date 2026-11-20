package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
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

	"homelab/rsync-panel/internal/httpapi"
	"homelab/rsync-panel/internal/rsync"
	"homelab/rsync-panel/internal/transfer"
)

func main() {
	spec := flag.Bool("openapi", false, "escreve o documento OpenAPI em stdout e encerra")
	flag.Parse()
	if err := run(*spec); err != nil {
		log.Fatal(err)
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
	rsyncPath, err := exec.LookPath("rsync")
	if err != nil {
		return err
	}
	preserveOwnership, err := strconv.ParseBool(env("PRESERVE_OWNERSHIP", "true"))
	if err != nil {
		return fmt.Errorf("PRESERVE_OWNERSHIP deve ser true ou false: %w", err)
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
	service := transfer.New(ctx, source, destination, rsync.Runner{
		Executable: rsyncPath, Source: source, Destination: destination, PreserveOwnership: preserveOwnership,
	})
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
		log.Printf("painel em %s", server.Addr)
		errs <- server.ListenAndServe()
	}()
	select {
	case err := <-errs:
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

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
