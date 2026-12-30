package systems

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/armcade-dev/armcade/internal/xdvdfs"
	"github.com/armcade-dev/armcade/internal/zarchive"
)

// Xbox360ID is the Xbox 360.
const Xbox360ID ID = "xbox360"

// Xbox360 recognises Xbox 360 games as Xenia Edge opens them: an XDVDFS disc image whose root holds default.xex, the
// executable the console starts (a whole Redump disc, XGD2 or XGD3, or an XISO); a ZArchive of one (.zar, Cemu's
// format, which Xenia mounts as a disc); or a folder of a disc's files. The identity is the title ID of the
// executable's execution info, in hexadecimal ("xbox360:4D5307E6"), none for homebrew without one. An XEX holds no
// title: the file name gives it.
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
		return matchZAR(r, size, f)
	}
	im, err := xdvdfs.Open(r)
	if errors.Is(err, xdvdfs.ErrFormat) {
		return File{}, false, nil
	}
	if err != nil {
		return File{}, false, err
	}
	xex, ok, err := openFile(im, xexBoot)
	if err != nil || !ok {
		return File{}, false, err // without one, an Xbox disc, or one that starts nothing
	}
	defer func() { _ = xex.Close() }() // read only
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

// matchZAR recognises the ZArchive r, size bytes, that holds default.xex in its root: an Xbox 360 disc, not a Wii U game,
// Cemu's. One whose executable cannot be read, damaged, has no identity.
func matchZAR(r io.ReaderAt, size int64, f File) (File, bool, error) {
	var xex *zarchive.File
	archive, err := zarchive.Open(r, size)
	if err == nil {
		xex, err = archive.File(xexBoot)
	}
	if errors.Is(err, zarchive.ErrFormat) {
		return File{}, false, nil
	}
	if err != nil || xex == nil {
		return File{}, false, err
	}
	id, _, err := xexTitleID(xex)
	if err != nil && !errors.Is(err, zarchive.ErrFormat) {
		return File{}, false, err
	}
	f.Identity = xbox360Identity(id)
	return f, true, nil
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
