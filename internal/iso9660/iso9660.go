// Package iso9660 reads an ISO 9660 image, the file system of CD and DVD games (PlayStation, PS2, PSP, PS3), as an
// fs.FS. It knows nothing of armcade.
//
// Names are the plain ones, without their version (";1"), and matched without case; package imagefs says how files
// read. Joliet and Rock Ridge names are not read, and a file in several extents (over 4 GiB) is its first one.
package iso9660

import (
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"strings"

	"github.com/armcade-dev/armcade/internal/imagefs"
)

// ErrFormat is returned when the data is not an ISO 9660 image.
var ErrFormat = errors.New("iso9660: not an ISO 9660 image")

const (
	sectorSize   = 2048
	descriptorAt = 16 * sectorSize // the primary volume descriptor
	rootRecordAt = 156             // in the descriptor
	maxDirSize   = 1 << 20         // a sanity limit: a disc's directory lists a few dozen files
)

// Image is an ISO 9660 file system, an fs.FS.
type Image struct {
	SystemID string // "PLAYSTATION" for PlayStation discs
	fs       imagefs.FS
}

// Open reads the image's primary volume descriptor.
func Open(r io.ReaderAt) (*Image, error) {
	pvd := make([]byte, sectorSize)
	if err := readAt(r, pvd, descriptorAt); err != nil {
		return nil, err
	}
	if pvd[0] != 1 || string(pvd[1:6]) != "CD001" {
		return nil, ErrFormat
	}
	root, _, ok := parseRecord(pvd[rootRecordAt:])
	if !ok || !root.Dir {
		return nil, ErrFormat
	}
	im := &Image{SystemID: strings.TrimRight(string(pvd[8:40]), " \x00")}
	im.fs = imagefs.FS{R: r, Root: root, List: im.list}
	return im, nil
}

// Open opens the file or directory at name ("SYSTEM.CNF", "PSP_GAME/PARAM.SFO"), matched without case.
func (im *Image) Open(name string) (fs.File, error) { return im.fs.Open(name) }

// list returns the entries of the directory dir, without itself and its parent.
func (im *Image) list(dir imagefs.Entry) ([]imagefs.Entry, error) {
	if dir.Size > maxDirSize {
		return nil, ErrFormat
	}
	data := make([]byte, dir.Size)
	if err := readAt(im.fs.R, data, dir.Offset); err != nil {
		return nil, err
	}
	var entries []imagefs.Entry
	for off := 0; off < len(data); {
		if data[off] == 0 { // records do not cross sectors: the rest of this one is padding
			off = (off/sectorSize + 1) * sectorSize
			continue
		}
		e, n, ok := parseRecord(data[off:])
		if !ok {
			return entries, ErrFormat
		}
		if e.Name != "\x00" && e.Name != "\x01" { // the directory itself, and its parent
			entries = append(entries, e)
		}
		off += n
	}
	return entries, nil
}

// parseRecord reads a directory record: its length, then its extent (LBA) and size (both-endian; the little-endian
// half read), flags (bit 1: a directory), and name, without its ";1" version nor a trailing dot.
func parseRecord(b []byte) (imagefs.Entry, int, bool) {
	if len(b) < 34 || int(b[0]) < 34 || int(b[0]) > len(b) || 33+int(b[32]) > int(b[0]) {
		return imagefs.Entry{}, 0, false
	}
	name, _, _ := strings.Cut(string(b[33:33+int(b[32])]), ";")
	return imagefs.Entry{
		Offset: int64(binary.LittleEndian.Uint32(b[2:])) * sectorSize,
		Size:   int64(binary.LittleEndian.Uint32(b[10:])),
		Dir:    b[25]&2 != 0,
		Name:   strings.TrimSuffix(name, "."),
	}, int(b[0]), true
}

// readAt fills buf from r at off. A short read means the data is not what was expected (ErrFormat); any other
// failure is an I/O error.
func readAt(r io.ReaderAt, buf []byte, off int64) error {
	n, err := r.ReadAt(buf, off)
	if n == len(buf) { // with io.EOF or not, at the image's end
		return nil
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return ErrFormat
	}
	return err
}
