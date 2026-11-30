package switchfs

import (
	"encoding/binary"
	"io"
)

// An XCI (a game card image) starts with a header whose magic "HEAD" is at 0x100; the offset of its root HFS0
// partition is at 0x130. The root holds the update, normal and secure partitions, HFS0 themselves; the game's NCAs
// are in secure.
const (
	xciMagicOffset    = 0x100
	xciRootOffsetAt   = 0x130
	hfs0EntrySize     = 0x40
	securePartitionID = "secure"
)

// ReadXCI returns the files of the secure partition of the XCI at the start of r: an XCI, or an XCZ.
func ReadXCI(r io.ReaderAt, size int64) ([]Entry, error) {
	header := make([]byte, 0x40)
	if err := readAt(r, header, xciMagicOffset); err != nil {
		return nil, err
	}
	if string(header[:4]) != "HEAD" {
		return nil, ErrFormat
	}
	root := int64(binary.LittleEndian.Uint64(header[xciRootOffsetAt-xciMagicOffset:]))
	partitions, err := readPartition(r, root, size, "HFS0", hfs0EntrySize)
	if err != nil {
		return nil, err
	}
	for _, p := range partitions {
		if p.Name == securePartitionID {
			return readPartition(r, p.Offset, size, "HFS0", hfs0EntrySize)
		}
	}
	return nil, ErrFormat
}
