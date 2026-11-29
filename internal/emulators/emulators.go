// Package emulators holds one adapter per emulator and the store of installed emulator builds.
package emulators

import (
	"fmt"
	"slices"
	"strings"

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

// SystemFile is a system file (BIOS, keys, firmware) an emulator reads, named by the key the user installs it with:
// the user says what each file is, so armcade never guesses it from a name or its content.
type SystemFile struct {
	Key      string `json:"key"`
	Required bool   `json:"required"`
	Help     string `json:"help"` // what to give it: a file, a folder, a zip
}

// SystemFilesUser is an emulator that reads system files from folders of its own: armcade copies the user's dumps
// there, so they keep working when the originals move or their card is out.
type SystemFilesUser interface {
	// SystemFiles returns the files it reads.
	SystemFiles() []SystemFile
	// InstalledSystemFiles returns where it reads each installed file, by key.
	InstalledSystemFiles(userData string) (map[string]string, error)
	// InstallSystemFile copies the file or folder at path where it reads key, replacing what is there.
	InstallSystemFile(userData, key, path string) error
}

// MissingSystemFiles returns a system_files_missing problem when installed lacks a file e requires, else nil.
func MissingSystemFiles(e Emulator, installed map[string]string) *errs.Error {
	user, ok := e.(SystemFilesUser)
	if !ok {
		return nil
	}
	var missing []string
	for _, f := range user.SystemFiles() {
		if f.Required && installed[f.Key] == "" {
			missing = append(missing, f.Key)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return errs.New(errs.SystemFilesMissing, errs.Params{"emulator": e.ID(), "keys": missing},
		fmt.Sprintf("%s needs system files: %s", e.Name(), strings.Join(missing, ", ")))
}
