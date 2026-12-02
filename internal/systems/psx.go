package systems

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/armcade-dev/armcade/internal/chd"
	"github.com/armcade-dev/armcade/internal/cue"
	"github.com/armcade-dev/armcade/internal/iso9660"
)

// PSXID is the PlayStation, by ES-DE's folder name.
const PSXID ID = "psx"

// PSX recognises PlayStation discs: an ISO 9660 image of a "PLAYSTATION" disc whose SYSTEM.CNF boots with BOOT (PS2
// discs say BOOT2), or with no SYSTEM.CNF but a PSX.EXE (early games), as a BIN/CUE (the .cue, package cue), a CHD
// (package chd) or a plain ISO. The identity is the disc's serial ("psx:SCUS-94426"), as DuckStation names games.
type PSX struct{}

func (PSX) ID() ID               { return PSXID }
func (PSX) Extensions() []string { return []string{".cue", ".chd", ".iso"} }

var boot = regexp.MustCompile(`(?m)^\s*BOOT\s*=\s*(\S+)`)

func (PSX) Match(r io.ReaderAt, _ int64, path string) (File, bool, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".cue":
		d, err := cue.Open(path)
		if errors.Is(err, cue.ErrFormat) {
			return File{}, false, nil
		}
		if err != nil {
			return File{}, false, err
		}
		defer d.Close()
		r = d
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
	}
	im, err := iso9660.Open(r)
	if errors.Is(err, iso9660.ErrFormat) || (err == nil && im.SystemID != "PLAYSTATION") {
		return File{}, false, nil
	}
	if err != nil {
		return File{}, false, err
	}
	parts, err := psxParts(path)
	if err != nil {
		return File{}, false, err
	}
	f := File{Path: path, System: PSXID, Kind: KindGame, Parts: parts}
	cnf, err := im.ReadFile("SYSTEM.CNF", 1<<16)
	switch {
	case errors.Is(err, fs.ErrNotExist) || errors.Is(err, iso9660.ErrFormat):
		if _, err := im.ReadFile("PSX.EXE", 4<<20); err != nil {
			return File{}, false, nil //nolint:nilerr // neither a SYSTEM.CNF nor a PSX.EXE: not a game disc
		}
		return f, true, nil
	case err != nil:
		return File{}, false, err
	}
	m := boot.FindSubmatch(cnf)
	if m == nil {
		return File{}, false, nil // a PS2 disc
	}
	if serial := playstationSerial(string(m[1])); serial != "" {
		f.Identity = identity(PSXID, serial)
	}
	return f, true, nil
}

// psxParts returns the other files of the PlayStation game at path: a .cue's tracks, then the <name>.sbi next to it
// (LibCrypt protection data) when there is one.
func psxParts(path string) ([]string, error) {
	var parts []string
	if strings.EqualFold(filepath.Ext(path), ".cue") {
		tracks, err := cue.Files(path)
		if err != nil {
			return nil, err
		}
		parts = tracks
	}
	sbi := strings.TrimSuffix(path, filepath.Ext(path)) + ".sbi"
	if info, err := os.Stat(sbi); err == nil && info.Mode().IsRegular() {
		parts = append(parts, sbi)
	}
	return parts, nil
}
