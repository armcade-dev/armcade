package systems

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// N3DSID is the Nintendo 3DS (ES-DE's folder name).
const N3DSID ID = "n3ds"

// N3DS recognises Nintendo 3DS games by their headers, not their names: a cartridge dump (NCSD, whose partition 0 is
// the game's NCCH), an executable (NCCH), homebrew (3DSX) and Azahar's zstd-compressed forms (Z3DS). The identity is
// the program ID ("n3ds:0004000000030800"); homebrew has none. A CIA is not a match: it is installed, not booted.
type N3DS struct{}

func (N3DS) ID() ID { return N3DSID }
func (N3DS) Extensions() []string {
	return []string{".3ds", ".cci", ".cxi", ".app", ".3dsx", ".zcci", ".zcxi", ".z3dsx"}
}

const (
	n3dsUnit        = 0x200   // media unit: NCSD offsets and sizes count in it
	n3dsMetadataMax = 1 << 16 // a Z3DS's metadata is under 1 KiB in practice
	ncchNoCrypto    = 0x04    // flags[7] bit: decrypted content
)

func (N3DS) Match(r io.ReaderAt, size int64, path string) (File, bool, error) {
	var id uint64
	var ok bool
	var err error
	switch strings.ToLower(filepath.Ext(path)) {
	case ".3ds", ".cci":
		var h ncchHeader
		h, ok = readNCSD(r, size)
		id = h.programID
	case ".cxi", ".app":
		var h ncchHeader
		h, ok = readNCCH(r, 0, size)
		id = h.programID
	case ".3dsx":
		ok = hasMagic(r, 0, "3DSX")
	default: // .zcci, .zcxi, .z3dsx
		id, ok, err = z3dsProgramID(r, size)
	}
	if err != nil || !ok {
		return File{}, false, err
	}
	f := File{Path: path, System: N3DSID, Kind: KindGame}
	if id != 0 {
		f.Identity = identity(N3DSID, fmt.Sprintf("%016X", id))
	}
	return f, true, nil
}

func hasMagic(r io.ReaderAt, at int64, magic string) bool {
	b := make([]byte, len(magic))
	_, err := r.ReadAt(b, at)
	return err == nil && string(b) == magic
}

// ncchHeader holds what recognition reads of an NCCH header.
type ncchHeader struct {
	programID uint64
	decrypted bool
}

// readNCCH reads the NCCH header at offset at; ok is false when the file ends first or the magic is another.
func readNCCH(r io.ReaderAt, at, size int64) (ncchHeader, bool) {
	b := make([]byte, 0x190)
	if at < 0 || at+int64(len(b)) > size {
		return ncchHeader{}, false
	}
	if _, err := r.ReadAt(b, at); err != nil || string(b[0x100:0x104]) != "NCCH" {
		return ncchHeader{}, false
	}
	return ncchHeader{
		programID: binary.LittleEndian.Uint64(b[0x118:]),
		decrypted: b[0x188+7]&ncchNoCrypto != 0,
	}, true
}

// readNCSD reads the NCCH of an NCSD's partition 0. A partition that is empty or starts past the end of the file (a
// truncated or corrupt dump) is no game.
func readNCSD(r io.ReaderAt, size int64) (ncchHeader, bool) {
	b := make([]byte, 0x128)
	if size < int64(len(b)) {
		return ncchHeader{}, false
	}
	if _, err := r.ReadAt(b, 0); err != nil || string(b[0x100:0x104]) != "NCSD" {
		return ncchHeader{}, false
	}
	offset := int64(binary.LittleEndian.Uint32(b[0x120:])) * n3dsUnit
	if binary.LittleEndian.Uint32(b[0x124:]) == 0 || offset == 0 {
		return ncchHeader{}, false
	}
	return readNCCH(r, offset, size)
}

// z3dsProgramID recognises a Z3DS of a game or homebrew, and reads the program ID of its metadata's titleinfo (the
// compressed content is not needed); 0 when there is none or the metadata is malformed.
func z3dsProgramID(r io.ReaderAt, size int64) (uint64, bool, error) {
	h := make([]byte, 0x10)
	if size < int64(len(h)) {
		return 0, false, nil
	}
	if _, err := r.ReadAt(h, 0); err != nil || string(h[:4]) != "Z3DS" {
		return 0, false, nil
	}
	switch string(h[4:8]) {
	case "NCSD", "NCCH", "3DSX":
	default:
		return 0, false, nil // CIA\0 or unknown
	}
	at := int64(binary.LittleEndian.Uint16(h[0xA:]))
	n := min(int64(binary.LittleEndian.Uint32(h[0xC:])), n3dsMetadataMax)
	if n == 0 || at+n > size {
		return 0, true, nil
	}
	meta := make([]byte, n)
	if _, err := r.ReadAt(meta, at); err != nil && !errors.Is(err, io.EOF) {
		return 0, false, err
	}
	return titleInfoProgramID(meta), true, nil
}

// titleInfoProgramID walks a Z3DS metadata (a version byte, then items: type, name length, data length u16, name,
// data; type 0 ends) and returns the program ID that opens the "titleinfo" item. A malformed list ends the walk.
func titleInfoProgramID(meta []byte) uint64 {
	if len(meta) < 1 {
		return 0
	}
	rest := meta[1:]
	for len(rest) >= 4 && rest[0] != 0 {
		nameLen, dataLen := int(rest[1]), int(binary.LittleEndian.Uint16(rest[2:]))
		if 4+nameLen+dataLen > len(rest) {
			return 0
		}
		name, data := rest[4:4+nameLen], rest[4+nameLen:4+nameLen+dataLen]
		if string(name) == "titleinfo" && len(data) >= 8 {
			return binary.LittleEndian.Uint64(data)
		}
		rest = rest[4+nameLen+dataLen:]
	}
	return 0
}

// N3DSEncrypted reports whether the file at path is an NCSD or NCCH whose NCCH is encrypted (NoCrypto unset): Azahar
// stops on it with a dialog a pad cannot answer. Anything else, an unreadable file included, is false.
func N3DSEncrypted(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }() // read only
	info, err := f.Stat()
	if err != nil {
		return false
	}
	h, ok := readNCCH(f, 0, info.Size())
	if !ok {
		h, ok = readNCSD(f, info.Size())
	}
	return ok && !h.decrypted
}
