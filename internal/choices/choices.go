// Package choices stores which emulator runs which games, as the user chose: a default per system and overrides
// per game, by the game's identity so they survive moves and renames. Without a choice, the system's first
// emulator available on the device runs it.
package choices

import (
	"path/filepath"
	"slices"

	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/state"
	"github.com/armcade-dev/armcade/internal/systems"
)

const schemaVersion = 1

// Choice is an emulator, and for a game optionally one of its versions ("" runs the current one).
type Choice struct {
	Emulator string `json:"emulator"`
	Version  string `json:"version,omitempty"`
}

// Where a pick comes from.
const (
	FromGame    = "game"    // the game's own choice
	FromSystem  = "system"  // the default chosen for its system
	FromDefault = "default" // nothing chosen: the system's first available emulator
)

// Pick is what runs a game.
type Pick struct {
	Emulator emulators.Emulator
	Version  string // "" runs the current version
	Source   string
}

type file struct {
	SchemaVersion int                   `json:"schema_version"`
	Systems       map[systems.ID]Choice `json:"systems,omitempty"`
	Games         map[string]Choice     `json:"games,omitempty"` // by identity
}

// Store reads and writes games.json in armcade's config folder.
type Store struct {
	Dirs paths.Dirs
}

func (s Store) path() string { return filepath.Join(s.Dirs.Config, "games.json") }

// Pick returns what runs a game of system with identity ("" when it has none) on arch. A choice that no longer
// fits (its emulator is gone, or not built for arch) is skipped.
func (s Store) Pick(system systems.ID, identity string, arch platform.Arch) (Pick, bool, error) {
	f, err := s.read()
	if err != nil {
		return Pick{}, false, err
	}
	if c, ok := f.Games[identity]; ok && identity != "" {
		if e, ok := runs(c.Emulator, system, arch); ok {
			return Pick{Emulator: e, Version: c.Version, Source: FromGame}, true, nil
		}
	}
	if c, ok := f.Systems[system]; ok {
		if e, ok := runs(c.Emulator, system, arch); ok {
			return Pick{Emulator: e, Source: FromSystem}, true, nil
		}
	}
	e, ok := emulators.ForSystem(system, arch)
	return Pick{Emulator: e, Source: FromDefault}, ok, nil
}

// PickFor returns what runs a game on arch, as a function of the game file.
func (s Store) PickFor(arch platform.Arch) func(systems.File) (Pick, bool, error) {
	return func(g systems.File) (Pick, bool, error) { return s.Pick(g.System, g.Identity, arch) }
}

// runs returns emulator id when it runs games of system on arch.
func runs(id string, system systems.ID, arch platform.Arch) (emulators.Emulator, bool) {
	for _, e := range emulators.Available(arch) {
		if e.ID() == id && slices.Contains(e.Systems(), system) {
			return e, true
		}
	}
	return nil, false
}

// UseForSystem makes e the default emulator of system.
func (s Store) UseForSystem(system systems.ID, e emulators.Emulator) error {
	return s.update(func(f *file) {
		if f.Systems == nil {
			f.Systems = map[systems.ID]Choice{}
		}
		f.Systems[system] = Choice{Emulator: e.ID()}
	})
}

// UseForGame makes c run the game with identity.
func (s Store) UseForGame(identity string, c Choice) error {
	return s.update(func(f *file) {
		if f.Games == nil {
			f.Games = map[string]Choice{}
		}
		f.Games[identity] = c
	})
}

// ForgetGame removes the game's choice, so its system's default runs it again.
func (s Store) ForgetGame(identity string) error {
	return s.update(func(f *file) { delete(f.Games, identity) })
}

func (s Store) update(change func(*file)) error {
	unlock, err := state.Lock(s.Dirs.Config)
	if err != nil {
		return err
	}
	defer unlock()
	f, err := s.read()
	if err != nil {
		return err
	}
	change(&f)
	return state.Write(s.path(), f, 0o600)
}

func (s Store) read() (file, error) {
	f := file{SchemaVersion: schemaVersion}
	if _, err := state.Read(s.path(), &f); err != nil {
		return file{}, err
	}
	if f.SchemaVersion > schemaVersion {
		return file{}, errs.New(errs.StateNewer, errs.Params{"file": s.path()},
			"games.json written by a newer armcade: "+s.path())
	}
	return f, nil
}
