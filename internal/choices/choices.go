// Package choices stores which emulator runs a game, when the user chose one: for the game itself, or for its whole
// system. One small file per choice under ~/.config/armcade: games/<path>.json, named after the game's path (dashes
// doubled, slashes made dashes), and systems/<system>.json. Without either, the catalog's default for the system runs
// the game.
package choices

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/state"
	"github.com/armcade-dev/armcade/internal/systems"
)

// Choice is an emulator build (eden, eden-nightly): it runs with whatever version of it is installed. Files an older
// armcade wrote may also hold a version, which is ignored.
type Choice struct {
	Emulator string `json:"emulator"`
}

// Source is where a pick comes from.
type Source string

// The sources of a pick.
const (
	SourceGame    Source = "game"    // the game's own choice
	SourceSystem  Source = "system"  // its system's choice
	SourceDefault Source = "default" // nothing chosen: the catalog's default for the system
)

// Pick is what runs a game.
type Pick struct {
	Build  emulators.Build
	Source Source
}

// Store reads and writes the choices, for builds that run on Arch.
type Store struct {
	Games   string // ~/.config/armcade/games
	Systems string // ~/.config/armcade/systems
	Builds  emulators.Builds
	Arch    platform.Arch
}

// gameFile returns where the choice of the game at path (absolute) is kept: dashes doubled, then slashes made
// dashes, so "/sd/ROMs/Mario-Kart.nsp" → "-sd-ROMs-Mario--Kart.nsp.json" and "a-b/c" and "a/b-c" stay apart.
func (s Store) gameFile(path string) string {
	return filepath.Join(s.Games, strings.ReplaceAll(strings.ReplaceAll(path, "-", "--"), "/", "-")+".json")
}

func (s Store) systemFile(system systems.ID) string {
	return filepath.Join(s.Systems, string(system)+".json")
}

// Pick returns what runs the game at path, of system: its own choice, else its system's. A choice that no longer
// fits (its emulator is gone, not built for the device, or does not run the system) is skipped.
func (s Store) Pick(path string, system systems.ID) (Pick, bool, error) {
	p, ok, err := s.read(s.gameFile(path), system, SourceGame)
	if err != nil || ok {
		return p, ok, err
	}
	return s.SystemPick(system)
}

// PickFor returns what runs a game, as a function of the game file.
func (s Store) PickFor() func(systems.File) (Pick, bool, error) {
	return func(g systems.File) (Pick, bool, error) { return s.Pick(g.Path, g.System) }
}

// SystemPick returns what runs games of system that have no choice of their own: its choice, else the default.
func (s Store) SystemPick(system systems.ID) (Pick, bool, error) {
	p, ok, err := s.read(s.systemFile(system), system, SourceSystem)
	if err != nil || ok {
		return p, ok, err
	}
	b, ok := s.Builds.Default(system, s.Arch)
	return Pick{Build: b, Source: SourceDefault}, ok, nil
}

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
	return Pick{Build: b, Source: source}, true, nil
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
