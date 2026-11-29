package apply

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/armcade-dev/armcade/internal/state"
	"github.com/armcade-dev/armcade/internal/systems"
)

// maxUnpacked caps what one archive may expand to: a firmware is a few hundred MB.
const maxUnpacked = 4 << 30

const extractingPrefix = ".extracting-"

// unpack returns files with each zip replaced by a folder holding its files, so emulators link to plain files.
// A zip is extracted once into cache, in a folder named after its kind and identity (path, size, modification
// time); a newer dump of the same kind replaces the older extraction.
func unpack(files []systems.SystemFile, cache string) ([]systems.SystemFile, error) {
	out := slices.Clone(files)
	for i, f := range out {
		if !strings.EqualFold(filepath.Ext(f.Path), ".zip") {
			continue
		}
		dir, err := extracted(f, cache)
		if err != nil {
			return nil, err
		}
		out[i].Path = dir
	}
	return out, nil
}

func extracted(f systems.SystemFile, cache string) (string, error) {
	info, err := os.Stat(f.Path)
	if err != nil {
		return "", err
	}
	id := sha256.Sum256(fmt.Appendf(nil, "%s\x00%d\x00%d", f.Path, info.Size(), info.ModTime().UnixNano()))
	prefix := string(f.Kind) + "-"
	dir := filepath.Join(cache, prefix+hex.EncodeToString(id[:8]))

	unlock, err := state.Lock(cache) // concurrent runs extract once
	if err != nil {
		return "", err
	}
	defer unlock()
	if _, err := os.Stat(dir); err == nil {
		return dir, nil
	}
	prune(cache, prefix)
	tmp, err := os.MkdirTemp(cache, extractingPrefix+"*")
	if err != nil {
		return "", err
	}
	if err := extractFlat(f.Path, tmp); err != nil {
		_ = os.RemoveAll(tmp)
		return "", fmt.Errorf("extract %s: %w", f.Path, err)
	}
	if err := os.Rename(tmp, dir); err != nil {
		_ = os.RemoveAll(tmp)
		return "", err
	}
	return dir, state.SyncDir(cache)
}

// prune removes older extractions of a kind and leftovers of interrupted ones. Callers hold the cache lock.
func prune(cache, prefix string) {
	entries, _ := os.ReadDir(cache)
	for _, e := range entries {
		if e.IsDir() && (strings.HasPrefix(e.Name(), prefix) || strings.HasPrefix(e.Name(), extractingPrefix)) {
			_ = os.RemoveAll(filepath.Join(cache, e.Name()))
		}
	}
}

// extractFlat writes the regular files of the zip at src into dst, by base name: system file archives are flat
// lists (a firmware's NCAs), and base names cannot climb out of dst.
func extractFlat(src, dst string) error {
	r, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }() // read only
	var total uint64
	for _, f := range r.File {
		name := filepath.Base(f.Name)
		if !f.Mode().IsRegular() || strings.HasPrefix(name, ".") {
			continue
		}
		if total += f.UncompressedSize64; total > maxUnpacked {
			return errors.New("archive expands to more than 4 GiB")
		}
		if err := extractFile(f, filepath.Join(dst, name)); err != nil {
			return err
		}
	}
	return nil
}

func extractFile(f *zip.File, path string) error {
	in, err := f.Open() // fails reading past the declared size
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }() // read only
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return nil // the same name twice in a flat list: keep the first
	}
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Sync(), out.Close()) // a cut extraction must not survive as a valid one
}
