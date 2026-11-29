// Package check tells what stops an emulator, and so its games, from running: the emulator not installed or
// system files missing from its folders. It only reads. Problems are coded errors, so the plugin shows them like
// any error.
package check

import (
	"errors"
	"os"
	"slices"

	"github.com/armcade-dev/armcade/internal/choices"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
)

// Checker answers for one command run. It caches what it reads, so asking for every game of a folder reads each
// emulator once.
type Checker struct {
	store    emulators.Store
	userData string                   // where emulators keep their data (~/.local/share)
	problems map[string][]*errs.Error // build ID → problems
}

// New returns a checker over the installed emulators and the data in userData.
func New(store emulators.Store, userData string) *Checker {
	return &Checker{store: store, userData: userData, problems: map[string][]*errs.Error{}}
}

// Emulator returns what stops b from running games; empty when it is ready.
func (c *Checker) Emulator(b emulators.Build) ([]*errs.Error, error) {
	if problems, ok := c.problems[b.ID]; ok {
		return problems, nil
	}
	problems := []*errs.Error{}
	if _, err := c.store.CurrentExecutable(b); err != nil {
		coded, ok := errors.AsType[*errs.Error](err)
		if !ok || coded.Code != errs.EmulatorMissing {
			return nil, err
		}
		problems = append(problems, coded)
	}
	installed, err := c.SystemFiles(b.Emulator)
	if err != nil {
		return nil, err
	}
	if missing := emulators.MissingSystemFiles(b.Emulator, installed); missing != nil {
		problems = append(problems, missing)
	}
	c.problems[b.ID] = problems
	return problems, nil
}

// Pick returns what stops a game's picked emulator, and version when one was chosen, from running it.
func (c *Checker) Pick(p choices.Pick) ([]*errs.Error, error) {
	problems, err := c.Emulator(p.Build)
	if err != nil || p.Version == "" {
		return problems, err
	}
	problems = slices.DeleteFunc(slices.Clone(problems), func(e *errs.Error) bool { return e.Code == errs.EmulatorMissing })
	if _, err := os.Stat(c.store.Executable(p.Build.ID, p.Version)); err != nil {
		problems = append(problems, errs.New(errs.EmulatorMissing,
			errs.Params{"emulator": p.Build.ID, "version": p.Version},
			p.Build.Name+" "+p.Version+" is not installed"))
	}
	return problems, nil
}

// SystemFiles returns where the adapter e reads each system file installed in its own folders, by key.
func (c *Checker) SystemFiles(e emulators.Emulator) (map[string]string, error) {
	user, ok := e.(emulators.SystemFilesUser)
	if !ok {
		return nil, nil
	}
	return user.InstalledSystemFiles(c.userData)
}
