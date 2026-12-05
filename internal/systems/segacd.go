package systems

import (
	"errors"
	"io"
	"path/filepath"
	"strings"

	"github.com/armcade-dev/armcade/internal/chd"
	"github.com/armcade-dev/armcade/internal/cue"
)

// SegaCDID is the Sega CD (Mega-CD), by ES-DE's folder name.
const SegaCDID ID = "segacd"

// SegaCD recognises Sega CD discs by the "SEGADISCSYSTEM" that starts their data track, as a BIN/CUE (the .cue,
// package cue), a CHD (package chd) or a plain ISO. Its parts are a .cue's tracks. It reads no identity.
type SegaCD struct{}

func (SegaCD) ID() ID               { return SegaCDID }
func (SegaCD) Extensions() []string { return []string{".chd", ".cue", ".iso"} }

func (SegaCD) Match(r io.ReaderAt, _ int64, path string) (File, bool, error) {
	f := File{Path: path, System: SegaCDID, Kind: KindGame}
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
		if f.Parts, err = cue.Files(path); err != nil {
			return File{}, false, err
		}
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
	magic := make([]byte, len(segaCDMagic))
	if _, err := r.ReadAt(magic, 0); errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return File{}, false, nil // shorter than the magic
	} else if err != nil {
		return File{}, false, err
	}
	return f, string(magic) == segaCDMagic, nil
}
