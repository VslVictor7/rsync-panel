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
	UID, GID            int
	DirMode, FileMode   uint32
}

func (r Runner) Copy(ctx context.Context, task transfer.Task, progress func(int)) error {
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
		if err := r.run(ctx, src, dest, nil, progress); err != nil {
			return err
		}
		return fs.WalkDir(dest.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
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
	if err == nil && task.CreateDir {
		err = r.finishDirectory(dest, task.Destination)
	}
	return err
}

func (r Runner) finishDirectory(dest *os.Root, name string) error {
	dir, err := dest.Open(".")
	if err != nil {
		return err
	}
	defer dir.Close()
	info, err := dir.Stat()
	if err != nil {
		return err
	}
	_, gid, _ := fileAttributes(info)
	if gid != r.GID {
		if err := dir.Chown(-1, r.GID); err != nil {
			return fmt.Errorf("ajustar grupo de %s: %w", name, err)
		}
	}
	mode := fs.FileMode(r.DirMode & 0777)
	if r.DirMode&04000 != 0 {
		mode |= fs.ModeSetuid
	}
	if r.DirMode&02000 != 0 {
		mode |= fs.ModeSetgid
	}
	if r.DirMode&01000 != 0 {
		mode |= fs.ModeSticky
	}
	if err := dir.Chmod(mode); err != nil {
		return fmt.Errorf("ajustar modo de %s: %w", name, err)
	}
	info, err = dir.Stat()
	if err != nil {
		return err
	}
	return r.checkMetadata(info, name)
}

func (r Runner) checkMetadata(info fs.FileInfo, name string) error {
	want := r.FileMode
	if info.IsDir() {
		want = r.DirMode
	} else if !info.Mode().IsRegular() {
		return fmt.Errorf("tipo inesperado no destino: %s", name)
	}
	uid, gid, mode := fileAttributes(info)
	if uid != r.UID || gid != r.GID || mode != want {
		return fmt.Errorf("atributos de %s: esperado %d:%d %04o, encontrado %d:%d %04o",
			name, r.UID, r.GID, want, uid, gid, mode)
	}
	return nil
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
