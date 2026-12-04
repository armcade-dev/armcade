package emulators

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/state"
)

// maxUnpacked caps what a firmware zip may expand to: a firmware is a few hundred MB.
const maxUnpacked = 4 << 30

// copyFile replaces dst with a copy of src, atomically.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }() // read only
	return writeAtomic(dst, func(out io.Writer) error {
		_, err := io.Copy(out, in)
		return err
	})
}

// writeAtomic writes dst through a temporary file in its folder, renamed once complete.
func writeAtomic(dst string, write func(io.Writer) error) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), "."+filepath.Base(dst)+".*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // no-op once renamed
	if err := errors.Join(write(tmp), tmp.Chmod(0o644), tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), dst); err != nil {
		return err
	}
	return state.SyncDir(filepath.Dir(dst))
}

// replaceDir replaces dir with a new folder fill writes, swapped in only once fill succeeds: a failed install
// leaves the old content.
func replaceDir(dir string, fill func(dir string) error) error {
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	staged, err := os.MkdirTemp(parent, "."+filepath.Base(dir)+".new-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(staged) }() // no-op once renamed
	if err := os.Chmod(staged, 0o755); err != nil {
		return err
	}
	if err := fill(staged); err != nil {
		return err
	}
	old := filepath.Join(parent, "."+filepath.Base(dir)+".old")
	if err := os.RemoveAll(old); err != nil {
		return err
	}
	if err := os.Rename(dir, old); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.Rename(staged, dir); err != nil {
		return err
	}
	if err := state.SyncDir(parent); err != nil {
		return err
	}
	return os.RemoveAll(old)
}

// copyNCAs copies the NCA files of a firmware dump, a folder or a zip, flat into dst. Names are base names, so a
// zip entry cannot climb out of dst. A dump without NCAs is not a firmware.
func copyNCAs(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	var n int
	if info.IsDir() {
		n, err = copyDirNCAs(src, dst)
	} else {
		n, err = extractNCAs(src, dst)
	}
	if err == nil && n == 0 {
		return errs.New(errs.CodeInvalidFile, errs.Params{"key": "firmware", "path": src}, "no firmware (NCA files) in "+src)
	}
	return err
}

func copyDirNCAs(src, dst string) (int, error) {
	entries, err := os.ReadDir(src)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, e := range entries {
		if isNCA(e.Name()) {
			if err := copyFile(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
				return 0, err
			}
			n++
		}
	}
	return n, nil
}

func isNCA(name string) bool {
	return !strings.HasPrefix(name, ".") && strings.EqualFold(filepath.Ext(name), ".nca")
}

func extractNCAs(src, dst string) (int, error) {
	r, err := zip.OpenReader(src)
	if errors.Is(err, zip.ErrFormat) {
		return 0, nil // not a zip: no NCAs
	}
	if err != nil {
		return 0, err
	}
	defer func() { _ = r.Close() }() // read only
	var total uint64
	n := 0
	for _, f := range r.File {
		name := filepath.Base(f.Name)
		if !f.Mode().IsRegular() || !isNCA(name) {
			continue
		}
		if total += f.UncompressedSize64; total > maxUnpacked {
			return 0, fmt.Errorf("%s expands to more than 4 GiB", src)
		}
		if err := extractFile(f, filepath.Join(dst, name)); err != nil {
			return 0, err
		}
		n++
	}
	return n, nil
}

func extractFile(f *zip.File, path string) error {
	in, err := f.Open() // fails reading past the declared size
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }() // read only
	return writeAtomic(path, func(out io.Writer) error {
		_, err := io.Copy(out, in)
		return err
	})
}
