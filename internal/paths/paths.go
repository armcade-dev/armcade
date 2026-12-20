// Package paths locates armcade's directories (XDG base directories).
package paths

import (
	"errors"
	"path/filepath"
	"strings"
)

// Dirs are armcade's root directories. Everything else is derived from them.
type Dirs struct {
	Home       string // the user's home
	Config     string // ~/.config/armcade
	Data       string // ~/.local/share/armcade
	UserConfig string // ~/.config: where emulators keep their own config
	UserData   string // ~/.local/share: where emulators keep their own data (keys, NAND)
}

// FromEnv resolves the directories from XDG variables, falling back to home as the XDG spec says.
func FromEnv(getenv func(string) string, home string) (Dirs, error) {
	config := xdg(getenv("XDG_CONFIG_HOME"), home, ".config")
	data := xdg(getenv("XDG_DATA_HOME"), home, ".local/share")
	if config == "" || data == "" {
		return Dirs{}, errors.New("cannot locate armcade's directories: no HOME and no XDG variables")
	}
	return Dirs{
		Home: home, Config: filepath.Join(config, "armcade"), Data: filepath.Join(data, "armcade"),
		UserConfig: config, UserData: data,
	}, nil
}

// xdg returns value when it is absolute (the spec ignores relative paths), else home/fallback.
func xdg(value, home, fallback string) string {
	if filepath.IsAbs(value) {
		return value
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, fallback)
}

// Emulators holds the installed AppImages, one folder per emulator.
func (d Dirs) Emulators() string { return filepath.Join(d.Data, "emulators") }

// Logs holds run results and job logs.
func (d Dirs) Logs() string { return filepath.Join(d.Data, "logs") }

// Games holds one file per game the user chose an emulator or version for.
func (d Dirs) Games() string { return filepath.Join(d.Config, "games") }

// Cache holds what armcade can fetch again, such as RetroAchievements' listings.
func (d Dirs) Cache() string { return filepath.Join(d.Data, "cache") }

// Secrets holds the RetroAchievements account (its login token), readable by the user only.
func (d Dirs) Secrets() string { return filepath.Join(d.Config, "secrets.json") }

// Systems holds one file per system the user chose an emulator for.
func (d Dirs) Systems() string { return filepath.Join(d.Config, "systems") }

// GameFileName names a file kept for the game at path (absolute): dashes doubled, then slashes made dashes, so
// "/sd/ROMs/Mario-Kart.nsp" → "-sd-ROMs-Mario--Kart.nsp" and "/a-b/c" and "/a/b-c" stay apart.
func GameFileName(path string) string {
	return strings.ReplaceAll(strings.ReplaceAll(path, "-", "--"), "/", "-")
}

// Resolve returns path absolute, cleaned and with its symlinks resolved. A game is its path, so a file reached
// through a link (on ArmadaOS /run/media/SANDISK is one to /run/media/armada/SANDISK) must have one path only. A
// path that does not resolve, such as a missing file, stays absolute and cleaned, in its folder's real path when
// that resolves (a file that is gone, or a disc set's playlist not written yet, has one path too), for its caller
// to report.
func Resolve(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved, nil
	}
	if dir, err := filepath.EvalSymlinks(filepath.Dir(abs)); err == nil {
		return filepath.Join(dir, filepath.Base(abs)), nil
	}
	return abs, nil
}
