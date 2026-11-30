// Package switchfs reads the Nintendo Switch formats armcade needs to identify a game: the PFS0 container of an
// NSP (and NSZ), the HFS0 partitions of an XCI (and XCZ), and the encrypted header of an NCA (and NCZ, which keeps
// it as is). It only reads indexes and headers, never game data, and knows nothing of armcade.
package switchfs

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
)

// ErrFormat is returned when the data is not the format asked for.
var ErrFormat = errors.New("switchfs: not this format")

// Entry is a file inside a container. Offset is from the start of the outermost file.
type Entry struct {
	Name   string
	Offset int64
	Size   int64
}

const (
	maxFiles   = 0x1000  // sanity limit: real containers hold a handful of files, a firmware a few hundred
	maxStrings = 1 << 20 // sanity limit for a name table
)

// ReadPFS0 returns the files of the PFS0 container at the start of r: an NSP, or an NSZ.
func ReadPFS0(r io.ReaderAt, size int64) ([]Entry, error) {
	return readPartition(r, 0, size, "PFS0", 0x18)
}

// readPartition reads a PFS0 or HFS0 index at base. Both are a 16-byte header (magic, file count, name table size),
// one fixed-size entry per file (data offset, size, name offset first), the name table, then the data.
func readPartition(r io.ReaderAt, base, size int64, magic string, entrySize int64) ([]Entry, error) {
	header := make([]byte, 0x10)
	if err := readAt(r, header, base); err != nil {
		return nil, err
	}
	if string(header[:4]) != magic {
		return nil, ErrFormat
	}
	count := int64(binary.LittleEndian.Uint32(header[4:]))
	stringsSize := int64(binary.LittleEndian.Uint32(header[8:]))
	headerSize := 0x10 + count*entrySize + stringsSize
	if count == 0 || count > maxFiles || stringsSize > maxStrings || base+headerSize > size {
		return nil, ErrFormat
	}
	table := make([]byte, headerSize-0x10)
	if err := readAt(r, table, base+0x10); err != nil {
		return nil, err
	}
	names := table[count*entrySize:]
	entries := make([]Entry, count)
	for i := range count {
		e := table[i*entrySize:]
		nameOffset := int64(binary.LittleEndian.Uint32(e[16:]))
		if nameOffset >= int64(len(names)) {
			return nil, ErrFormat
		}
		name, _, _ := bytes.Cut(names[nameOffset:], []byte{0})
		entries[i] = Entry{
			Name:   string(name),
			Offset: base + headerSize + int64(binary.LittleEndian.Uint64(e[0:])),
			Size:   int64(binary.LittleEndian.Uint64(e[8:])),
		}
	}
	return entries, nil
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
