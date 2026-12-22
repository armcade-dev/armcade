// Package nup reads what identifies a NUP file (.nup, github.com/a55uka/nup, format 1): a container holding a
// Switch or Switch 2 game dump as packages. It reads the superblock and the package records only, never the rest
// of the table of contents nor game data, and it does not verify the table's hash.
package nup

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

var (
	// ErrFormat is returned when the data is not a NUP file.
	ErrFormat = errors.New("nup: not a NUP file")
	// ErrCorrupt is returned when a NUP file is cut off or its header does not hold together.
	ErrCorrupt = errors.New("nup: corrupt NUP file")
)

// Kind is what a package holds.
type Kind string

const (
	KindBase        Kind = "base"
	KindUpdate      Kind = "update"
	KindAddon       Kind = "addon"
	KindAddonUpdate Kind = "addon_update" // reserved by the format
	KindSystem      Kind = "system"       // reserved by the format
)

// kinds are the format's package kinds, by their number in a package record.
var kinds = []Kind{KindBase, KindUpdate, KindAddon, KindAddonUpdate, KindSystem}

// Package is one package of a NUP file.
type Package struct {
	Kind    Kind
	TitleID uint64
	Version uint32
	// Standalone says an update carries the whole game, needing no base package.
	Standalone bool
}

// The layout, little endian. Superblock: magic "NUP\x01" at 0, its own size (u16) at 4, the table of contents'
// offset (u64) at 8 and size (u64) at 0x10, the file's size (u64) at 0x40, the package count (u32) at 0x48. The
// table starts with a header ("TOC\x01" at 0, the package count again, u32, at 4), then the package records:
// title ID (u64) at 0, version (u32) at 0x14, kind (u8) at 0x18, flags (u8) at 0x19.
const (
	superblockSize = 0x80
	tocHeaderSize  = 0x30
	packageSize    = 0x40
	maxPackages    = 0x1000 // sanity limit: a game, its updates and add-ons
	flagStandalone = 1
)

// Read returns the packages of the NUP file r, size bytes long.
func Read(r io.ReaderAt, size int64) ([]Package, error) {
	sb := make([]byte, superblockSize)
	if n, err := r.ReadAt(sb, 0); err != nil {
		if isEOF(err) && (n < 4 || string(sb[:3]) != "NUP") {
			return nil, ErrFormat
		}
		return nil, cutOff(err, "superblock")
	}
	if string(sb[:3]) != "NUP" {
		return nil, ErrFormat
	}
	if sb[3] != 1 {
		return nil, fmt.Errorf("%w: format %d, only format 1 is known", ErrFormat, sb[3])
	}
	headerSize := int64(binary.LittleEndian.Uint16(sb[4:]))
	tocOffset := binary.LittleEndian.Uint64(sb[8:])
	tocSize := binary.LittleEndian.Uint64(sb[0x10:])
	fileSize := binary.LittleEndian.Uint64(sb[0x40:])
	count := int64(binary.LittleEndian.Uint32(sb[0x48:]))

	if fileSize != uint64(size) {
		return nil, fmt.Errorf("%w: %d bytes, its superblock says %d", ErrCorrupt, size, fileSize)
	}
	records := tocHeaderSize + count*packageSize
	if headerSize < superblockSize || tocOffset != uint64(headerSize) || count == 0 || count > maxPackages ||
		tocSize < uint64(records) || tocSize > fileSize-tocOffset {
		return nil, fmt.Errorf("%w: bad superblock", ErrCorrupt)
	}

	toc := make([]byte, records)
	if _, err := r.ReadAt(toc, headerSize); err != nil {
		return nil, cutOff(err, "package records")
	}
	if string(toc[:4]) != "TOC\x01" || int64(binary.LittleEndian.Uint32(toc[4:])) != count {
		return nil, fmt.Errorf("%w: bad table of contents header", ErrCorrupt)
	}
	packages := make([]Package, count)
	for i := range packages {
		rec := toc[tocHeaderSize+i*packageSize:]
		kind, flags := int(rec[0x18]), rec[0x19]
		if kind >= len(kinds) || flags&^flagStandalone != 0 {
			return nil, fmt.Errorf("%w: package %d has unknown kind %d or flags %#x", ErrCorrupt, i, kind, flags)
		}
		packages[i] = Package{
			Kind:       kinds[kind],
			TitleID:    binary.LittleEndian.Uint64(rec),
			Version:    binary.LittleEndian.Uint32(rec[0x14:]),
			Standalone: flags&flagStandalone != 0,
		}
	}
	return packages, nil
}

func isEOF(err error) bool { return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) }

// cutOff turns a short read of what into ErrCorrupt; any other failure is a real I/O error.
func cutOff(err error, what string) error {
	if isEOF(err) {
		return fmt.Errorf("%w: cut off in its %s", ErrCorrupt, what)
	}
	return err
}
