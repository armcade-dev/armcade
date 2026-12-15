// Package check tells what stops an emulator, and so its games, from running: the emulator not installed or
// system files missing from its folders. It only reads. Problems are coded errors, so the plugin shows them like
// any error.
package check

import (
	"errors"

	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems"
)

// Checker answers for one command run. It caches what it reads, so asking for every game of a folder reads each
// emulator once.
type Checker struct {
	installed emulators.Installations
	homeOf    func(emulators.Build) emulators.Home // where each build keeps its config and data
	problems  map[string][]*errs.Error             // build ID → problems
}

// New returns a checker over the installed emulators and their files, each build's in homeOf(build).
func New(installed emulators.Installations, homeOf func(emulators.Build) emulators.Home) *Checker {
	return &Checker{installed: installed, homeOf: homeOf, problems: map[string][]*errs.Error{}}
}

// Emulator returns what stops b from running games; empty when it is ready.
func (c *Checker) Emulator(b emulators.Build) ([]*errs.Error, error) {
	if problems, ok := c.problems[b.ID]; ok {
		return problems, nil
	}
	problems := []*errs.Error{}
	if _, err := c.installed.CurrentExecutable(b); err != nil {
		coded, ok := errors.AsType[*errs.Error](err)
		if !ok || coded.Code != errs.CodeEmulatorMissing {
			return nil, err
		}
		problems = append(problems, coded)
	}
	installed, err := c.SystemFiles(b)
	if err != nil {
		return nil, err
	}
	if missing := emulators.MissingSystemFiles(b.Emulator, installed); missing != nil {
		problems = append(problems, missing)
	}
	c.problems[b.ID] = problems
	return problems, nil
}

// Core returns what stops b's core from running games: core_missing when it is not installed, and the system files
// it needs; empty when it is ready, or for no core ("").
func (c *Checker) Core(b emulators.Build, core string) ([]*errs.Error, error) {
	f, ok := b.Emulator.(emulators.Frontend)
	if core == "" || !ok {
		return nil, nil
	}
	var problems []*errs.Error
	if _, ok, err := emulators.CoresOf(f, c.homeOf(b), c.installed.Store.Arch).Find(core); err != nil {
		return nil, err
	} else if !ok {
		problems = append(problems, emulators.CoreMissing(f, core))
	}
	installed, err := c.SystemFiles(b)
	if err != nil {
		return nil, err
	}
	if missing := emulators.MissingCoreFiles(b.Emulator, core, installed); missing != nil {
		problems = append(problems, missing)
	}
	return problems, nil
}

// Pick returns what stops b, and its core when it loads one, from running games: a new list, never nil.
func (c *Checker) Pick(b emulators.Build, core string) ([]*errs.Error, error) {
	emulator, err := c.Emulator(b)
	if err != nil {
		return nil, err
	}
	cores, err := c.Core(b, core)
	if err != nil {
		return nil, err
	}
	return append(append([]*errs.Error{}, emulator...), cores...), nil
}

// SystemFiles returns where b reads each system file installed in its own folders, by key.
func (c *Checker) SystemFiles(b emulators.Build) (map[string]string, error) {
	user, ok := b.Emulator.(emulators.SystemFilesUser)
	if !ok {
		return nil, nil
	}
	return user.InstalledSystemFiles(c.homeOf(b))
}

// Game returns what stops the game at path from running whatever runs it: a PS3 ISO's missing disc key or an
// encrypted 3DS dump.
func Game(system systems.ID, path string) []*errs.Error {
	if system == systems.PS3ID && systems.DiscKeyMissing(path) {
		return []*errs.Error{errs.New(errs.CodeDiscKeyMissing, errs.Params{"path": path},
			"an encrypted PS3 ISO needs its disc key next to it (a .dkey with the ISO's name): "+path)}
	}
	if system == systems.N3DSID && systems.N3DSEncrypted(path) {
		return []*errs.Error{errs.New(errs.CodeGameEncrypted, errs.Params{"path": path},
			"encrypted 3DS dump: decrypt it (GodMode9) to play it with Azahar: "+path)}
	}
	return nil
}
