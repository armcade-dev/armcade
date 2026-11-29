package systems

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"encoding/xml"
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
		entries, ok, err := pfs0Entries(r, size)
		if !ok {
			return File{}, false, err
		}
		if titleID, known = ticketTitleID(entries); !known {
			if titleID, known, err = cnmtTitleID(r, entries); err != nil {
				return File{}, false, err
			}
		}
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

// pfs0Entry is a file inside a PFS0 container: its name, and where its data is in the container.
type pfs0Entry struct {
	name         string
	offset, size int64
}

// pfs0Entries returns the files inside a PFS0 container, or ok=false when r is not one.
func pfs0Entries(r io.ReaderAt, size int64) (entries []pfs0Entry, ok bool, err error) {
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
		entry := table[i*pfs0EntrySize:]
		nameOffset := int64(binary.LittleEndian.Uint32(entry[16:]))
		if nameOffset >= int64(len(nameTable)) {
			return nil, false, nil
		}
		name, _, _ := bytes.Cut(nameTable[nameOffset:], []byte{0})
		entries = append(entries, pfs0Entry{
			name:   string(name),
			offset: tableEnd + int64(binary.LittleEndian.Uint64(entry[0:])),
			size:   int64(binary.LittleEndian.Uint64(entry[8:])),
		})
	}
	return entries, true, nil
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
func ticketTitleID(entries []pfs0Entry) (id uint64, ok bool) {
	for _, e := range entries {
		name, isTicket := strings.CutSuffix(strings.ToLower(e.name), ".tik")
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

// cnmtMaxSize bounds the content metadata read: a real .cnmt.xml is a few KB.
const cnmtMaxSize = 1 << 16

// cnmtTitleID reads the title ID from the plain-text content metadata (.cnmt.xml) many NSPs carry, for those
// without a ticket (titles that need none). In a bundle the game wins, as for tickets.
func cnmtTitleID(r io.ReaderAt, entries []pfs0Entry) (id uint64, ok bool, err error) {
	for _, e := range entries {
		if !strings.HasSuffix(strings.ToLower(e.name), ".cnmt.xml") || e.size > cnmtMaxSize {
			continue
		}
		data := make([]byte, e.size)
		if read, err := readAt(r, data, e.offset); !read {
			return 0, false, err
		}
		var meta struct {
			ID string `xml:"Id"`
		}
		if xml.Unmarshal(data, &meta) != nil {
			continue
		}
		titleID, err := strconv.ParseUint(strings.TrimPrefix(strings.ToLower(meta.ID), "0x"), 16, 64)
		if err != nil {
			continue
		}
		if kind, _ := titleKind(titleID); kind == KindGame {
			return titleID, true, nil
		}
		if !ok {
			id, ok = titleID, true
		}
	}
	return id, ok, nil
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
