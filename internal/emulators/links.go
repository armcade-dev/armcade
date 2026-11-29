package emulators

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/armcade-dev/armcade/internal/systems"
)

// SystemFilesLinker is an emulator that reads system files from places of its own: armcade links the user's
// dumps there. Linking is idempotent and reflects files exactly: what is no longer found is unlinked.
type SystemFilesLinker interface {
	LinkSystemFiles(userData string, files []systems.SystemFile) error
}

// Armcade owns the symlinks in an emulator's folders; emulators write regular files. So a symlink can always be
// replaced or removed, and a regular file is kept as a backup before armcade links over it.
const backupSuffix = ".bak"

// linkFile makes dst a symlink to src, or removes armcade's link at dst when src is "".
func linkFile(dst, src string) error {
	info, err := os.Lstat(dst)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return err
	case info.Mode()&fs.ModeSymlink == 0:
		if src == "" {
			return nil // the emulator's own file: not armcade's to remove
		}
		if err := os.Rename(dst, dst+backupSuffix); err != nil {
			return err
		}
	}
	if src == "" {
		return removeLink(dst)
	}
	if target, err := os.Readlink(dst); err == nil && target == src {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	tmp := dst + ".armcade-tmp"
	_ = os.Remove(tmp)
	if err := os.Symlink(src, tmp); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

func removeLink(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// linkDir makes dir hold one symlink per file in srcs (named like the file) and no other armcade symlink.
func linkDir(dir string, srcs []string) error {
	wanted := map[string]string{}
	for _, src := range srcs {
		wanted[filepath.Base(src)] = src
	}
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, e := range entries {
		if _, keep := wanted[e.Name()]; e.Type()&fs.ModeSymlink != 0 && !keep {
			if err := removeLink(filepath.Join(dir, e.Name())); err != nil {
				return err
			}
		}
	}
	for name, src := range wanted {
		if err := linkFile(filepath.Join(dir, name), src); err != nil {
			return err
		}
	}
	return nil
}

// firstOf returns the path of the first file of kind, or "".
func firstOf(files []systems.SystemFile, kind systems.FileKind) string {
	for _, f := range files {
		if f.Kind == kind {
			return f.Path
		}
	}
	return ""
}
