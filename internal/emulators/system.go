package emulators

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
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
