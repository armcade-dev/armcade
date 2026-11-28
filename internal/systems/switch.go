package systems

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// SwitchID is the Nintendo Switch.
const SwitchID ID = "switch"

// Switch recognises Nintendo Switch NSP (PFS0) and XCI files.
//
// Title IDs tell games, updates and DLC apart: a game ends in 000, its update is the game's ID | 0x800, its DLC
// are the game's ID + 0x1000 + n.
type Switch struct{}

const (
	pfs0HeaderSize = 0x10
	pfs0EntrySize  = 0x18
	pfs0MaxFiles   = 0x1000  // sanity limit: real NSPs hold a handful of files
	pfs0MaxStrings = 1 << 20 // sanity limit for the name table
	xciMagicOffset = 0x100
)

// A title ID in brackets, as dump tools name files: "Game [0100152000022000][v0].nsp".
var bracketTitleID = regexp.MustCompile(`\[(0100[0-9A-Fa-f]{12})\]`)

func (Switch) ID() ID { return SwitchID }

func (Switch) Extensions() []string { return []string{".nsp", ".xci"} }

func (s Switch) Match(r io.ReaderAt, size int64, path string) (File, bool, error) {
	var titleID string
	switch strings.ToLower(filepath.Ext(path)) {
	case ".nsp":
		names, ok, err := pfs0Names(r, size)
		if err != nil || !ok {
			return File{}, false, err
		}
		titleID = ticketTitleID(names)
	case ".xci":
		magic := make([]byte, 4)
		if ok, err := readAt(r, magic, xciMagicOffset); !ok || string(magic) != "HEAD" {
			return File{}, false, err
		}
	default:
		return File{}, false, nil
	}
	if titleID == "" {
		titleID = fileNameTitleID(path)
	}
	return s.file(path, titleID), true, nil
}

// file builds the File for a title ID ("" when unknown: treated as a game without identity).
func (s Switch) file(path, titleID string) File {
	f := File{Path: path, System: s.ID(), Kind: KindGame}
	id, err := strconv.ParseUint(titleID, 16, 64)
	if titleID == "" || err != nil {
		return f
	}
	f.Identity = s.identity(id)
	switch low := id & 0xFFF; {
	case low == 0x800:
		f.Kind, f.Base = KindUpdate, s.identity(id&^0x800)
	case low != 0:
		f.Kind, f.Base = KindDLC, s.identity(id&^0xFFF-0x1000)
	}
	return f
}

func (s Switch) identity(titleID uint64) string {
	return fmt.Sprintf("%s:%016X", s.ID(), titleID)
}

// pfs0Names returns the file names inside a PFS0 container, or ok=false when r is not one.
func pfs0Names(r io.ReaderAt, size int64) (names []string, ok bool, err error) {
	header := make([]byte, pfs0HeaderSize)
	if ok, err := readAt(r, header, 0); !ok || string(header[:4]) != "PFS0" {
		return nil, false, err
	}
	count := int64(binary.LittleEndian.Uint32(header[4:]))
	stringsSize := int64(binary.LittleEndian.Uint32(header[8:]))
	tableEnd := pfs0HeaderSize + count*pfs0EntrySize + stringsSize
	if count == 0 || count > pfs0MaxFiles || stringsSize > pfs0MaxStrings || tableEnd > size {
		return nil, false, nil
	}

	table := make([]byte, tableEnd-pfs0HeaderSize)
	if ok, err := readAt(r, table, pfs0HeaderSize); !ok {
		return nil, false, err
	}
	nameTable := table[count*pfs0EntrySize:]
	for i := range count {
		offset := int64(binary.LittleEndian.Uint32(table[i*pfs0EntrySize+16:]))
		if offset >= int64(len(nameTable)) {
			return nil, false, nil
		}
		name, _, _ := bytes.Cut(nameTable[offset:], []byte{0})
		names = append(names, string(name))
	}
	return names, true, nil
}

// readAt fills buf from r at off. A short read means the file is not what was expected (ok=false, no error);
// any other failure is a real I/O error.
func readAt(r io.ReaderAt, buf []byte, off int64) (ok bool, err error) {
	_, err = r.ReadAt(buf, off)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return false, nil
	}
	return false, err
}

// ticketTitleID reads the title ID from the tickets' names: a rights ID is the title ID (16 hex) + key
// generation. In a bundle (game + update + DLC) the base game's ticket wins.
func ticketTitleID(names []string) string {
	first := ""
	for _, n := range names {
		rightsID, ok := strings.CutSuffix(strings.ToLower(n), ".tik")
		if !ok || len(rightsID) != 32 || !isHex(rightsID) {
			continue
		}
		id := strings.ToUpper(rightsID[:16])
		if strings.HasSuffix(id, "000") {
			return id
		}
		if first == "" {
			first = id
		}
	}
	return first
}

func fileNameTitleID(path string) string {
	m := bracketTitleID.FindStringSubmatch(filepath.Base(path))
	if m == nil {
		return ""
	}
	return strings.ToUpper(m[1])
}

// isHex reports whether s holds only lowercase hex digits.
func isHex(s string) bool {
	return strings.Trim(s, "0123456789abcdef") == ""
}
