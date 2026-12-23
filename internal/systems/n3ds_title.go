package systems

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// A 3DS update or DLC is a title of its own, installed beside its game's: on a 3DS, and in Azahar, under the SD
// card's title/<high>/<low>/, its TMD (title metadata: its ID, version and the list of its contents) in content/
// and each content an .app named by its ID. It is shipped as a CIA, the installer holding that TMD and those
// contents. Armcade reads both: the CIA as found next to a game, and the installed folder, what games copy makes of
// a CIA (N3DSUnpack) and what Azahar reads, through a link, from updates.dir.

// 3DS title ID highs: a title's kind, and how an update or DLC names its game (the same low half).
const (
	n3dsHighGame   = 0x00040000
	n3dsHighUpdate = 0x0004000E
	n3dsHighDLC    = 0x0004008C
)

// N3DSTMDMarker is the TMD of an installed update or DLC, as Azahar writes it: the folder's marker.
const N3DSTMDMarker = "content/00000000.tmd"

const (
	ciaHeaderSize    = 0x2020
	ciaAlign         = 64
	tmdHeaderSize    = 0xC4
	tmdInfoRecords   = 64 * 0x24
	tmdChunkSize     = 0x30
	tmdEncrypted     = 0x0001 // content type: encrypted with the title key
	tmdOptional      = 0x4000 // content type: optional (DLC)
	n3dsTMDMax       = 1 << 20
	n3dsContentsMax  = 1 << 12
	n3dsNCCHHeader   = 0x200
	n3dsNCCHMagicOff = 0x100
)

// n3dsTitle is what a TMD says of a title, and for a CIA where each content is in it.
type n3dsTitle struct {
	id       uint64
	version  int
	tmd      []byte // the TMD as stored: what the installed folder holds as its marker
	contents []n3dsContent
}

// n3dsContent is a content of a title: the TMD's chunk record, and for a CIA where it is (offset 0, absent: a DLC
// CIA may leave some out).
type n3dsContent struct {
	id      uint32
	index   uint16
	typ     uint16
	size    int64
	offset  int64
	present bool
}

// kind returns what the title is, and its game's identity: an update or DLC by its ID's high half; any other
// title is a game.
func (t n3dsTitle) kind() (Kind, string) {
	base := identity(N3DSID, fmt.Sprintf("%016X", uint64(n3dsHighGame)<<32|t.id&0xFFFFFFFF))
	switch t.id >> 32 {
	case n3dsHighUpdate:
		return KindUpdate, base
	case n3dsHighDLC:
		return KindDLC, base
	}
	return KindGame, ""
}

// file returns the File of an update or DLC at path; ok is false for any other title.
func (t n3dsTitle) file(path string) (File, bool) {
	kind, base := t.kind()
	if kind == KindGame {
		return File{}, false
	}
	version := t.version
	return File{Path: path, System: N3DSID, Kind: kind, Identity: identity(N3DSID, fmt.Sprintf("%016X", t.id)),
		Base: base, Version: &version}, true
}

// tmdSignatureSize returns the bytes of a TMD's signature of type sigType, with its type and padding; 0 for a type
// that is none.
func tmdSignatureSize(sigType uint32) int {
	switch sigType {
	case 0x10000, 0x10003: // RSA-4096
		return 4 + 0x200 + 0x3C
	case 0x10001, 0x10004: // RSA-2048
		return 4 + 0x100 + 0x3C
	case 0x10002, 0x10005: // ECDSA
		return 4 + 0x3C + 0x40
	}
	return 0
}

// parseTMD reads a TMD; ok is false when b is none, or is cut short.
func parseTMD(b []byte) (n3dsTitle, bool) {
	if len(b) < 4 {
		return n3dsTitle{}, false
	}
	h := tmdSignatureSize(binary.BigEndian.Uint32(b))
	if h == 0 || len(b) < h+tmdHeaderSize {
		return n3dsTitle{}, false
	}
	count := int(binary.BigEndian.Uint16(b[h+0x9E:]))
	chunks := h + tmdHeaderSize + tmdInfoRecords
	end := chunks + count*tmdChunkSize
	if count == 0 || len(b) < end {
		return n3dsTitle{}, false
	}
	t := n3dsTitle{
		id:       binary.BigEndian.Uint64(b[h+0x4C:]),
		version:  int(binary.BigEndian.Uint16(b[h+0x9C:])),
		tmd:      b[:end],
		contents: make([]n3dsContent, count),
	}
	for i := range t.contents {
		c := b[chunks+i*tmdChunkSize:]
		t.contents[i] = n3dsContent{id: binary.BigEndian.Uint32(c), index: binary.BigEndian.Uint16(c[4:]),
			typ: binary.BigEndian.Uint16(c[6:]), size: int64(binary.BigEndian.Uint64(c[8:]))}
	}
	return t, true
}

func align(n, to int64) int64 { return (n + to - 1) / to * to }

// readCIA reads a CIA's header and TMD, and where each content is in it; ok is false when r holds no CIA, or one
// cut short.
func readCIA(r io.ReaderAt, size int64) (n3dsTitle, bool, error) {
	h := make([]byte, ciaHeaderSize)
	if size < int64(len(h)) {
		return n3dsTitle{}, false, nil
	}
	if ok, err := readAt(r, h, 0); !ok {
		return n3dsTitle{}, false, err
	}
	if binary.LittleEndian.Uint32(h) != ciaHeaderSize {
		return n3dsTitle{}, false, nil
	}
	certs, ticket := int64(binary.LittleEndian.Uint32(h[8:])), int64(binary.LittleEndian.Uint32(h[0xC:]))
	tmdSize := int64(binary.LittleEndian.Uint32(h[0x10:]))
	at := align(align(align(ciaHeaderSize, ciaAlign)+certs, ciaAlign)+ticket, ciaAlign)
	if tmdSize == 0 || tmdSize > n3dsTMDMax || at+tmdSize > size {
		return n3dsTitle{}, false, nil
	}
	b := make([]byte, tmdSize)
	if ok, err := readAt(r, b, at); !ok {
		return n3dsTitle{}, false, err
	}
	t, ok := parseTMD(b)
	if !ok || len(t.contents) > n3dsContentsMax {
		return n3dsTitle{}, false, nil
	}
	present := h[0x20:]
	offset := align(at+tmdSize, ciaAlign)
	for i := range t.contents {
		c := &t.contents[i]
		c.present = present[c.index>>3]&(0x80>>(c.index&7)) != 0
		if !c.present {
			continue
		}
		c.offset = offset
		offset += c.size
	}
	if offset > size {
		return n3dsTitle{}, false, nil // cut short
	}
	return t, true, nil
}

// encrypted reports whether a present content is encrypted: by its TMD's flag, or an NCCH without NoCrypto (a TMD
// whose flags were cleared over encrypted content). r holds the CIA.
func (t n3dsTitle) encrypted(r io.ReaderAt) bool {
	for _, c := range t.contents {
		if !c.present {
			continue
		}
		if c.typ&tmdEncrypted != 0 {
			return true
		}
		if c.size >= n3dsNCCHHeader && ncchEncrypted(r, c.offset) {
			return true
		}
	}
	return false
}

// ncchEncrypted reports whether r holds at offset an NCCH whose content is encrypted; false for anything else.
func ncchEncrypted(r io.ReaderAt, at int64) bool {
	b := make([]byte, n3dsNCCHHeader)
	if _, err := r.ReadAt(b, at); err != nil || string(b[n3dsNCCHMagicOff:n3dsNCCHMagicOff+4]) != "NCCH" {
		return false
	}
	return b[0x188+7]&ncchNoCrypto == 0
}

// installedPath returns where a content goes in a title's folder, as Azahar looks for it: content/<ID>.app, and a
// DLC's (its second content optional) in content/00000000/.
func (t n3dsTitle) installedPath(c n3dsContent) string {
	dir := "content"
	if len(t.contents) > 1 && t.contents[1].typ&tmdOptional != 0 {
		dir = filepath.Join(dir, "00000000")
	}
	return filepath.Join(dir, fmt.Sprintf("%08x.app", c.id))
}

// matchCIA recognises a CIA of a 3DS update or DLC. A CIA of a game is no match: Azahar runs no CIA, it installs
// them.
func matchCIA(r io.ReaderAt, size int64, path string) (File, bool, error) {
	t, ok, err := readCIA(r, size)
	if err != nil || !ok {
		return File{}, false, err
	}
	f, ok := t.file(path)
	return f, ok, nil
}

// matchN3DSTitleFolder recognises the installed folder at path of an update or DLC by its TMD, the marker r holds.
func matchN3DSTitleFolder(r io.ReaderAt, size int64, path string) (File, bool, error) {
	if size > n3dsTMDMax {
		return File{}, false, nil
	}
	b := make([]byte, size)
	if ok, err := readAt(r, b, 0); !ok {
		return File{}, false, err
	}
	t, ok := parseTMD(b)
	if !ok {
		return File{}, false, nil
	}
	f, ok := t.file(path)
	return f, ok, nil
}

// N3DSTitleDir returns where the installed title of a 3DS identity is under an SD card's title/ folder, as the 3DS
// and Azahar name it ("0004000e/00164800"); "" for an identity of none.
func N3DSTitleDir(identity string) string {
	id, ok := strings.CutPrefix(identity, string(N3DSID)+":")
	if !ok || len(id) != 16 {
		return ""
	}
	id = strings.ToLower(id)
	return filepath.Join(id[:8], id[8:])
}

// N3DSTitleUnpacked returns the name of the folder a CIA unpacks to: the CIA's without its extension.
func N3DSTitleUnpacked(path string) string {
	return strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
}

// N3DSUnpacksCIA reports whether a game of system and kind at path is an update's or DLC's CIA, which games copy
// and move unpack (N3DSUnpack).
func N3DSUnpacksCIA(system ID, kind Kind, path string) bool {
	return system == N3DSID && kind != KindGame && strings.EqualFold(filepath.Ext(path), ".cia")
}

// N3DSContentRange is one file of an installed title as it is cut from its CIA: Size bytes from Offset, written to
// Path, relative to the title's folder. Without Size, Data holds the file (its TMD).
type N3DSContentRange struct {
	Path   string
	Offset int64
	Size   int64
	Data   []byte
}

// N3DSUnpack returns the files of the title the CIA at path installs, as Azahar installs them: its TMD, as
// N3DSTMDMarker, then each content present. It refuses an encrypted CIA (game_encrypted): Azahar reads decrypted
// content only, and decrypting it is the user's.
func N3DSUnpack(path string) ([]N3DSContentRange, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }() // read only
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	t, ok, err := readCIA(f, info.Size())
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, unknown(path)
	}
	if t.encrypted(f) {
		return nil, N3DSEncryptedError(path)
	}
	out := []N3DSContentRange{{Path: N3DSTMDMarker, Data: t.tmd}}
	for _, c := range t.contents {
		if c.present {
			out = append(out, N3DSContentRange{Path: t.installedPath(c), Offset: c.offset, Size: c.size})
		}
	}
	return out, nil
}

// n3dsNameID is a 3DS update's or DLC's title ID in a file's name, as dump tools name them
// ("0004000E00164800 Pokemon Sun (v2.4.0).cia").
var n3dsNameID = regexp.MustCompile(`(?i)(?:^|[^0-9a-f])(0004000e|0004008c)([0-9a-f]{8})(?:[^0-9a-f]|$)`)

// N3DSNameKind returns the kind, and an update's or DLC's base identity, that a 3DS file's name tells by its title
// ID, for listings that open nothing; KindGame when the name tells none. An installed title's folder is never a
// game: without an ID in its name, its TMD (a few KiB) is read.
func N3DSNameKind(path string) (kind Kind, base string) {
	if m := n3dsNameID.FindStringSubmatch(filepath.Base(path)); m != nil {
		high, _ := strconv.ParseUint(m[1], 16, 32)
		low, _ := strconv.ParseUint(m[2], 16, 32)
		f, _ := n3dsTitle{id: high<<32 | low}.file(path)
		return f.Kind, f.Base
	}
	if b, err := os.ReadFile(filepath.Join(path, N3DSTMDMarker)); err == nil {
		if t, ok := parseTMD(b); ok {
			if f, ok := t.file(path); ok {
				return f.Kind, f.Base
			}
		}
	}
	return KindGame, ""
}
