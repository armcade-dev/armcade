package systems

import (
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

	"github.com/armcade-dev/armcade/internal/switchfs"
)

// SwitchID is the Nintendo Switch.
const SwitchID ID = "switch"

// Switch recognises Nintendo Switch NSP and XCI files, their compressed NSZ and XCZ forms, and NUP files holding a
// Switch game (see matchNUP).
//
// Title IDs tell games, updates and DLC apart: a game ends in 000, its update is the game's ID | 0x800, its DLC
// are the game's ID + 0x1000 + n.
type Switch struct {
	// HeaderKey decrypts NCA headers, to read the title ID of files that carry it nowhere else: an XCI, an NSP
	// without ticket nor plain metadata. Nil without prod.keys: such files are then identified by name only.
	HeaderKey *switchfs.HeaderKey
}

const xciMagicOffset = 0x100

var bracketTitleID = regexp.MustCompile(`\[(0100[0-9A-Fa-f]{12})\]`)

func (Switch) ID() ID { return SwitchID }

func (Switch) Extensions() []string { return []string{".nsp", ".nsz", ".xci", ".xcz", nupExt} }

func (Switch) Formats() []Format {
	return []Format{FormatNSP, FormatNSZ, FormatXCI, FormatXCZ, FormatNUP}
}

// Match tells the container by its content, whatever the file is named (a PFS0, an XCI's header, a NUP file), and
// reads the title ID from, in order: a ticket's name, the plain content metadata (.cnmt.xml), the encrypted header
// of the metadata NCA (with HeaderKey), the file name.
func (s Switch) Match(r io.ReaderAt, size int64, path string) (File, bool, error) {
	entries, format, err := switchContainer(r, size)
	if err != nil {
		return File{}, false, err
	}
	if format == "" {
		return File{}, false, nil
	}
	if format == FormatNUP {
		return matchNUP(SwitchID, r, size, path)
	}

	titleID, known := ticketTitleID(entries)
	if !known {
		if titleID, known, err = cnmtTitleID(r, entries); err != nil {
			return File{}, false, err
		}
	}
	if !known && s.HeaderKey != nil {
		if titleID, known, err = metaTitleID(r, entries, *s.HeaderKey); err != nil {
			return File{}, false, err
		}
	}
	if !known {
		titleID, known = fileNameTitleID(path)
	}

	f := File{Path: path, System: SwitchID, Kind: KindGame, Format: format}
	if known {
		kind, base := titleKind(titleID)
		f.Kind, f.Identity = kind, switchIdentity(titleID)
		if kind != KindGame {
			f.Base = switchIdentity(base)
			if f.Version, err = cnmtVersion(r, entries, titleID); err != nil {
				return File{}, false, err
			}
		}
	}
	return f, true, nil
}

// switchContainer tells which container r is by its magic, and returns the files it holds: "" for none of them, a
// cut-off PFS0 included; no files for a NUP file, read by matchNUP, nor for an XCI whose partitions cannot be read,
// which only costs the title ID. A container holding compressed content (an entry named .ncz) is the compressed
// format: one whose index cannot be read is taken for the plain one.
func switchContainer(r io.ReaderAt, size int64) ([]switchfs.Entry, Format, error) {
	magic := make([]byte, 4)
	if ok, err := readAt(r, magic, 0); err != nil {
		return nil, "", err
	} else if ok && string(magic) == "PFS0" {
		entries, err := switchfs.ReadPFS0(r, size)
		if err != nil {
			return nil, "", ignoreFormat(err)
		}
		return entries, compressedOr(entries, FormatNSZ, FormatNSP), nil
	} else if ok && string(magic[:3]) == "NUP" {
		return nil, FormatNUP, nil
	}
	if ok, err := readAt(r, magic, xciMagicOffset); !ok || string(magic) != "HEAD" {
		return nil, "", err
	}
	entries, err := switchfs.ReadXCI(r, size)
	if err != nil && !errors.Is(err, switchfs.ErrFormat) {
		return nil, "", err
	}
	return entries, compressedOr(entries, FormatXCZ, FormatXCI), nil
}

// compressedOr returns compressed when entries hold compressed content (.ncz), else plain.
func compressedOr(entries []switchfs.Entry, compressed, plain Format) Format {
	for _, e := range entries {
		if strings.HasSuffix(strings.ToLower(e.Name), ".ncz") {
			return compressed
		}
	}
	return plain
}

// ignoreFormat turns a format mismatch into "not this system's file"; I/O errors stay errors.
func ignoreFormat(err error) error {
	if errors.Is(err, switchfs.ErrFormat) {
		return nil
	}
	return err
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
	return identity(SwitchID, fmt.Sprintf("%016X", titleID))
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
// (8 bytes) followed by the key generation (8 bytes), in hex.
func ticketTitleID(entries []switchfs.Entry) (uint64, bool) {
	var ids []uint64
	for _, e := range entries {
		name, isTicket := strings.CutSuffix(strings.ToLower(e.Name), ".tik")
		rightsID, err := hex.DecodeString(name)
		if isTicket && err == nil && len(rightsID) == 16 {
			ids = append(ids, binary.BigEndian.Uint64(rightsID))
		}
	}
	return pickTitle(ids)
}

// pickTitle returns the title of a file from the IDs it holds: in a bundle (game + update + DLC) the game wins,
// else the first one.
func pickTitle(ids []uint64) (uint64, bool) {
	for _, id := range ids {
		if kind, _ := titleKind(id); kind == KindGame {
			return id, true
		}
	}
	if len(ids) == 0 {
		return 0, false
	}
	return ids[0], true
}

// cnmtMaxSize bounds the content metadata read: a real .cnmt.xml is a few KB.
const cnmtMaxSize = 1 << 16

// contentMeta is what a plain-text content metadata (.cnmt.xml) says of its title.
type contentMeta struct {
	titleID uint64
	version *int // nil when it gives none
}

// cnmtMetas reads the plain-text content metadata many NSPs carry; one that cannot be parsed is left out.
func cnmtMetas(r io.ReaderAt, entries []switchfs.Entry) ([]contentMeta, error) {
	var metas []contentMeta
	for _, e := range entries {
		if !strings.HasSuffix(strings.ToLower(e.Name), ".cnmt.xml") || e.Size > cnmtMaxSize {
			continue
		}
		data := make([]byte, e.Size)
		if read, err := readAt(r, data, e.Offset); !read {
			return nil, err
		}
		var meta struct {
			ID      string `xml:"Id"`
			Version string `xml:"Version"`
		}
		if xml.Unmarshal(data, &meta) != nil {
			continue
		}
		titleID, err := strconv.ParseUint(strings.TrimPrefix(strings.ToLower(meta.ID), "0x"), 16, 64)
		if err != nil {
			continue
		}
		m := contentMeta{titleID: titleID}
		if v, err := strconv.ParseUint(strings.TrimSpace(meta.Version), 10, 32); err == nil {
			version := int(v)
			m.version = &version
		}
		metas = append(metas, m)
	}
	return metas, nil
}

// cnmtTitleID reads the title ID from the plain-text content metadata, for NSPs without a ticket (titles that need
// none).
func cnmtTitleID(r io.ReaderAt, entries []switchfs.Entry) (uint64, bool, error) {
	metas, err := cnmtMetas(r, entries)
	if err != nil {
		return 0, false, err
	}
	ids := make([]uint64, 0, len(metas))
	for _, m := range metas {
		ids = append(ids, m.titleID)
	}
	id, ok := pickTitle(ids)
	return id, ok, nil
}

// cnmtVersion reads titleID's version from the plain-text content metadata: what orders a title's updates, which
// file names do not always say. Nil when no metadata gives it.
func cnmtVersion(r io.ReaderAt, entries []switchfs.Entry, titleID uint64) (*int, error) {
	metas, err := cnmtMetas(r, entries)
	if err != nil {
		return nil, err
	}
	for _, m := range metas {
		if m.titleID == titleID {
			return m.version, nil
		}
	}
	return nil, nil
}

// metaTitleID reads the title ID from the encrypted header of the content metadata NCAs (*.cnmt.nca, or .ncz in a
// compressed dump, which keeps the header as is).
func metaTitleID(r io.ReaderAt, entries []switchfs.Entry, key switchfs.HeaderKey) (uint64, bool, error) {
	var ids []uint64
	for _, e := range entries {
		name := strings.ToLower(e.Name)
		if !strings.HasSuffix(name, ".cnmt.nca") && !strings.HasSuffix(name, ".cnmt.ncz") {
			continue
		}
		h, err := switchfs.ReadNCAHeader(r, e.Offset, key)
		if errors.Is(err, switchfs.ErrFormat) {
			continue
		}
		if err != nil {
			return 0, false, err
		}
		if h.ContentType == switchfs.Meta {
			ids = append(ids, h.ProgramID)
		}
	}
	id, ok := pickTitle(ids)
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

// SwitchNameKind returns the kind, and an update's or DLC's base identity, that a Switch file's name tells by its
// bracketed title ID, for listings that open nothing; KindGame when the name tells none, and for a NUP file, whose
// packages alone tell.
func SwitchNameKind(path string) (kind Kind, base string) {
	id, ok := fileNameTitleID(path)
	if !ok || strings.EqualFold(filepath.Ext(path), nupExt) {
		return KindGame, ""
	}
	if kind, baseID := titleKind(id); kind != KindGame {
		return kind, switchIdentity(baseID)
	}
	return KindGame, ""
}
