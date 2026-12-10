package systems

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"strings"
	"unicode/utf16"

	"github.com/armcade-dev/armcade/internal/chd"
	"github.com/armcade-dev/armcade/internal/xdvdfs"
)

// XboxID is the original Xbox.
const XboxID ID = "xbox"

// Xbox recognises Xbox game discs: an XDVDFS image whose root holds default.xbe, the executable the console starts,
// as an XISO (the game partition alone), a whole disc (Redump) or a DVD CHD of either (package chd). An Xbox 360
// disc is an XDVDFS image too, but starts default.xex. The identity is the title ID of the executable's
// certificate, in hexadecimal ("xbox:4D530004"), and the title the certificate's. Homebrew built without a title ID
// of its own carries 00000000 or FFFFFFFF, which names no game: it has no identity. It is not among All's yet: no
// emulator runs it.
type Xbox struct{}

func (Xbox) ID() ID               { return XboxID }
func (Xbox) Extensions() []string { return []string{".iso", ".chd"} }

// XBE layout: a header naming the address the image is loaded at and its certificate's, which holds the title's ID
// and its name, 40 UTF-16 units.
const (
	xbeMagic       = "XBEH"
	xbeBaseAt      = 0x104
	xbeCertAt      = 0x118
	xbeHeaderSize  = xbeCertAt + 4
	xbeTitleIDAt   = 0x8 // in the certificate
	xbeTitleNameAt = 0xC
	xbeTitleUnits  = 40
	xbeCertRead    = xbeTitleNameAt + 2*xbeTitleUnits
)

func (Xbox) Match(r io.ReaderAt, _ int64, path string) (File, bool, error) {
	if strings.EqualFold(filepath.Ext(path), ".chd") {
		d, err := chd.Open(path)
		if errors.Is(err, chd.ErrFormat) {
			return File{}, false, nil
		}
		if err != nil {
			return File{}, false, err
		}
		defer d.Close()
		r = d
	}
	im, err := xdvdfs.Open(r)
	if errors.Is(err, xdvdfs.ErrFormat) {
		return File{}, false, nil
	}
	if err != nil {
		return File{}, false, err
	}
	xbe, err := im.File("default.xbe")
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, xdvdfs.ErrFormat) {
		return File{}, false, nil // an Xbox 360 disc, or one that starts nothing
	}
	if err != nil {
		return File{}, false, err
	}
	f := File{Path: path, System: XboxID, Kind: KindGame}
	id, title, ok, err := xbeCertificate(xbe)
	if err != nil {
		return File{}, false, err
	}
	if ok {
		f.Title = title
		if id != 0 && id != 0xFFFFFFFF {
			f.Identity = identity(XboxID, fmt.Sprintf("%08X", id))
		}
	}
	return f, true, nil
}

// xbeCertificate reads the title ID and name of the XBE's certificate; ok is false when xbe is not an XBE with one.
func xbeCertificate(xbe io.ReaderAt) (id uint32, title string, ok bool, err error) {
	read := func(n int, off int64) ([]byte, bool, error) {
		b := make([]byte, n)
		_, err := xbe.ReadAt(b, off)
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, false, nil
		}
		return b, err == nil, err
	}
	header, ok, err := read(xbeHeaderSize, 0)
	if err != nil || !ok || string(header[:len(xbeMagic)]) != xbeMagic {
		return 0, "", false, err
	}
	// The certificate's address is the loaded image's: its place in the file is that less the image's base.
	at := int64(binary.LittleEndian.Uint32(header[xbeCertAt:])) - int64(binary.LittleEndian.Uint32(header[xbeBaseAt:]))
	if at < 0 {
		return 0, "", false, nil
	}
	cert, ok, err := read(xbeCertRead, at)
	if err != nil || !ok {
		return 0, "", false, err
	}
	units := make([]uint16, 0, xbeTitleUnits)
	for i := range xbeTitleUnits {
		u := binary.LittleEndian.Uint16(cert[xbeTitleNameAt+2*i:])
		if u == 0 {
			break
		}
		units = append(units, u)
	}
	return binary.LittleEndian.Uint32(cert[xbeTitleIDAt:]), strings.TrimSpace(string(utf16.Decode(units))), true, nil
}
