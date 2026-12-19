package retroachievements

import (
	"archive/zip"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/armcade-dev/armcade/internal/rahash"
	"github.com/armcade-dev/armcade/internal/systems"
)

// UnsupportedError says RetroAchievements cannot identify a game: its system has no console, or rcheevos does not
// read its format.
type UnsupportedError struct {
	System systems.ID
	Format string // the file's extension, lowercase; empty when the system has no console
}

func (e *UnsupportedError) Error() string {
	if e.Format == "" {
		return fmt.Sprintf("retroachievements: no sets for %s", e.System)
	}
	return fmt.Sprintf("retroachievements: cannot read %s files of %s", e.Format, e.System)
}

// HashGame returns the hash RetroAchievements knows the game at path by, as emulators compute it. A zip is hashed
// by its only file. A .cue is hashed by its own path: rcheevos follows it to the tracks. A system without a console
// or a format rcheevos cannot read gives an *UnsupportedError; any other failure is an ordinary error.
func HashGame(system systems.ID, path string) (string, error) {
	if _, ok := ConsoleOf(system); !ok {
		return "", &UnsupportedError{System: system}
	}
	if strings.EqualFold(filepath.Ext(path), ".zip") {
		return hashZip(system, path)
	}
	if err := checkFormat(system, path); err != nil {
		return "", err
	}
	console, _ := consoleOfName(system, path)
	return rahash.Hash(console, path)
}

func hashZip(system systems.ID, path string) (string, error) {
	r, err := zip.OpenReader(path)
	if err != nil {
		return "", fmt.Errorf("retroachievements: open %s: %w", path, err)
	}
	defer func() { _ = r.Close() }() // read only; ZipEntry inflates lazily, so the archive stays open until hashed
	entry, ok := systems.OnlyFile(&r.Reader)
	if !ok {
		return "", fmt.Errorf("retroachievements: %s does not hold exactly one file", path)
	}
	if err := checkFormat(system, entry.Name); err != nil {
		return "", err
	}
	console, _ := consoleOfName(system, entry.Name)
	data, size := rahash.ZipEntry(entry)
	hash, err := rahash.HashReader(console, entry.Name, data, size)
	if err != nil {
		return "", fmt.Errorf("retroachievements: %s: %w", path, err)
	}
	return hash, nil
}

// checkFormat returns an *UnsupportedError for a file of a format rcheevos cannot read on the system's console.
func checkFormat(system systems.ID, name string) error {
	ext := strings.ToLower(filepath.Ext(name))
	unsupported := ext == ".m3u" // a playlist, not a disc
	if system == systems.DreamcastID {
		unsupported = unsupported || ext == ".cdi"
	}
	if system == systems.GameCubeID || system == systems.WiiID {
		unsupported = unsupported || (ext != ".iso" && ext != ".gcm" && ext != ".rvz")
	}
	if unsupported {
		return &UnsupportedError{System: system, Format: ext}
	}
	return nil
}
