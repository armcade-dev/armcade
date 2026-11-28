// Package systems recognises game files by content, one System per console. A system knows its files, never
// which emulator runs them.
package systems

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/armcade-dev/armcade/internal/errs"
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
}

// System recognises the files of one console.
type System interface {
	ID() ID
	// Extensions are the lowercase file extensions worth reading, with the dot.
	Extensions() []string
	// Match reads r and returns the file it is, or ok=false when it is not one of this system's files.
	Match(r io.ReaderAt, size int64, path string) (f File, ok bool, err error)
}

// All returns every supported system.
func All() []System {
	return []System{Switch{}}
}

// Recognise identifies the game file at path among systems.
func Recognise(systems []System, path string) (File, error) {
	ext := strings.ToLower(filepath.Ext(path))
	var candidates []System
	for _, s := range systems {
		for _, e := range s.Extensions() {
			if e == ext {
				candidates = append(candidates, s)
				break
			}
		}
	}
	if len(candidates) == 0 {
		return File{}, unknown(path)
	}

	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return File{}, errs.New(errs.GameMissing, errs.Params{"path": path}, "game file not found: "+path)
	}
	if err != nil {
		return File{}, err
	}
	defer func() { _ = f.Close() }() // read only: nothing to flush
	info, err := f.Stat()
	if err != nil {
		return File{}, err
	}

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

func unknown(path string) error {
	return errs.New(errs.GameUnknown, errs.Params{"path": path}, "not a game of any supported system: "+path)
}
