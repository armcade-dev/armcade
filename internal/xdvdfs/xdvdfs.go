// Package xdvdfs finds files in the root of an XDVDFS image, the file system of Xbox and Xbox 360 game discs: enough
// to reach a disc's own metadata (default.xbe, default.xex), never the game. It knows nothing of armcade.
package xdvdfs

import (
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"strings"
)

// ErrFormat is returned when the data is not an XDVDFS image.
var ErrFormat = errors.New("xdvdfs: not an XDVDFS image")

const (
	sectorSize   = 2048
	magic        = "MICROSOFT*XBOX*MEDIA"
	descriptorAt = 32 * sectorSize // the volume descriptor, in the game partition
	rootSectorAt = 20              // in the descriptor, after the magic
	rootSizeAt   = 24
	maxDirSize   = 1 << 20 // a sanity limit: a disc's root lists a few dozen files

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

// Image is an XDVDFS file system.
type Image struct {
	r    io.ReaderAt
	base int64 // where the game partition starts
	root []byte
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
	sector := int64(binary.LittleEndian.Uint32(d[rootSectorAt:]))
	size := int64(binary.LittleEndian.Uint32(d[rootSizeAt:]))
	if size > maxDirSize {
		return nil, ErrFormat
	}
	root := make([]byte, size)
	if err := readAt(r, root, base+sector*sectorSize); err != nil {
		return nil, err
	}
	return &Image{r: r, base: base, root: root}, nil
}

// File returns the file of the root directory named name, matched without case as the console does; fs.ErrNotExist
// when there is none.
func (im *Image) File(name string) (*io.SectionReader, error) {
	// The tree is walked whole rather than searched: no dump's sorting is trusted. Each entry is visited once, and
	// one that does not fit in the directory is passed over, as the console never reaches it for another name.
	seen := map[int]bool{}
	next := []int{0}
	for len(next) > 0 {
		off := next[len(next)-1]
		next = next[:len(next)-1]
		if seen[off] || off+entrySize > len(im.root) {
			continue
		}
		seen[off] = true
		e := im.root[off:]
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
		if e[12]&attrDirectory == 0 && strings.EqualFold(string(e[entrySize:entrySize+length]), name) {
			sector := int64(binary.LittleEndian.Uint32(e[4:]))
			size := int64(binary.LittleEndian.Uint32(e[8:]))
			return io.NewSectionReader(im.r, im.base+sector*sectorSize, size), nil
		}
	}
	return nil, fs.ErrNotExist
}

// readAt fills buf from r at off. A short read means the data is not what was expected (ErrFormat); any other
// failure is an I/O error.
func readAt(r io.ReaderAt, buf []byte, off int64) error {
	_, err := r.ReadAt(buf, off)
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return ErrFormat
	}
	return err
}
