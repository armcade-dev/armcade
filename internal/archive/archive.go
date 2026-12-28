// Package archive reads the game an archive holds: a ROM kept in a zip or a 7z, one to an archive, as emulators
// open it.
package archive

import (
	"archive/zip"
	"errors"
	"io"
	"path/filepath"
	"slices"
	"strings"
)

const (
	zipExt      = ".zip"
	sevenZipExt = ".7z"
)

// ErrNotOneFile is an archive that holds no regular file, or several: not one game.
var ErrNotOneFile = errors.New("archive: not exactly one file")

// Extensions returns the lowercase extensions of the archives Open reads, with the dot.
func Extensions() []string { return []string{zipExt, sevenZipExt} }

// Is reports whether path's name says it is an archive: a container, not a system's file.
func Is(path string) bool { return slices.Contains(Extensions(), strings.ToLower(filepath.Ext(path))) }

// File is the only regular file of an open archive.
type File struct {
	Name string // its path inside the archive
	Size int64  // decompressed

	open    func() (io.ReadCloser, error)
	archive io.Closer
}

// Open opens the archive at path and finds its only regular file, or gives ErrNotOneFile; folders do not count. It
// reads the archive's directory alone: nothing is decompressed until the file is opened.
func Open(path string) (*File, error) {
	if strings.EqualFold(filepath.Ext(path), sevenZipExt) {
		return openSevenZip(path)
	}
	return openZip(path)
}

func openZip(path string) (*File, error) {
	r, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	i, ok := only(r.File, func(f *zip.File) bool { return f.Mode().IsRegular() })
	if !ok {
		_ = r.Close() // read only
		return nil, ErrNotOneFile
	}
	f := r.File[i]
	size := int64(f.UncompressedSize64) //nolint:gosec // fits int64
	return &File{Name: f.Name, Size: size, open: f.Open, archive: r}, nil
}

// only returns the index of the one file of files that is regular, and false when none or several are.
func only[F any](files []F, regular func(F) bool) (int, bool) {
	i := slices.IndexFunc(files, regular)
	if i < 0 || slices.ContainsFunc(files[i+1:], regular) {
		return 0, false
	}
	return i, true
}

// Open reads the file from its start, decompressing as it is read. The archive must stay open meanwhile.
func (f *File) Open() (io.ReadCloser, error) { return f.open() }

// Close closes the archive.
func (f *File) Close() error { return f.archive.Close() }
