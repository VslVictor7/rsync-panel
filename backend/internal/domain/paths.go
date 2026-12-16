package domain

import (
	"fmt"
	"io/fs"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"
)

const ScratchPrefix = ".rsync-panel-"

func ValidName(name string) bool {
	return name != "." && name != ".." && utf8.ValidString(name) && fs.ValidPath(name) &&
		!strings.ContainsAny(name, `/\`) && !strings.ContainsFunc(name, unicode.IsControl) &&
		!strings.HasPrefix(name, ScratchPrefix)
}

func ReservedDestination(name string) bool {
	first, _, _ := strings.Cut(name, "/")
	return strings.EqualFold(first, "qbittorrent")
}

func CheckDestination(name string) error {
	if ReservedDestination(name) {
		return fmt.Errorf("%w: qbittorrent é reservado para o cliente de torrent", ErrInvalid)
	}
	return nil
}

func DestinationPaths(tasks []Task) []string {
	var paths []string
	for _, task := range tasks {
		if task.CreateDir {
			paths = append(paths, task.Destination)
			continue
		}
		for _, name := range task.Files {
			paths = append(paths, path.Join(task.Destination, name))
		}
	}
	return paths
}

func PathsOverlap(a, b string) bool {
	return a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/") || a == "." || b == "."
}
