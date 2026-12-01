package systems

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/armcade-dev/armcade/internal/chd"
	"github.com/armcade-dev/armcade/internal/cso"
	"github.com/armcade-dev/armcade/internal/iso9660"
)

// PSPID is the PlayStation Portable.
const PSPID ID = "psp"

// PSP recognises PSP UMD games: an ISO 9660 image of a "PSP GAME" disc, plain, in a CSO (package cso) or in a CHD
// (package chd). The identity is the DISC_ID of its PSP_GAME/PARAM.SFO ("psp:ULUS10041"), as PPSSPP names games.
type PSP struct{}

func (PSP) ID() ID               { return PSPID }
func (PSP) Extensions() []string { return []string{".iso", ".cso", ".chd"} }

func (PSP) Match(r io.ReaderAt, _ int64, path string) (File, bool, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".chd":
		d, err := chd.Open(path)
		if errors.Is(err, chd.ErrFormat) {
			return File{}, false, nil
		}
		if err != nil {
			return File{}, false, err
		}
		defer d.Close()
		r = d
	case ".cso":
		im, err := cso.Open(r)
		if errors.Is(err, cso.ErrFormat) {
			return File{}, false, nil
		}
		if err != nil {
			return File{}, false, err
		}
		r = im
	}
	im, err := iso9660.Open(r)
	if errors.Is(err, iso9660.ErrFormat) || (err == nil && im.SystemID != "PSP GAME") {
		return File{}, false, nil
	}
	if err != nil {
		return File{}, false, err
	}
	sfo, err := im.ReadFile("PSP_GAME/PARAM.SFO", 1<<16)
	switch {
	case errors.Is(err, fs.ErrNotExist) || errors.Is(err, iso9660.ErrFormat):
		return File{}, false, nil // a UMD that is not a game (a video one)
	case err != nil:
		return File{}, false, err
	}
	f := File{Path: path, System: PSPID, Kind: KindGame}
	if id := paramSFO(sfo)["DISC_ID"]; pspDiscID.MatchString(id) {
		f.Identity = identity(PSPID, id)
	}
	return f, true, nil
}

// pspDiscID is a PSP game's DISC_ID: four letters, then five digits ("ULUS10041").
var pspDiscID = regexp.MustCompile(`^[A-Z]{4}\d{5}$`)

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
