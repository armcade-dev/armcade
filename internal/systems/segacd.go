package systems

import "io"

// SegaCDID is the Sega CD (Mega-CD), by ES-DE's folder name.
const SegaCDID ID = "segacd"

// SegaCD recognises Sega CD discs by the "SEGADISCSYSTEM" that starts their data track, as a BIN/CUE (the .cue,
// package cue), a CHD (package chd) or a plain ISO. Its parts are a .cue's tracks. It reads no identity.
type SegaCD struct{}

func (SegaCD) ID() ID               { return SegaCDID }
func (SegaCD) Extensions() []string { return []string{".chd", ".cue", ".iso"} }

func (SegaCD) Match(r io.ReaderAt, _ int64, path string) (File, bool, error) {
	return matchImage(r, path, matchSegaCD)
}

// matchSegaCD is Match of the disc r, the image at path.
func matchSegaCD(r io.ReaderAt, path string) (File, bool, error) {
	parts, err := sheetTracks(path)
	if err != nil {
		return File{}, false, err
	}
	magic, ok, err := discStart(r, len(segaCDMagic))
	if err != nil || !ok || string(magic) != segaCDMagic {
		return File{}, false, err
	}
	return File{Path: path, System: SegaCDID, Kind: KindGame, Parts: parts}, true, nil
}
