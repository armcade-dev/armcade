package systems

import (
	"io"
	"strings"
)

// SaturnID is the Sega Saturn, by ES-DE's folder name.
const SaturnID ID = "saturn"

// Saturn recognises Saturn discs by the "SEGA SEGASATURN " that starts their data track, as a BIN/CUE (the .cue,
// package cue) or a CHD (package chd). Its parts are a .cue's tracks. The identity is the product number of that
// first sector ("saturn:T-12705H"). No plain ISO: one holds the data track alone, without the game's music.
type Saturn struct{}

func (Saturn) ID() ID               { return SaturnID }
func (Saturn) Extensions() []string { return []string{".chd", ".cue"} }

func (Saturn) Match(r io.ReaderAt, _ int64, path string) (File, bool, error) {
	return matchImage(r, path, matchSaturn)
}

// Saturn system ID layout: the start of the data track's first sector.
const (
	saturnMagic      = "SEGA SEGASATURN "
	saturnProductAt  = 0x20
	saturnProductLen = 10
)

// matchSaturn is Match of the disc r, the image at path.
func matchSaturn(r io.ReaderAt, path string) (File, bool, error) {
	parts, err := sheetTracks(path)
	if err != nil {
		return File{}, false, err
	}
	systemID, ok, err := discStart(r, saturnProductAt+saturnProductLen)
	if err != nil || !ok || !strings.HasPrefix(string(systemID), saturnMagic) {
		return File{}, false, err
	}
	f := File{Path: path, System: SaturnID, Kind: KindGame, Parts: parts}
	if product := segaDiscProduct(field(systemID, saturnProductAt, saturnProductLen)); product != "" {
		f.Identity = identity(SaturnID, product)
	}
	return f, true, nil
}
