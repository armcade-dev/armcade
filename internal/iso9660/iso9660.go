// Package iso9660 reads small files from an ISO 9660 image, the file system of CD and DVD games (PS2, PSP): enough
// to find a disc's own metadata (SYSTEM.CNF, PARAM.SFO), never the game. It knows nothing of armcade.
package iso9660

import (
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"strings"
)

// ErrFormat is returned when the data is not an ISO 9660 image.
var ErrFormat = errors.New("iso9660: not an ISO 9660 image")

const (
	sectorSize    = 2048
	descriptorAt  = 16 * sectorSize // the primary volume descriptor
	rootRecordAt  = 156             // in the descriptor
	maxDirSize    = 1 << 20         // a sanity limit: a disc's root lists a few dozen files
	maxPathLength = 8               // directories deep
)

// Image is an ISO 9660 file system.
type Image struct {
	r        io.ReaderAt
	SystemID string // "PLAYSTATION" for PlayStation discs
	root     record
}

// record is a directory entry: where its data is, how long, and whether it is a directory.
type record struct {
	extent, size int64
	dir          bool
	name         string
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
	if !ok || !root.dir {
		return nil, ErrFormat
	}
	return &Image{r: r, SystemID: strings.TrimRight(string(pvd[8:40]), " \x00"), root: root}, nil
}

// ReadFile returns the file at path ("SYSTEM.CNF", "PSP_GAME/PARAM.SFO"), matched without case or version
// (";1"). A file larger than limit is ErrFormat: the files read here are small, so a big one is not what is wanted.
func (im *Image) ReadFile(path string, limit int64) ([]byte, error) {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) > maxPathLength {
		return nil, fs.ErrNotExist
	}
	cur := im.root
	for _, name := range parts {
		if !cur.dir {
			return nil, fs.ErrNotExist
		}
		next, err := im.find(cur, name)
		if err != nil {
			return nil, err
		}
		cur = next
	}
	if cur.dir || cur.size > limit {
		return nil, ErrFormat
	}
	data := make([]byte, cur.size)
	return data, readAt(im.r, data, cur.extent*sectorSize)
}

// find returns the entry of dir named name.
func (im *Image) find(dir record, name string) (record, error) {
	if dir.size > maxDirSize {
		return record{}, ErrFormat
	}
	data := make([]byte, dir.size)
	if err := readAt(im.r, data, dir.extent*sectorSize); err != nil {
		return record{}, err
	}
	for off := 0; off < len(data); {
		if data[off] == 0 { // records do not cross sectors: the rest of this one is padding
			off = (off/sectorSize + 1) * sectorSize
			continue
		}
		rec, n, ok := parseRecord(data[off:])
		if !ok {
			return record{}, ErrFormat
		}
		if strings.EqualFold(rec.name, name) {
			return rec, nil
		}
		off += n
	}
	return record{}, fs.ErrNotExist
}

// parseRecord reads a directory record: its length, then its extent (LBA) and size (both-endian; the little-endian
// half read), flags (bit 1: a directory), and name, without its ";1" version nor a trailing dot.
func parseRecord(b []byte) (record, int, bool) {
	if len(b) < 34 || int(b[0]) < 34 || int(b[0]) > len(b) || 33+int(b[32]) > int(b[0]) {
		return record{}, 0, false
	}
	name, _, _ := strings.Cut(string(b[33:33+int(b[32])]), ";")
	return record{
		extent: int64(binary.LittleEndian.Uint32(b[2:])),
		size:   int64(binary.LittleEndian.Uint32(b[10:])),
		dir:    b[25]&2 != 0,
		name:   strings.TrimSuffix(name, "."),
	}, int(b[0]), true
}

// readAt fills buf from r at off. A short read means the data is not what was expected (ErrFormat); any other
// failure is an I/O error.
func readAt(r io.ReaderAt, buf []byte, off int64) error {
	if off < 0 {
		return ErrFormat
	}
	_, err := r.ReadAt(buf, off)
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return ErrFormat
	}
	return err
}
