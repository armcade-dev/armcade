// Package emulators holds one adapter per emulator and the store of installed emulator builds.
package emulators

import (
	"fmt"
	"slices"

	"github.com/armcade-dev/armcade/internal/errs"

	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/systems"
)

// Emulator is the adapter for one emulator: what it runs and how to start it.
type Emulator interface {
	ID() string // "eden"
	Name() string
	Systems() []systems.ID
	// Command returns how to start a game. Pure: no I/O.
	Command(r LaunchRequest) Command
}

// LaunchRequest is everything an adapter may need to build its command; new needs (settings, device info) are
// new fields, not new parameters.
type LaunchRequest struct {
	Executable string // the emulator's AppImage
	Game       string // absolute path of the game file
	Arch       platform.Arch
}

// Command is a process to exec.
type Command struct {
	Args []string // Args[0] is the executable
	Env  []string // "KEY=value" added to the caller's environment
}

// All returns every supported emulator.
func All() []Emulator {
	return []Emulator{Eden{}}
}

// Find returns the emulator with id.
func Find(id string) (Emulator, bool) {
	for _, e := range All() {
		if e.ID() == id {
			return e, true
		}
	}
	return nil, false
}

// ArchLimited is an emulator built only for some CPU architectures; the others run on every one armcade does.
type ArchLimited interface {
	Archs() []platform.Arch
}

// Available returns the emulators that run on arch.
func Available(arch platform.Arch) []Emulator {
	return runsOn(All(), arch)
}

func runsOn(among []Emulator, arch platform.Arch) []Emulator {
	return slices.DeleteFunc(slices.Clone(among), func(e Emulator) bool {
		limited, ok := e.(ArchLimited)
		return ok && !slices.Contains(limited.Archs(), arch)
	})
}

// ForSystem returns the emulator that runs games of system on arch: the first available one supporting it, until
// a per-system setting chooses among several.
func ForSystem(system systems.ID, arch platform.Arch) (Emulator, bool) {
	for _, e := range Available(arch) {
		if slices.Contains(e.Systems(), system) {
			return e, true
		}
	}
	return nil, false
}

// Requirement is a system file an emulator needs.
type Requirement struct {
	Kind     systems.FileKind
	Optional bool
}

// SystemFilesUser is an emulator that needs system files (BIOS, keys, firmware) to run games.
type SystemFilesUser interface {
	Requirements() []Requirement
}

// MissingSystemFiles returns a system_files_missing problem when found lacks a file e requires, else nil.
func MissingSystemFiles(e Emulator, found []systems.SystemFile) *errs.Error {
	user, ok := e.(SystemFilesUser)
	if !ok {
		return nil
	}
	var missing []systems.FileKind
	for _, req := range user.Requirements() {
		has := slices.ContainsFunc(found, func(f systems.SystemFile) bool { return f.Kind == req.Kind })
		if !req.Optional && !has {
			missing = append(missing, req.Kind)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return errs.New(errs.SystemFilesMissing, errs.Params{"emulator": e.ID(), "kinds": missing},
		fmt.Sprintf("%s needs system files: %v", e.Name(), missing))
}
