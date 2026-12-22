package systemstest

import "encoding/binary"

// NUPPackage is a package record of a test NUP file. Kind is the format's number: 0 base, 1 update, 2 add-on.
type NUPPackage struct {
	TitleID uint64
	Version uint32
	Kind    byte
	Flags   byte // bit 0: a standalone update
}

// NUP returns the start of a NUP file holding packages: the superblock, the table of contents' header and the
// package records, with no directories, files nor data.
func NUP(packages ...NUPPackage) []byte {
	const superblock, tocHeader, record = 0x80, 0x30, 0x40
	b := make([]byte, superblock+tocHeader+record*len(packages))
	copy(b, "NUP\x01")
	binary.LittleEndian.PutUint16(b[4:], superblock)                   // header size
	binary.LittleEndian.PutUint64(b[8:], superblock)                   // table of contents offset
	binary.LittleEndian.PutUint64(b[0x10:], uint64(len(b)-superblock)) // and size
	binary.LittleEndian.PutUint64(b[0x38:], uint64(len(b)))            // blob region offset
	binary.LittleEndian.PutUint64(b[0x40:], uint64(len(b)))            // file size
	binary.LittleEndian.PutUint32(b[0x48:], uint32(len(packages)))

	toc := b[superblock:]
	copy(toc, "TOC\x01")
	binary.LittleEndian.PutUint32(toc[4:], uint32(len(packages)))
	for i, p := range packages {
		rec := toc[tocHeader+record*i:]
		binary.LittleEndian.PutUint64(rec, p.TitleID)
		binary.LittleEndian.PutUint32(rec[0x14:], p.Version)
		rec[0x18], rec[0x19] = p.Kind, p.Flags
	}
	return b
}
