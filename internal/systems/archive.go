package systems

import (
	"bytes"
	"errors"
	"io"
	"path/filepath"

	"github.com/armcade-dev/armcade/internal/archive"
	"github.com/armcade-dev/armcade/internal/errs"
)

// Archived is a system whose games may come in an archive (a zip or a 7z), one game to each. ArchiveHeader is how
// many bytes from the start of the game its Match needs: only those are decompressed, so an archive is recognised
// without unpacking it. Systems whose Match needs random access into large images (ISO, CHD) are not Archived.
type Archived interface {
	System
	ArchiveHeader() int64
}

// archivedAmong returns the Archived systems among that take a file named name, in among's order.
func archivedAmong(among []System, name string) []Archived {
	var found []Archived
	for _, s := range among {
		if a, ok := s.(Archived); ok && takes(a, name) {
			found = append(found, a)
		}
	}
	return found
}

// archiveCandidates returns the systems among that take the file the archive at path holds, reading the archive's
// directory alone. There are none when it cannot be read, or holds no file or more than one.
func archiveCandidates(among []System, path string) []Archived {
	f, err := archive.Open(path)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }() // read only
	return archivedAmong(among, f.Name)
}

// recogniseArchive identifies the game an archive holds by its first bytes, decompressed into memory. Match sees the
// file's path inside the archive, so its extension; the game's path is the archive's, as emulators open it
// themselves.
func recogniseArchive(among []System, path string) (File, error) {
	f, err := archive.Open(path)
	if err != nil {
		return File{}, unknown(path)
	}
	defer func() { _ = f.Close() }() // read only
	candidates := archivedAmong(among, f.Name)
	if len(candidates) == 0 {
		return File{}, unknown(path)
	}

	var n int64
	for _, s := range candidates {
		n = max(n, s.ArchiveHeader())
	}
	head, err := readHead(f, n)
	if err != nil { // damaged, or a 7z compressed or encrypted as armcade does not read
		return File{}, errs.New(errs.CodeIOFailed, errs.Params{"path": path, "op": "read"}, err.Error())
	}

	inner := filepath.Join(path, f.Name)
	for _, s := range candidates {
		file, ok, err := s.Match(bytes.NewReader(head), f.Size, inner)
		if err != nil {
			return File{}, err
		}
		if ok {
			file.Path = path
			return file, nil
		}
	}
	return File{}, unknown(path)
}

// readHead decompresses up to n bytes from the start of f; a shorter file gives all it has.
func readHead(f *archive.File, n int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }() // read only
	head := make([]byte, n)
	read, err := io.ReadFull(rc, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	}
	return head[:read], nil
}
