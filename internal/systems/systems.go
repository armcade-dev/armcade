// Package systems recognises game files by content, one System per console. A system knows its files, never
// which emulator runs them.
package systems

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/switchfs"
)

// ID names a system, using ES-DE's folder names ("switch", "ps2", "gc").
type ID string

// Kind is the role a file plays: a playable game or content added to one.
type Kind string

const (
	KindGame   Kind = "game"
	KindUpdate Kind = "update"
	KindDLC    Kind = "dlc"
)

// File is a recognised game file.
type File struct {
	Path     string
	System   ID
	Kind     Kind
	Identity string // content identity ("switch:0100152000022000"); "" when unreadable
	Base     string // for updates and DLC: identity of the game they belong to
	// Parts are the unit's other paths, besides Path: a .cue's tracks, a sidecar next to the game. Some may be
	// missing.
	Parts []string
}

// identity is how a game is named across armcade: its system and the ID its content carries ("gc:GALE01").
func identity(system ID, id string) string { return string(system) + ":" + id }

// System recognises the files of one console.
type System interface {
	ID() ID
	// Extensions are the lowercase file extensions worth reading, with the dot.
	Extensions() []string
	// Match reads r and returns the file it is, or ok=false when it is not one of this system's files.
	Match(r io.ReaderAt, size int64, path string) (f File, ok bool, err error)
}

// DirSystem is a system whose games can be folders too: a PS3 game dumped as its files.
type DirSystem interface {
	System
	// MatchDir reads the folder at path and returns the game it is, or ok=false when it is none of this system's.
	MatchDir(path string) (f File, ok bool, err error)
}

// All returns every supported system, without keys: what needs them to be read is identified by name only.
func All() []System { return With(Keys{}) }

// Keys are the console keys some systems read files with; armcade finds them in the emulators' system files.
type Keys struct {
	SwitchHeader *switchfs.HeaderKey // decrypts NCA headers (prod.keys' header_key)
}

// With returns every supported system, reading files with keys.
func With(keys Keys) []System {
	return []System{Switch{HeaderKey: keys.SwitchHeader}, GameCube{}, Wii{}, PS2{}, PSP{}, PSX{}}
}

// Recognise identifies the game at path among the given systems: a file, or a folder a DirSystem matches.
func Recognise(among []System, path string) (File, error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return File{}, errs.New(errs.GameMissing, errs.Params{"path": path}, "game file not found: "+path)
	}
	if err != nil {
		return File{}, err
	}
	if info.IsDir() {
		return recogniseDir(among, path)
	}

	candidates := slices.DeleteFunc(slices.Clone(among), func(s System) bool { return !takes(s, path) })
	if len(candidates) == 0 {
		return File{}, unknown(path)
	}

	f, err := os.Open(path)
	if err != nil {
		return File{}, err
	}
	defer func() { _ = f.Close() }() // read only: nothing to flush

	for _, s := range candidates {
		file, ok, err := s.Match(f, info.Size(), path)
		if err != nil {
			return File{}, err
		}
		if ok {
			return file, nil
		}
	}
	return File{}, unknown(path)
}

// Candidates returns the systems among whose extensions take path's, in among's order: what the name allows, not
// what the file is.
func Candidates(among []System, path string) []ID {
	var ids []ID
	for _, s := range among {
		if takes(s, path) {
			ids = append(ids, s.ID())
		}
	}
	return ids
}

// takes reports whether s reads files with path's extension.
func takes(s System, path string) bool {
	return slices.Contains(s.Extensions(), strings.ToLower(filepath.Ext(path)))
}

// HasExtras reports whether a system's games have updates and DLC as files of their own, found next to the game.
func HasExtras(id ID) bool { return id == SwitchID }

// recogniseDir identifies the game folder at path among the systems whose games can be folders.
func recogniseDir(among []System, path string) (File, error) {
	for _, s := range among {
		d, ok := s.(DirSystem)
		if !ok {
			continue
		}
		file, ok, err := d.MatchDir(path)
		if err != nil {
			return File{}, err
		}
		if ok {
			return file, nil
		}
	}
	return File{}, unknown(path)
}

func unknown(path string) error {
	return errs.New(errs.GameUnknown, errs.Params{"path": path}, "not a game of any supported system: "+path)
}
