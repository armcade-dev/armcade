package systems

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// FileKind is a kind of system file: a BIOS, keys or firmware dumped from a console.
type FileKind string

// SystemFile is a system file found on disk. Path is a file, or a folder for firmware made of many files.
type SystemFile struct {
	System ID       `json:"system"`
	Kind   FileKind `json:"kind"`
	Path   string   `json:"path"`
}

// SystemFileFinder is a system with system files. It recognises them by content, never by name alone: dumps are
// often renamed.
type SystemFileFinder interface {
	FindSystemFiles(dir string) ([]SystemFile, error)
}

// FindSystemFiles returns the system files of every system that has them, found under dir.
func FindSystemFiles(among []System, dir string) ([]SystemFile, error) {
	var found []SystemFile
	for _, s := range among {
		finder, ok := s.(SystemFileFinder)
		if !ok {
			continue
		}
		files, err := finder.FindSystemFiles(dir)
		if err != nil {
			return nil, err
		}
		found = append(found, files...)
	}
	return found, nil
}

// walkFiles calls visit for every regular, non-hidden file under dir, following symbolic links: a BIOS folder
// often links to dumps kept elsewhere. Unreadable entries are skipped; each real folder is read once, so link loops
// end.
func walkFiles(dir string, visit func(path string, info fs.FileInfo)) error {
	if _, err := os.ReadDir(dir); err != nil {
		return err
	}
	seen := map[string]bool{}
	var walk func(dir string)
	walk = func(dir string) {
		real, err := filepath.EvalSymlinks(dir)
		if err != nil || seen[real] {
			return
		}
		seen[real] = true
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".") {
				continue
			}
			path := filepath.Join(dir, e.Name())
			info, err := os.Stat(path) // follows links
			switch {
			case err != nil:
			case info.IsDir():
				walk(path)
			case info.Mode().IsRegular():
				visit(path, info)
			}
		}
	}
	walk(dir)
	return nil
}
