// Package zarchive reads the files in the root of a ZArchive (.zar, github.com/Exzap/ZArchive), Cemu's format, which
// Xenia mounts as a disc.
//
// Layout (big-endian): a footer at the end gives where its sections are. The files' data, one after another, is cut in
// blocks of 64 KiB, each compressed with zstd, or stored when that does not make it smaller; the offset records say
// where each is. The file tree is entries of 16 bytes, the root first, each a name's offset in the names section, a
// file's flagged in its top bit, then a file's offset and size, or a folder's first entry and count. A name is a byte
// of length and its bytes.
package zarchive

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/armcade-dev/armcade/internal/zstd"
)

// ErrFormat is a file that is no ZArchive, or a damaged one.
var ErrFormat = errors.New("not a valid ZArchive")

const (
	footerSize   = 144
	magic        = 0x169F52D6
	version1     = 0x61BF3A01
	entrySize    = 16
	entryFile    = 0x80000000
	maxRootFiles = 4096
	blockSize    = 64 << 10
	recordBlocks = 16                 // the blocks of an offset record
	recordSize   = 8 + 2*recordBlocks // the first one's offset, then each one's size, less one
)

// section is where a part of the archive is.
type section struct{ offset, size int64 }

// Archive is an open ZArchive.
type Archive struct {
	r                          io.ReaderAt
	data, records, names, tree section
}

// Open reads the footer of r, size bytes long.
func Open(r io.ReaderAt, size int64) (*Archive, error) {
	footer, err := read(r, footerSize, size-footerSize)
	if err != nil {
		return nil, err
	}
	be := binary.BigEndian
	if be.Uint32(footer[footerSize-4:]) != magic || be.Uint32(footer[footerSize-8:]) != version1 ||
		int64(be.Uint64(footer[footerSize-16:])) != size {
		return nil, ErrFormat
	}
	at := func(i int) section {
		return section{int64(be.Uint64(footer[16*i:])), int64(be.Uint64(footer[16*i+8:]))}
	}
	return &Archive{r: r, data: at(0), records: at(1), names: at(2), tree: at(3)}, nil
}

// File returns the file of the root named name, in any case; nil when there is none.
func (a *Archive) File(name string) (*File, error) {
	be := binary.BigEndian
	root, err := read(a.r, entrySize, a.tree.offset)
	if err != nil {
		return nil, err
	}
	if be.Uint32(root)&entryFile != 0 {
		return nil, ErrFormat
	}
	first, count := int64(be.Uint32(root[4:])), min(be.Uint32(root[8:]), maxRootFiles)
	for i := range int64(count) {
		e, err := read(a.r, entrySize, a.tree.offset+entrySize*(first+i))
		if err != nil {
			return nil, err
		}
		flags := be.Uint32(e)
		if flags&entryFile == 0 {
			continue
		}
		found, err := a.name(int64(flags &^ entryFile))
		if err != nil {
			return nil, err
		}
		if strings.EqualFold(found, name) {
			high := int64(be.Uint32(e[12:])) // the top 16 bits of the size, then of the offset
			return &File{a: a, offset: int64(be.Uint32(e[4:])) | high&0xFFFF<<32,
				size: int64(be.Uint32(e[8:])) | high>>16<<32}, nil
		}
	}
	return nil, nil
}

// name reads the name at off of the names section; a long one (its length's top bit set) reads as "".
func (a *Archive) name(off int64) (string, error) {
	n, err := read(a.r, 1, a.names.offset+off)
	if err != nil || n[0]&0x80 != 0 {
		return "", err
	}
	name, err := read(a.r, int(n[0]), a.names.offset+off+1)
	return string(name), err
}

// block returns the i-th block of the files' data.
func (a *Archive) block(i int64) ([]byte, error) {
	at := i / recordBlocks * recordSize
	if at+recordSize > a.records.size {
		return nil, ErrFormat
	}
	record, err := read(a.r, recordSize, a.records.offset+at)
	if err != nil {
		return nil, err
	}
	be := binary.BigEndian
	size := func(n int64) int64 { return int64(be.Uint16(record[8+2*n:])) + 1 }
	offset := int64(be.Uint64(record))
	for n := range i % recordBlocks {
		offset += size(n)
	}
	packed := size(i % recordBlocks)
	if offset < 0 || offset+packed > a.data.size {
		return nil, ErrFormat
	}
	b, err := read(a.r, int(packed), a.data.offset+offset)
	if err != nil || packed == blockSize {
		return b, err
	}
	if b, err = zstd.Decompress(b, blockSize); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrFormat, err)
	}
	return b, nil
}

// File is a file of an archive. It keeps no block: it is for reading a few bytes, as a header's.
type File struct {
	a            *Archive
	offset, size int64
}

// ReadAt implements io.ReaderAt.
func (f *File) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, ErrFormat
	}
	n := 0
	for n < len(p) {
		if off+int64(n) >= f.size {
			return n, io.EOF
		}
		at := f.offset + off + int64(n)
		b, err := f.a.block(at / blockSize)
		if err != nil {
			return n, err
		}
		if at%blockSize >= int64(len(b)) {
			return n, ErrFormat
		}
		want := min(int64(len(p)-n), f.size-off-int64(n))
		n += copy(p[n:][:want], b[at%blockSize:])
	}
	return n, nil
}

// read reads n bytes of r at off; past its end, r is no whole ZArchive.
func read(r io.ReaderAt, n int, off int64) ([]byte, error) {
	if off < 0 {
		return nil, ErrFormat
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(io.NewSectionReader(r, off, int64(n)), b); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, ErrFormat
		}
		return nil, err
	}
	return b, nil
}
