package systems

import (
	"errors"
	"fmt"
	"io"

	"github.com/armcade-dev/armcade/internal/nup"
)

// Switch2ID is the Nintendo Switch 2.
const Switch2ID ID = "switch2"

// Switch2 recognises Nintendo Switch 2 games in a NUP file. The Switch takes the NUP files of its own games.
type Switch2 struct{}

func (Switch2) ID() ID { return Switch2ID }

func (Switch2) Extensions() []string { return []string{nupExt} }

func (Switch2) Formats() []Format { return []Format{FormatNUP} }

func (Switch2) Match(r io.ReaderAt, size int64, path string) (File, bool, error) {
	return matchNUP(Switch2ID, r, size, path)
}

// nupExt is the extension NUP files are worth opening by; what a file is, its content says.
const nupExt = ".nup"

// matchNUP returns the game the NUP file r holds when it is one of system's. A NUP file is a game when it holds a
// game package: a base, or an update that carries the whole game. One holding only updates of a base it lacks, or
// add-ons, is not recognised yet. Its Version is the one the file holds of the game (nupVersion): always there, so a
// base never updated reads as version 0. A file that is no NUP file, one of a format version armcade does not know, or one
// cut off or whose header does not hold together is no game, as a cut-off NSP is none: it lists as unknown.
func matchNUP(system ID, r io.ReaderAt, size int64, path string) (File, bool, error) {
	packages, err := nup.Read(r, size)
	if errors.Is(err, nup.ErrFormat) || errors.Is(err, nup.ErrCorrupt) {
		return File{}, false, nil
	}
	if err != nil {
		return File{}, false, err
	}
	game, ok := nupGame(packages)
	if !ok || nupSystem(game.TitleID) != system {
		return File{}, false, nil
	}
	version := nupVersion(packages, game)
	id := game.TitleID
	if game.Kind == nup.KindUpdate && system == SwitchID {
		id &^= switchUpdateBit // the game's, as its base, its pack and its settings name it
	}
	return File{Path: path, System: system, Kind: KindGame, Format: FormatNUP,
		Identity: identity(system, fmt.Sprintf("%016X", id)), Version: &version}, true, nil
}

// switchUpdateBit is what a Switch update's title ID adds to its game's.
const switchUpdateBit = 0x800

// nupVersion returns the version a NUP file holds of game: the highest among the base and update packages of game's
// application, the updates that need the base included. An update's title ID is its game's, with or without the
// update bit (0x800) a Switch update's has.
func nupVersion(packages []nup.Package, game nup.Package) int {
	version := game.Version
	for _, p := range packages {
		if (p.Kind == nup.KindBase || p.Kind == nup.KindUpdate) && p.TitleID&^switchUpdateBit == game.TitleID&^switchUpdateBit {
			version = max(version, p.Version)
		}
	}
	return int(version)
}

// nupGame returns the package that makes a NUP file a game: its base, else its newest standalone update. The
// package's kind says which it is, never its title ID.
func nupGame(packages []nup.Package) (game nup.Package, ok bool) {
	for _, p := range packages {
		switch {
		case p.Kind == nup.KindBase:
			return p, true
		case p.Kind == nup.KindUpdate && p.Standalone && (!ok || p.Version > game.Version):
			game, ok = p, true
		}
	}
	return game, ok
}

// nupSystem tells the console of a game package by its title ID: a Switch 2's starts with 04. A Switch game whose
// update is a Switch 2 Edition keeps its Switch title ID, so it is taken for a Switch game: a known gap.
func nupSystem(titleID uint64) ID {
	if titleID>>56 == 0x04 {
		return Switch2ID
	}
	return SwitchID
}
