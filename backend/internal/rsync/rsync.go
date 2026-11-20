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
	"os"
	"os/exec"
	"path"
	"strconv"
	"strings"
	"time"

	"homelab/rsync-panel/internal/transfer"
)

type Runner struct {
	Executable          string
	Source, Destination *os.Root
	PreserveOwnership   bool
}

func (r Runner) Copy(ctx context.Context, task transfer.Task, progress func(int)) error {
	src, err := r.Source.OpenRoot(task.Source)
	if err != nil {
		return fmt.Errorf("abrir origem: %w", err)
	}
	defer src.Close()

	if task.CreateDir {
		mode := fs.FileMode(0755)
		if task.Folder {
			// Until rsync applies the original mode, only this account can write here.
			mode = 0700
		}
		if err := r.Destination.Mkdir(task.Destination, mode); err != nil {
			return fmt.Errorf("criar pasta de destino: %w", err)
		}
	}
	dest, err := r.Destination.OpenRoot(task.Destination)
	if err != nil {
		return fmt.Errorf("abrir destino: %w", err)
	}
	defer dest.Close()
	if task.Folder {
		return r.run(ctx, src, dest, nil, progress)
	}

	// Stage files on the destination export. Link publishes each finished file
	// without a check-then-rename race with another NFS client.
	scratch := transfer.ScratchPrefix + rand.Text()
	if err := dest.Mkdir(scratch, 0700); err != nil {
		return fmt.Errorf("criar pasta temporária: %w", err)
	}
	err = r.copyFiles(ctx, src, dest, scratch, task.Files, progress)
	if cleanup := dest.RemoveAll(scratch); cleanup != nil {
		err = errors.Join(err, fmt.Errorf("remover pasta temporária %s: %w", scratch, cleanup))
	}
	return err
}

func (r Runner) copyFiles(ctx context.Context, src, dest *os.Root, scratch string, files []string, progress func(int)) error {
	staging, err := dest.OpenRoot(scratch)
	if err != nil {
		return err
	}
	defer staging.Close()
	if err := r.run(ctx, src, staging, files, progress); err != nil {
		return err
	}
	for _, name := range files {
		staged := path.Join(scratch, name)
		info, err := dest.Lstat(staged)
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("arquivo não copiado: %s", name)
		}
		if err := dest.Link(staged, name); err != nil {
			return fmt.Errorf("publicar %s sem sobrescrever: %w", name, err)
		}
		info, err = dest.Lstat(name)
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("publicação não resultou em um arquivo regular: %s", name)
		}
	}
	return nil
}

func (r Runner) run(ctx context.Context, source, destination *os.Root, names []string, progress func(int)) error {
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
	}
	if r.PreserveOwnership {
		args = append(args, "--numeric-ids", "--super")
	} else {
		args = append(args, "--no-owner", "--no-group")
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
	err = cmd.Run()
	writer.Close()
	outputErr := <-done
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
