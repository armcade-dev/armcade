// Package check tells what stops an emulator, and so its games, from running: the emulator not installed or
// system files missing. It only reads. Problems are coded errors, so the plugin shows them like any error.
package check

import (
	"errors"
	"io/fs"
	"slices"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems"
)

// Checker answers for one command run. It caches what it reads, so asking for every game of a folder reads each
// system files folder once.
type Checker struct {
	store    emulators.Store
	config   config.Store
	systems  []systems.System
	problems map[string][]*errs.Error        // emulator ID → problems
	found    map[string][]systems.SystemFile // system files folder → files
}

// New returns a checker over the installed emulators and the settings.
func New(store emulators.Store, cfg config.Store, among []systems.System) *Checker {
	return &Checker{
		store: store, config: cfg, systems: among,
		problems: map[string][]*errs.Error{}, found: map[string][]systems.SystemFile{},
	}
}

// Emulator returns what stops e from running games; empty when it is ready.
func (c *Checker) Emulator(e emulators.Emulator) ([]*errs.Error, error) {
	if problems, ok := c.problems[e.ID()]; ok {
		return problems, nil
	}
	problems := []*errs.Error{}
	if _, err := c.store.CurrentExecutable(e); err != nil {
		coded, ok := errors.AsType[*errs.Error](err)
		if !ok || coded.Code != errs.EmulatorMissing {
			return nil, err
		}
		problems = append(problems, coded)
	}
	found, err := c.SystemFiles(e)
	if err != nil {
		return nil, err
	}
	if missing := emulators.MissingSystemFiles(e, found); missing != nil {
		problems = append(problems, missing)
	}
	c.problems[e.ID()] = problems
	return problems, nil
}

// SystemFiles returns the system files of e's systems found in its system_files.dir. A folder that is not there
// (a card unplugged) holds nothing.
func (c *Checker) SystemFiles(e emulators.Emulator) ([]systems.SystemFile, error) {
	dir, err := c.config.Get(config.EmulatorTarget(e.ID()), config.SystemFilesDir)
	if err != nil || dir.Value == "" {
		return nil, err
	}
	if found, ok := c.found[dir.Value]; ok {
		return filterSystems(found, e), nil
	}
	found, err := systems.FindSystemFiles(c.systems, dir.Value)
	if errors.Is(err, fs.ErrNotExist) {
		found, err = nil, nil
	}
	if err != nil {
		return nil, err
	}
	c.found[dir.Value] = found
	return filterSystems(found, e), nil
}

// filterSystems keeps the files of the systems e runs: one folder can hold the dumps of several consoles.
func filterSystems(found []systems.SystemFile, e emulators.Emulator) []systems.SystemFile {
	return slices.DeleteFunc(slices.Clone(found), func(f systems.SystemFile) bool {
		return !slices.Contains(e.Systems(), f.System)
	})
}
