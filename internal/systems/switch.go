package systems

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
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

var bracketTitleID = regexp.MustCompile(`\[(0100[0-9A-Fa-f]{12})\]`)

func (Switch) ID() ID { return SwitchID }

func (Switch) Extensions() []string { return []string{".nsp", ".xci"} }

func (Switch) Match(r io.ReaderAt, size int64, path string) (File, bool, error) {
	var titleID uint64
	var known bool
	switch strings.ToLower(filepath.Ext(path)) {
	case ".nsp":
		names, ok, err := pfs0Names(r, size)
		if !ok {
			return File{}, false, err
		}
		titleID, known = ticketTitleID(names)
	case ".xci":
		magic := make([]byte, 4)
		if ok, err := readAt(r, magic, xciMagicOffset); !ok || string(magic) != "HEAD" {
			return File{}, false, err
		}
	default:
		return File{}, false, nil
	}
	if !known {
		titleID, known = fileNameTitleID(path)
	}

	f := File{Path: path, System: SwitchID, Kind: KindGame}
	if known {
		kind, base := titleKind(titleID)
		f.Kind, f.Identity = kind, switchIdentity(titleID)
		if kind != KindGame {
			f.Base = switchIdentity(base)
		}
	}
	return f, true, nil
}

// titleKind tells a title ID's role and, for an update or DLC, the title ID of its game.
func titleKind(id uint64) (kind Kind, base uint64) {
	switch id & 0xFFF {
	case 0:
		return KindGame, id
	case 0x800:
		return KindUpdate, id &^ 0x800
	default:
		return KindDLC, id&^0xFFF - 0x1000
	}
}

func switchIdentity(titleID uint64) string {
	return fmt.Sprintf("%s:%016X", SwitchID, titleID)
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

// ticketTitleID reads the title ID from the tickets' names: a ticket is named after its rights ID, the title ID
// (8 bytes) followed by the key generation (8 bytes), in hex. In a bundle (game + update + DLC) the game wins.
func ticketTitleID(names []string) (id uint64, ok bool) {
	for _, n := range names {
		name, isTicket := strings.CutSuffix(strings.ToLower(n), ".tik")
		rightsID, err := hex.DecodeString(name)
		if !isTicket || err != nil || len(rightsID) != 16 {
			continue
		}
		titleID := binary.BigEndian.Uint64(rightsID)
		if kind, _ := titleKind(titleID); kind == KindGame {
			return titleID, true
		}
		if !ok {
			id, ok = titleID, true
		}
	}
	return id, ok
}

// fileNameTitleID reads a title ID in brackets, as dump tools name files: "Game [0100152000022000][v0].nsp".
func fileNameTitleID(path string) (uint64, bool) {
	m := bracketTitleID.FindStringSubmatch(filepath.Base(path))
	if m == nil {
		return 0, false
	}
	id, err := strconv.ParseUint(m[1], 16, 64)
	return id, err == nil
}
