// Package emulators holds one adapter per emulator and the store of installed emulator builds.
package emulators

import (
	"slices"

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

// ForSystem returns the emulator that runs games of system: the first one supporting it, until a per-system
// setting chooses among several.
func ForSystem(system systems.ID) (Emulator, bool) {
	for _, e := range All() {
		if slices.Contains(e.Systems(), system) {
			return e, true
		}
	}
	return nil, false
}
