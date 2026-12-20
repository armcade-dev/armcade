package systems

import (
	"errors"
	"io"

	"github.com/armcade-dev/armcade/internal/gcdisc"
)

// GameCube and Wii games are recognised by their disc header, in any format Dolphin reads (package gcdisc); the
// identity is the disc's game ID ("gc:GALE01").
const (
	GameCubeID ID = "gc"
	WiiID      ID = "wii"
)

// GameCube recognises GameCube discs.
type GameCube struct{}

func (GameCube) ID() ID               { return GameCubeID }
func (GameCube) Extensions() []string { return discExtensions() }
func (GameCube) Match(r io.ReaderAt, size int64, path string) (File, bool, error) {
	return matchDisc(r, size, path, gcdisc.GameCube, GameCubeID)
}

// Wii recognises Wii discs.
type Wii struct{}

func (Wii) ID() ID               { return WiiID }
func (Wii) Extensions() []string { return discExtensions() }
func (Wii) Match(r io.ReaderAt, size int64, path string) (File, bool, error) {
	return matchDisc(r, size, path, gcdisc.Wii, WiiID)
}

func discExtensions() []string {
	return []string{".iso", ".gcm", ".rvz", ".wia", ".gcz", ".wbfs", ".ciso"}
}

// matchDisc returns the game when the disc is console's.
func matchDisc(r io.ReaderAt, size int64, path string, console gcdisc.Console, system ID) (File, bool, error) {
	h, err := gcdisc.Read(r, size)
	if errors.Is(err, gcdisc.ErrFormat) || (err == nil && h.Console != console) {
		return File{}, false, nil
	}
	if err != nil {
		return File{}, false, err
	}
	f := File{Path: path, System: system, Kind: KindGame, Disc: h.Disc}
	if h.GameID != "" {
		f.Identity = identity(system, h.GameID)
	}
	return f, true, nil
}
