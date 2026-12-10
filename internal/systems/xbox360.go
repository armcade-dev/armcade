package systems

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/armcade-dev/armcade/internal/xdvdfs"
)

// Xbox360ID is the Xbox 360.
const Xbox360ID ID = "xbox360"

// Xbox360 recognises Xbox 360 games as Xenia Edge opens them: an XDVDFS disc image whose root holds default.xex, the
// executable the console starts (a whole Redump disc, XGD2 or XGD3, or an XISO); a ZArchive of one (.zar, Cemu's
// format, which Xenia mounts as a disc); or a folder of a disc's files. The identity is the title ID of the
// executable's execution info, in hexadecimal ("xbox360:4D5307E6"), none for homebrew without one; a ZArchive has
// none, as its files are compressed. An XEX holds no title: the file name gives it. Not among All's yet: no emulator
// runs it.
type Xbox360 struct{}

func (Xbox360) ID() ID               { return Xbox360ID }
func (Xbox360) Extensions() []string { return []string{".iso", ".zar"} }
func (Xbox360) Markers() []string    { return []string{xexBoot} }

const xexBoot = "default.xex"

func (Xbox360) Match(r io.ReaderAt, size int64, path string) (File, bool, error) {
	f := File{Path: path, System: Xbox360ID, Kind: KindGame}
	// A folder's marker, the executable itself, comes first: the folder may be named like a file (Halo 3.zar).
	if id, ok, err := xexTitleID(r); err != nil || ok {
		f.Identity = xbox360Identity(id)
		return f, err == nil, err
	}
	if strings.EqualFold(filepath.Ext(path), ".zar") {
		ok, err := zarHoldsXEX(r, size)
		return f, ok && err == nil, err
	}
	im, err := xdvdfs.Open(r)
	if errors.Is(err, xdvdfs.ErrFormat) {
		return File{}, false, nil
	}
	if err != nil {
		return File{}, false, err
	}
	xex, err := im.File(xexBoot)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, xdvdfs.ErrFormat) {
		return File{}, false, nil // an Xbox disc, or one that starts nothing
	}
	if err != nil {
		return File{}, false, err
	}
	id, _, err := xexTitleID(xex)
	if err != nil {
		return File{}, false, err
	}
	f.Identity = xbox360Identity(id)
	return f, true, nil
}

func xbox360Identity(titleID uint32) string {
	if titleID == 0 || titleID == 0xFFFFFFFF {
		return ""
	}
	return identity(Xbox360ID, fmt.Sprintf("%08X", titleID))
}

// XEX layout (big-endian): a header counting its optional headers, then each as a key and a value; the execution
// info's value is where it is, and it holds the title ID.
const (
	xexMagic         = "XEX2"
	xexHeaderCountAt = 0x14
	xexHeadersAt     = 0x18
	xexMaxHeaders    = 256 // a sanity limit: an executable has a few dozen
	xexExecutionInfo = 0x00040006
	xexTitleIDAt     = 0xC // in the execution info
)

// xexTitleID reads the title ID of the XEX's execution info; ok is false when r is not an XEX, and id 0 when it has
// no execution info.
func xexTitleID(r io.ReaderAt) (id uint32, ok bool, err error) {
	header, ok, err := readFull(r, xexHeadersAt, 0)
	if err != nil || !ok || string(header[:len(xexMagic)]) != xexMagic {
		return 0, false, err
	}
	count := min(binary.BigEndian.Uint32(header[xexHeaderCountAt:]), xexMaxHeaders)
	headers, ok, err := readFull(r, int(8*count), xexHeadersAt)
	if err != nil || !ok {
		return 0, true, err
	}
	for i := range count {
		if binary.BigEndian.Uint32(headers[8*i:]) != xexExecutionInfo {
			continue
		}
		at := int64(binary.BigEndian.Uint32(headers[8*i+4:])) + xexTitleIDAt
		b, ok, err := readFull(r, 4, at)
		if err != nil || !ok {
			return 0, true, err
		}
		return binary.BigEndian.Uint32(b), true, nil
	}
	return 0, true, nil
}

// ZArchive layout (big-endian, github.com/Exzap/ZArchive): a footer at the end gives where its sections are; the file
// tree is entries of 16 bytes, the root first, each a name's offset in the names section, a file's flagged in its top
// bit, and a folder's first entry and count; a name is a byte of length and its bytes. Both sections are stored
// uncompressed, unlike the files.
const (
	zarFooterSize   = 144
	zarMagic        = 0x169F52D6
	zarVersion1     = 0x61BF3A01
	zarNamesAt      = 2 * 16 // the names section's offset and size, in the footer
	zarTreeAt       = 3 * 16
	zarEntrySize    = 16
	zarFile         = 0x80000000
	zarMaxRootFiles = 4096
)

// zarHoldsXEX reports whether the ZArchive r, size bytes, holds default.xex in its root: an Xbox 360 disc, not a Wii U
// game, Cemu's.
func zarHoldsXEX(r io.ReaderAt, size int64) (bool, error) {
	if size < zarFooterSize {
		return false, nil
	}
	footer, ok, err := readFull(r, zarFooterSize, size-zarFooterSize)
	if err != nil || !ok {
		return false, err
	}
	be := binary.BigEndian
	if be.Uint32(footer[zarFooterSize-4:]) != zarMagic || be.Uint32(footer[zarFooterSize-8:]) != zarVersion1 ||
		int64(be.Uint64(footer[zarFooterSize-16:])) != size {
		return false, nil
	}
	names, tree := int64(be.Uint64(footer[zarNamesAt:])), int64(be.Uint64(footer[zarTreeAt:]))
	root, ok, err := readFull(r, zarEntrySize, tree)
	if err != nil || !ok || be.Uint32(root)&zarFile != 0 {
		return false, err
	}
	first, count := int64(be.Uint32(root[4:])), min(be.Uint32(root[8:]), zarMaxRootFiles)
	for i := range int64(count) {
		e, ok, err := readFull(r, zarEntrySize, tree+zarEntrySize*(first+i))
		if err != nil || !ok {
			return false, err
		}
		if flags := be.Uint32(e); flags&zarFile != 0 {
			name, err := zarName(r, names+int64(flags&^zarFile))
			if err != nil || strings.EqualFold(name, xexBoot) {
				return err == nil, err
			}
		}
	}
	return false, nil
}

// zarName reads the name at off; a long one (its length's top bit set) is no default.xex, and reads as "".
func zarName(r io.ReaderAt, off int64) (string, error) {
	n, ok, err := readFull(r, 1, off)
	if err != nil || !ok || n[0]&0x80 != 0 {
		return "", err
	}
	name, _, err := readFull(r, int(n[0]), off+1)
	return string(name), err
}

// readFull reads n bytes of r at off; ok is false when r ends before.
func readFull(r io.ReaderAt, n int, off int64) ([]byte, bool, error) {
	if off < 0 {
		return nil, false, nil
	}
	b := make([]byte, n)
	_, err := r.ReadAt(b, off)
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, false, nil
	}
	return b, err == nil, err
}
