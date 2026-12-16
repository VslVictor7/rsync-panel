package rsync

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path"
	"strconv"
	"strings"
	"time"

	"homelab/rsync-panel/internal/adapters/filesystem"
	"homelab/rsync-panel/internal/domain"
)

type Runner struct {
	Executable          string
	Source, Destination *os.Root
	UID, GID            int
	DirMode, FileMode   uint32
}

func (r Runner) Copy(ctx context.Context, task domain.Task, progress func(int)) error {
	logger := slog.With("job_id", task.JobID, "destination", task.Destination)
	src, err := r.Source.OpenRoot(task.Source)
	if err != nil {
		return fmt.Errorf("abrir origem: %w", err)
	}
	defer src.Close()

	if task.CreateDir {
		if err := r.Destination.Mkdir(task.Destination, 0700); err != nil {
			return fmt.Errorf("criar pasta de destino: %w", err)
		}
	}
	dest, err := r.Destination.OpenRoot(task.Destination)
	if err != nil {
		return fmt.Errorf("abrir destino: %w", err)
	}
	defer dest.Close()
	if task.Folder {
		if err := r.run(ctx, src, dest, nil, progress, logger); err != nil {
			return err
		}
		start := time.Now()
		err := fs.WalkDir(dest.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			return r.checkMetadata(info, path.Join(task.Destination, name))
		})
		logger.Info("conferência da pasta", "phase", "verify", "duration_ms", time.Since(start).Milliseconds())
		return err
	}

	// Stage files on the destination export. Link publishes each finished file
	// without a check-then-rename race with another NFS client.
	scratch := domain.ScratchPrefix + rand.Text()
	if err := dest.Mkdir(scratch, 0700); err != nil {
		return fmt.Errorf("criar pasta temporária: %w", err)
	}
	err = r.copyFiles(ctx, src, dest, scratch, task.Files, progress, logger)
	if cleanup := dest.RemoveAll(scratch); cleanup != nil {
		err = errors.Join(err, fmt.Errorf("remover pasta temporária %s: %w", scratch, cleanup))
	}
	if err == nil && task.CreateDir {
		dir, openErr := dest.Open(".")
		if openErr != nil {
			return openErr
		}
		defer dir.Close()
		err = filesystem.SetDirectoryAttributes(dir, task.Destination, r.UID, r.GID, r.DirMode)
	}
	return err
}

func (r Runner) checkMetadata(info fs.FileInfo, name string) error {
	want := r.FileMode
	if info.IsDir() {
		want = r.DirMode
	} else if !info.Mode().IsRegular() {
		return fmt.Errorf("tipo inesperado no destino: %s", name)
	}
	return filesystem.CheckAttributes(info, name, r.UID, r.GID, want)
}

func (r Runner) copyFiles(ctx context.Context, src, dest *os.Root, scratch string, files []string, progress func(int), logger *slog.Logger) error {
	staging, err := dest.OpenRoot(scratch)
	if err != nil {
		return err
	}
	defer staging.Close()
	if err := r.run(ctx, src, staging, files, progress, logger); err != nil {
		return err
	}
	start := time.Now()
	defer func() {
		logger.Info("conferência e publicação dos arquivos", "phase", "verify_and_publish", "duration_ms", time.Since(start).Milliseconds())
	}()
	for _, name := range files {
		staged := path.Join(scratch, name)
		info, err := dest.Lstat(staged)
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("arquivo não copiado: %s", name)
		}
		if err := r.checkMetadata(info, name); err != nil {
			return err
		}
	}
	for _, name := range files {
		staged := path.Join(scratch, name)
		if err := dest.Link(staged, name); err != nil {
			return fmt.Errorf("publicar %s sem sobrescrever: %w", name, err)
		}
		info, err := dest.Lstat(name)
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("publicação não resultou em um arquivo regular: %s", name)
		}
		if err := r.checkMetadata(info, name); err != nil {
			return err
		}
	}
	return nil
}

func (r Runner) run(ctx context.Context, source, destination *os.Root, names []string, progress func(int), logger *slog.Logger) error {
	src, err := source.Open(".")
	if err != nil {
		return err
	}
	defer src.Close()
	dest, err := destination.Open(".")
	if err != nil {
		return err
	}
	defer dest.Close()
	// Linux directory handles pin both sides for rsync, instead of reopening
	// paths supplied by the browser. Paths are absolute, with no shell/glob.
	const from, to = "/proc/self/fd/3/", "/proc/self/fd/4/"
	args := []string{
		"--archive", "--no-links", "--no-devices", "--no-specials",
		"--ignore-existing", "--no-inc-recursive", "--info=progress2,name0,skip1", "--outbuf=L",
		"--no-owner", "--numeric-ids", fmt.Sprintf("--groupmap=*:%d", r.GID),
		fmt.Sprintf("--chmod=D%04o,F%04o", r.DirMode, r.FileMode),
	}
	if names == nil {
		args = append(args, "--", from)
	} else {
		args = append(args, "--no-recursive", "--")
		for _, name := range names {
			args = append(args, from+name)
		}
	}
	cmd := exec.CommandContext(ctx, r.Executable, append(args, to)...)
	cmd.ExtraFiles = []*os.File{src, dest}
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	cmd.WaitDelay = 3 * time.Second
	var stderr firstBytes
	cmd.Stderr = &stderr
	reader, writer := io.Pipe()
	cmd.Stdout = writer
	done := make(chan error, 1)
	go func() {
		done <- readProgress(reader, progress)
		reader.Close()
	}()
	start := time.Now()
	err = cmd.Run()
	writer.Close()
	outputErr := <-done
	logger.Info("execução do rsync", "phase", "rsync", "duration_ms", time.Since(start).Milliseconds())
	if err != nil {
		if detail := strings.TrimSpace(string(stderr)); detail != "" {
			return fmt.Errorf("rsync: %w: %s", err, detail)
		}
		return fmt.Errorf("rsync: %w", err)
	}
	return outputErr
}

type firstBytes []byte

func (b *firstBytes) Write(p []byte) (int, error) {
	*b = append(*b, p[:min(len(p), 2048-len(*b))]...)
	return len(p), nil
}

func readProgress(r io.Reader, progress func(int)) error {
	scanner := bufio.NewScanner(r)
	scanner.Split(func(data []byte, atEOF bool) (int, []byte, error) {
		if i := bytes.IndexAny(data, "\r\n"); i >= 0 {
			return i + 1, data[:i], nil
		}
		if atEOF && len(data) > 0 {
			return len(data), data, nil
		}
		return 0, nil, nil
	})
	var skipped error
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "skipping non-regular file ") || strings.HasSuffix(line, " exists") {
			if skipped == nil {
				skipped = fmt.Errorf("rsync ignorou uma entrada: %s", line)
			}
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 4 && strings.HasSuffix(fields[1], "%") {
			if value, err := strconv.Atoi(strings.TrimSuffix(fields[1], "%")); err == nil {
				progress(value)
			}
		}
	}
	return errors.Join(skipped, scanner.Err())
}
