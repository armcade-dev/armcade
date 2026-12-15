package emulators

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/state"
)

// SystemVersion is the version of a system build: its package manager knows the real one, armcade does not ask.
const SystemVersion = "system"

// systemPath returns where the first of commands lookPath finds is, absolute.
func systemPath(commands []string, lookPath func(string) (string, error)) (string, bool) {
	if lookPath == nil {
		return "", false
	}
	for _, c := range commands {
		path, err := lookPath(c)
		if err != nil {
			continue
		}
		if abs, err := filepath.Abs(path); err == nil {
			return abs, true
		}
	}
	return "", false
}

// System finds the builds the system installed, each at the path NewBuilds found it at. It installs nothing: its
// package manager does.
type System struct{}

// Installed returns b as installed, dated as its program is, while that is still there.
func (System) Installed(b Build) (Version, bool, error) {
	info, err := os.Stat(b.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return Version{}, false, nil
	}
	if err != nil {
		return Version{}, false, err
	}
	return Version{Version: SystemVersion, InstalledAt: info.ModTime().UTC()}, true, nil
}

// CurrentExecutable returns the program of b.
func (s System) CurrentExecutable(b Build) (string, error) {
	_, ok, err := s.Installed(b)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", NotInstalled(b)
	}
	return b.Path, nil
}

// adoptedMarker is the file in the folder of a build installed outside armcade, a Flatpak's excepted (its marker is
// in its own config), that records armcade set it up (see Adopt).
const adoptedMarker = "adopted"

// flatpakAdoptedMarker is the file in a Flatpak's own config that records armcade set it up: a Flatpak removed with
// its data and installed again is set up again.
const flatpakAdoptedMarker = ".armcade-adopted"

// adoptedFile is the marker of b, whose files are in home (b.Home).
func (i Installations) adoptedFile(b Build, home Home) string {
	if b.Entry.Install.Type == catalog.InstallTypeFlatpak {
		return filepath.Join(home.Config, flatpakAdoptedMarker)
	}
	return filepath.Join(i.Store.dir(b.ID), adoptedMarker)
}

// Adopted tells whether Adopt recorded b, whose files are in home (b.Home).
func (i Installations) Adopted(b Build, home Home) bool { return exists(i.adoptedFile(b, home)) }

// Adopt records that armcade set up b, a build it does not install, as it does one on its first install, in home
// (b.Home).
func (i Installations) Adopt(b Build, home Home) error {
	return state.WriteFile(i.adoptedFile(b, home), nil, 0o644)
}
