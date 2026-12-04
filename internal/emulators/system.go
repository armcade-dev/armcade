package emulators

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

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

// adoptedMarker is the file in a system build's folder that records armcade set it up (see Adopt).
const adoptedMarker = "adopted"

// Adopted tells whether Adopt recorded b.
func (i Installations) Adopted(b Build) bool {
	return exists(filepath.Join(i.Store.dir(b.ID), adoptedMarker))
}

// Adopt records that armcade set up b, a build it does not install, as it does one on its first install.
func (i Installations) Adopt(b Build) error {
	return state.WriteFile(filepath.Join(i.Store.dir(b.ID), adoptedMarker), nil, 0o644)
}
