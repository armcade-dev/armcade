// Package xdvdfs reads an XDVDFS image, the file system of Xbox and Xbox 360 game discs, as an fs.FS. It knows nothing
// of armcade.
//
// Names are matched without case, as the console does; package imagefs says how files read.
package xdvdfs

import (
	"encoding/binary"
	"errors"
	"io"
	"io/fs"

	"github.com/armcade-dev/armcade/internal/imagefs"
)

// ErrFormat is returned when the data is not an XDVDFS image.
var ErrFormat = errors.New("xdvdfs: not an XDVDFS image")

const (
	sectorSize   = 2048
	magic        = "MICROSOFT*XBOX*MEDIA"
	descriptorAt = 32 * sectorSize // the volume descriptor, in the game partition
	rootSectorAt = 20              // in the descriptor, after the magic
	rootSizeAt   = 24
	maxDirSize   = 1 << 20 // a sanity limit: a disc's directory lists a few dozen files

	// A directory is a binary tree of entries: the offsets of its two subtrees (in 4-byte units, 0 for none), its
	// data's sector and size, its attributes, and its name's length and bytes.
	entrySize     = 14
	entryUnit     = 4
	entryUnused   = 0xFFFF // the left offset of the padding that fills a sector's end
	attrDirectory = 0x10
)

// partitions are where the game partition may start: at the image's start in an XISO, which holds it alone, and
// after the DVD-Video partition a player sees in a whole disc (Redump). An Xbox 360's are tried as Xenia tries them
// (vfs/gdfx_util.h: the two odd ones from dumps by older tools, then XGD3 and XGD2), then an Xbox's (XGD1).
var partitions = []int64{0, 0xFB20, 0x20600, 0x2080000, 0xFD90000, 0x18300000}

// Image is an XDVDFS file system, an fs.FS.
type Image struct {
	base int64 // where the game partition starts
	fs   imagefs.FS
}

// Open reads the volume descriptor of the image's game partition and its root directory.
func Open(r io.ReaderAt) (*Image, error) {
	for _, base := range partitions {
		im, err := openAt(r, base)
		if !errors.Is(err, ErrFormat) {
			return im, err
		}
	}
	return nil, ErrFormat
}

func openAt(r io.ReaderAt, base int64) (*Image, error) {
	d := make([]byte, rootSizeAt+4)
	if err := readAt(r, d, base+descriptorAt); err != nil {
		return nil, err
	}
	if string(d[:len(magic)]) != magic {
		return nil, ErrFormat
	}
	im := &Image{base: base}
	im.fs = imagefs.FS{R: r, Root: im.entry(d[rootSectorAt:], d[rootSizeAt:], true, ""), List: im.list}
	if _, err := im.list(im.fs.Root); err != nil {
		return nil, err
	}
	return im, nil
}

// Open opens the file or directory at name ("default.xbe", "Media/intro.xmv"), matched without case.
func (im *Image) Open(name string) (fs.File, error) { return im.fs.Open(name) }

// entry is the entry named name whose data starts at the sector, of the game partition, and has the size given.
func (im *Image) entry(sector, size []byte, dir bool, name string) imagefs.Entry {
	return imagefs.Entry{Name: name, Dir: dir, Size: int64(binary.LittleEndian.Uint32(size)),
		Offset: im.base + int64(binary.LittleEndian.Uint32(sector))*sectorSize}
}

// list returns the entries of the directory dir. Its tree is walked whole: no dump's sorting is trusted. Each entry is
// visited once, and one that does not fit in the directory is passed over, as the console never reaches it for another
// name.
func (im *Image) list(dir imagefs.Entry) ([]imagefs.Entry, error) {
	if dir.Size > maxDirSize {
		return nil, ErrFormat
	}
	data := make([]byte, dir.Size)
	if err := readAt(im.fs.R, data, dir.Offset); err != nil {
		return nil, err
	}
	var entries []imagefs.Entry
	seen := map[int]bool{}
	next := []int{0}
	for len(next) > 0 {
		off := next[len(next)-1]
		next = next[:len(next)-1]
		if seen[off] || off+entrySize > len(data) {
			continue
		}
		seen[off] = true
		e := data[off:]
		left, right := binary.LittleEndian.Uint16(e), binary.LittleEndian.Uint16(e[2:])
		if left == entryUnused {
			// Padding fills a sector's end, as no entry spans two. Reached in the middle of a sector, it stands for
			// the entry starting the next one, as Xenia reads it (GdfxPaddedEntryOrdinal).
			if off%sectorSize != 0 {
				next = append(next, (off/sectorSize+1)*sectorSize)
			}
			continue
		}
		for _, child := range []uint16{left, right} {
			if child != 0 {
				next = append(next, int(child)*entryUnit)
			}
		}
		length := int(e[13])
		if entrySize+length > len(e) {
			continue
		}
		entries = append(entries, im.entry(e[4:], e[8:], e[12]&attrDirectory != 0, string(e[entrySize:entrySize+length])))
	}
	return entries, nil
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
