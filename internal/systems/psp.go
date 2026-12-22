package systems

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"github.com/armcade-dev/armcade/internal/iso9660"
)

// PSPID is the PlayStation Portable.
const PSPID ID = "psp"

// PSP recognises PSP UMD games: an ISO 9660 image of a "PSP GAME" disc, plain, in a CSO (package cso) or in a CHD
// (package chd). The identity is the DISC_ID of its PSP_GAME/PARAM.SFO ("psp:ULUS10041"), as PPSSPP names games.
//
// It recognises DLC too: a folder as the PSP keeps one on its memory stick, PSP/GAME/<ID>/, said to be DLC by the
// PARAM.PBP in it (a PSN game or update has an EBOOT.PBP or PBOOT.PBP instead), whose DISC_ID names its game. A
// game's DLC packs share that folder, so one folder holds all of them.
type PSP struct{}

func (PSP) ID() ID               { return PSPID }
func (PSP) Extensions() []string { return []string{".iso", ".cso", ".chd"} }

// Markers: a DLC folder's PARAM.PBP.
func (PSP) Markers() []string { return []string{pspDLCMarker} }

// NotWith: a PSN game, which shares its folder with its DLC. Taken for DLC, it would be removed as such.
func (PSP) NotWith() []string { return []string{"EBOOT.PBP"} }

const pspDLCMarker = "PARAM.PBP"

// Match reads a DLC folder's PARAM.PBP (its marker; path is the folder), or a UMD image.
func (PSP) Match(r io.ReaderAt, size int64, path string) (File, bool, error) {
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return matchPSPDLC(r, size, path)
	}
	return matchImage(r, path, matchPSP)
}

// matchPSP is Match of the disc r, the image at path.
func matchPSP(r io.ReaderAt, path string) (File, bool, error) {
	im, err := iso9660.Open(r)
	if errors.Is(err, iso9660.ErrFormat) || (err == nil && im.SystemID != "PSP GAME") {
		return File{}, false, nil
	}
	if err != nil {
		return File{}, false, err
	}
	sfo, ok, err := readSmall(im, "PSP_GAME/PARAM.SFO", 1<<16)
	if err != nil || !ok {
		return File{}, false, err // without one, a UMD that is not a game (a video one)
	}
	f := File{Path: path, System: PSPID, Kind: KindGame}
	if id := paramSFO(sfo)["DISC_ID"]; pspDiscID.MatchString(id) {
		f.Identity = identity(PSPID, id)
	}
	return f, true, nil
}

// pspDiscID is a PSP game's DISC_ID: four letters, then five digits ("ULUS10041").
var pspDiscID = regexp.MustCompile(`^[A-Z]{4}\d{5}$`)

// pbpHeader is a PBP's: "\0PBP", a version, then the offsets of its eight files, PARAM.SFO first and ICON0.PNG,
// where PARAM.SFO ends, next.
const pbpHeader = 8 + 8*4

// pspSFOMax bounds a PARAM.SFO: about 1 KiB.
const pspSFOMax = 1 << 16

// matchPSPDLC recognises the DLC folder at path by its PARAM.PBP, whose PARAM.SFO's DISC_ID is its game's; when it
// has none, the folder's name, which the game opens it by, says it. A PBP that is none, or names no game, is not
// one.
func matchPSPDLC(r io.ReaderAt, size int64, path string) (File, bool, error) {
	header := make([]byte, pbpHeader)
	if _, err := r.ReadAt(header, 0); err != nil || string(header[:4]) != "\x00PBP" {
		return File{}, false, nil //nolint:nilerr // shorter than a PBP header: not one
	}
	from, to := int64(binary.LittleEndian.Uint32(header[8:])), int64(binary.LittleEndian.Uint32(header[12:]))
	if from < pbpHeader || to <= from || to > size || to-from > pspSFOMax {
		return File{}, false, nil
	}
	sfo := make([]byte, to-from)
	if _, err := r.ReadAt(sfo, from); err != nil {
		return File{}, false, err
	}
	values := paramSFO(sfo)
	id := values["DISC_ID"]
	if !pspDiscID.MatchString(id) {
		if id = PSPDLCName(path); id == "" {
			return File{}, false, nil
		}
	}
	return File{Path: path, System: PSPID, Kind: KindDLC, Base: identity(PSPID, id), Title: sfoTitle(values)}, true, nil
}

// PSPDLCName returns the game ID a DLC folder's name starts with ("ULUS10418"), which the game finds it by on the
// memory stick; "" when it starts with none.
func PSPDLCName(path string) string {
	name := filepath.Base(path)
	if len(name) < 9 || !pspDiscID.MatchString(name[:9]) {
		return ""
	}
	return name[:9]
}

// PSPNameKind returns the kind, and its game's identity, that the name of a PSP folder tells, for listings that
// open nothing: a folder of a PSP marker is DLC, whose name starts with its game's ID when it is as on the memory
// stick.
func PSPNameKind(path string) (kind Kind, base string) {
	if id := PSPDLCName(path); id != "" {
		return KindDLC, identity(PSPID, id)
	}
	return KindDLC, ""
}

// PARAM.SFO value formats that are text: NUL-terminated UTF-8, and UTF-8 without one; 0x0404 is an integer.
const (
	sfoText    = 0x0204
	sfoTextRaw = 0x0004
)

// paramSFO returns the text values of a PARAM.SFO (PSF): a header, an index of entries, a key table and a data
// table. Entries out of bounds or not text are left out.
func paramSFO(b []byte) map[string]string {
	values := map[string]string{}
	if len(b) < 20 || string(b[:4]) != "\x00PSF" {
		return values
	}
	keys, data := binary.LittleEndian.Uint32(b[8:]), binary.LittleEndian.Uint32(b[12:])
	n := binary.LittleEndian.Uint32(b[16:])
	for i := range n {
		e := 20 + int(i)*16
		if e+16 > len(b) {
			break
		}
		keyAt := int(keys) + int(binary.LittleEndian.Uint16(b[e:]))
		format := binary.LittleEndian.Uint16(b[e+2:])
		size := int(binary.LittleEndian.Uint32(b[e+4:]))
		at := int(data) + int(binary.LittleEndian.Uint32(b[e+12:]))
		if (format != sfoText && format != sfoTextRaw) || keyAt >= len(b) || at < 0 || size < 0 || at+size > len(b) {
			continue // not UTF-8 text (an integer), or out of bounds
		}
		key, _, _ := bytes.Cut(b[keyAt:], []byte{0})
		value, _, _ := bytes.Cut(b[at:at+size], []byte{0})
		values[string(key)] = string(value)
	}
	return values
}
