package systems

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"path/filepath"
	"strings"
)

// Zipped is a system whose games may come zipped, one game a zip. ZipHeader is how many bytes from the start of
// the game its Match needs: only those are inflated, so a zip is recognised without unpacking it. Systems whose
// Match needs random access into large images (ISO, CHD) are not Zipped.
type Zipped interface {
	System
	ZipHeader() int64
}

// isZip reports whether path's name says it is a zip: a zip is a container, not a system's file.
func isZip(path string) bool { return strings.EqualFold(filepath.Ext(path), ".zip") }

// zipEntry returns the name of the only regular file in the zip at path, reading its directory alone (nothing is
// inflated). ok is false when path is not a zip, or holds no file or more than one; folders do not count.
func zipEntry(path string) (name string, ok bool) {
	r, err := zip.OpenReader(path)
	if err != nil {
		return "", false
	}
	defer func() { _ = r.Close() }() // read only
	f, ok := OnlyFile(&r.Reader)
	if !ok {
		return "", false
	}
	return f.Name, true
}

// OnlyFile returns the only regular file of r, and false when it holds none or several; folders do not count.
func OnlyFile(r *zip.Reader) (*zip.File, bool) {
	var only *zip.File
	for _, f := range r.File {
		if !f.Mode().IsRegular() {
			continue
		}
		if only != nil {
			return nil, false
		}
		only = f
	}
	return only, only != nil
}

// zipCandidates returns the Zipped systems among that take the file the zip at path holds, in among's order.
func zipCandidates(among []System, path string) []Zipped {
	name, ok := zipEntry(path)
	if !ok {
		return nil
	}
	var found []Zipped
	for _, s := range among {
		if z, ok := s.(Zipped); ok && takes(z, name) {
			found = append(found, z)
		}
	}
	return found
}

// recogniseZip identifies the game a zip holds by its first bytes, inflated into memory. Match sees the entry's
// path inside the zip, so its extension; the game's path is the zip's, as emulators open the zip themselves.
func recogniseZip(among []System, path string) (File, error) {
	candidates := zipCandidates(among, path)
	if len(candidates) == 0 {
		return File{}, unknown(path)
	}
	r, err := zip.OpenReader(path)
	if err != nil {
		return File{}, err
	}
	defer func() { _ = r.Close() }() // read only
	entry, ok := OnlyFile(&r.Reader)
	if !ok {
		return File{}, unknown(path) // changed since zipCandidates read it
	}

	var n int64
	for _, s := range candidates {
		n = max(n, s.ZipHeader())
	}
	head, err := readHead(entry, n)
	if err != nil {
		return File{}, err
	}

	entryPath, size := filepath.Join(path, entry.Name), int64(entry.UncompressedSize64) //nolint:gosec // fits int64
	for _, s := range candidates {
		file, ok, err := s.Match(bytes.NewReader(head), size, entryPath)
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

// readHead inflates up to n bytes from the start of entry; a shorter entry gives all it has.
func readHead(entry *zip.File, n int64) ([]byte, error) {
	rc, err := entry.Open()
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
