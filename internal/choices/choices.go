// Package choices stores which emulator runs a game, and for a frontend (RetroArch) with which core, when the user
// chose one: for the game itself, or for its whole system. One small file per choice under ~/.config/armcade:
// games/<path>.json, named after the game's path (dashes doubled, slashes made dashes), and systems/<system>.json.
// Without either, the system's default build runs the game (emulators.Builds.Default).
package choices

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/state"
	"github.com/armcade-dev/armcade/internal/systems"
)

// Choice is an emulator build (eden, eden-nightly): it runs with whatever version of it is installed. Files an older
// armcade wrote may also hold a version, which is ignored.
type Choice struct {
	Emulator string `json:"emulator"`
	// Core is the libretro core a frontend loads; "" takes the system's (see Store.Pick). Ignored for a build that
	// loads none.
	Core string `json:"core,omitempty"`
}

// Source is where a pick comes from.
type Source string

// The sources of a pick.
const (
	SourceGame    Source = "game"    // the game's own choice
	SourceSystem  Source = "system"  // its system's choice
	SourceDefault Source = "default" // nothing chosen: the system's default build
)

// Pick is what runs a game.
type Pick struct {
	Build  emulators.Build
	Source Source
	// Core is the core a frontend loads to run the game, CoreSource saying why; "" for a build that loads none.
	Core       string
	CoreSource Source
}

// Store reads and writes the choices, for builds that run on Arch.
type Store struct {
	Games     string // ~/.config/armcade/games
	Systems   string // ~/.config/armcade/systems
	Builds    emulators.Builds
	Arch      platform.Arch
	Installed map[string]bool // the IDs of the managed builds installed, which the defaults prefer
}

// gameFile returns where the choice of the game at path (absolute) is kept, named by paths.GameFileName.
func (s Store) gameFile(path string) string {
	return filepath.Join(s.Games, paths.GameFileName(path)+".json")
}

func (s Store) systemFile(system systems.ID) string {
	return filepath.Join(s.Systems, string(system)+".json")
}

// Pick returns what runs game: its own choice, else its system's. A choice that no longer fits (its emulator is gone,
// not built for the device, or does not run the system) is skipped. A frontend's core is the game's own, else its
// system's when the system runs on the same frontend, else the system's default core.
func (s Store) Pick(game systems.File) (Pick, bool, error) {
	sys, sysOK, err := s.SystemPick(game.System)
	if err != nil {
		return Pick{}, false, err
	}
	return s.ownOr(game, sys, sysOK)
}

// ownOr returns game's own choice, else sys (sysOK: there is one), what runs it without one.
func (s Store) ownOr(game systems.File, sys Pick, sysOK bool) (Pick, bool, error) {
	p, ok, err := s.read(s.gameFile(game.Path), game.System, SourceGame)
	if err != nil || !ok {
		return sys, sysOK, err
	}
	if p.Core == "" && p.Build.LoadsCores() {
		if sysOK && sys.Build.Emulator.ID() == p.Build.Emulator.ID() { // any build of the same frontend
			p.Core, p.CoreSource = sys.Core, sys.CoreSource
		} else {
			p.Core, p.CoreSource = defaultCore(p.Build, game.System)
		}
	}
	return p, true, nil
}

// Picker returns Pick as a function for a listing, which asks for every file it walks: the folder of the games'
// choices is read once, a game's choice only when it has one, and what runs the rest once per system. The function
// may be called from several goroutines.
func (s Store) Picker() (func(game systems.File) (Pick, bool, error), error) {
	entries, err := os.ReadDir(s.Games)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	chosen := make(map[string]bool, len(entries))
	for _, e := range entries {
		chosen[e.Name()] = true
	}
	type found struct {
		pick Pick
		ok   bool
	}
	var mu sync.Mutex
	rest := map[systems.ID]found{}
	withoutChoice := func(game systems.File) (found, error) {
		mu.Lock()
		defer mu.Unlock()
		sys, known := rest[game.System]
		if !known {
			var err error
			if sys.pick, sys.ok, err = s.SystemPick(game.System); err != nil {
				return found{}, err
			}
			rest[game.System] = sys
		}
		return sys, nil
	}
	return func(game systems.File) (Pick, bool, error) {
		sys, err := withoutChoice(game)
		if err != nil {
			return Pick{}, false, err
		}
		if !chosen[filepath.Base(s.gameFile(game.Path))] {
			return sys.pick, sys.ok, nil
		}
		return s.ownOr(game, sys.pick, sys.ok)
	}, nil
}

// SystemPick returns what runs games of system that have no choice of their own: its choice, else the default; a
// frontend's core is the system's choice, else its default.
func (s Store) SystemPick(system systems.ID) (Pick, bool, error) {
	p, ok, err := s.read(s.systemFile(system), system, SourceSystem)
	if err != nil {
		return Pick{}, false, err
	}
	if !ok {
		p.Build, ok = s.Builds.Default(system, s.Arch, s.Installed)
		p.Source = SourceDefault
	}
	if ok && p.Core == "" {
		p.Core, p.CoreSource = defaultCore(p.Build, system)
	}
	return p, ok, nil
}

// defaultCore is the core b runs games of system with when none is chosen.
func defaultCore(b emulators.Build, system systems.ID) (string, Source) {
	if core := b.DefaultCore(system); core != "" {
		return core, SourceDefault
	}
	return "", ""
}

// read returns the choice kept in file when it still fits system: its build exists, runs on the device and runs the
// system's games.
func (s Store) read(file string, system systems.ID, source Source) (Pick, bool, error) {
	var c Choice
	found, err := state.Read(file, &c)
	if err != nil || !found {
		return Pick{}, false, err
	}
	b, ok := s.Builds.Find(c.Emulator)
	if !ok || !b.RunsOn(s.Arch) || !b.Runs(system) {
		return Pick{}, false, nil
	}
	p := Pick{Build: b, Source: source}
	if c.Core != "" && b.LoadsCores() && emulators.CheckCore(c.Core) == nil {
		p.Core, p.CoreSource = c.Core, source
	}
	return p, true, nil
}

// UseForGame makes c run the game at path.
func (s Store) UseForGame(path string, c Choice) error {
	return state.Write(s.gameFile(path), c, 0o600)
}

// ForgetGame removes the game's choice, so its system's runs it again.
func (s Store) ForgetGame(path string) error { return remove(s.gameFile(path)) }

// MoveGame gives the game now at to the choice the game at from had, when it had one.
func (s Store) MoveGame(from, to string) error {
	err := os.Rename(s.gameFile(from), s.gameFile(to))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// UseForSystem makes c run the games of system that have no choice of their own.
func (s Store) UseForSystem(system systems.ID, c Choice) error {
	return state.Write(s.systemFile(system), c, 0o600)
}

// ForgetSystem removes the system's choice, so the catalog's default runs its games again.
func (s Store) ForgetSystem(system systems.ID) error { return remove(s.systemFile(system)) }

func remove(file string) error {
	if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
