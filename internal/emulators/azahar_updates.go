package emulators

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/armcade-dev/armcade/internal/ini"
	"github.com/armcade-dev/armcade/internal/systems"
)

// Azahar reads a game's update and DLC only as titles installed on its SD card, title/<high>/<low>/: it has no
// folder to point at, and boots no CIA. games copy unpacks a CIA into the folder Azahar would install it as (see
// systems.N3DSUnpack), so armcade keeps the updates folder in qt-config.ini, in a section of its own that Azahar
// keeps (QSettings writes back the keys it does not know), and links each title found in it into title/: when the
// setting changes, and before each run, as Eden scans its folder when it boots a game. The titles stay where the
// user keeps them, one copy, read by every build that shares the config.
const (
	azaharArmcadeSection = "Armcade"
	azaharUpdatesDir     = "UpdatesDir"
	azaharStorage        = "Data%20Storage" // QSettings' "Data Storage"
)

// azaharTitleHighs are the title/ folders of updates and DLC, the ones armcade links into: a game's own folder holds
// its saves.
var azaharTitleHighs = []string{"0004000e", "0004008c"}

// azaharTitleDir returns the SD card's title/ folder Azahar installs titles in: in its data folder, or the one its
// config names (use_custom_storage).
func azaharTitleDir(home Home, f *ini.File) string {
	sdmc := filepath.Join(home.Data, "azahar-emu", "sdmc")
	custom, _ := f.Get(azaharStorage, "use_custom_storage")
	def, _ := f.Get(azaharStorage, `use_custom_storage\default`)
	if dir, _ := f.Get(azaharStorage, "sdmc_directory"); custom == "true" && def != "true" && dir != "" {
		sdmc = qtUnquote(dir)
	}
	zeros := strings.Repeat("0", 32) // the IDs of the console and its SD card, Azahar's always
	return filepath.Join(sdmc, "Nintendo 3DS", zeros, zeros, "title")
}

// readAzaharUpdatesDir returns the updates folder kept in qt-config.ini, "" when none.
func readAzaharUpdatesDir(f *ini.File) string {
	dir, _ := f.Get(azaharArmcadeSection, azaharUpdatesDir)
	return qtUnquote(dir)
}

// setAzaharUpdatesDir keeps dir in f, or with "" removes it.
func setAzaharUpdatesDir(f *ini.File, dir string) {
	if dir == "" {
		f.Delete(azaharArmcadeSection, azaharUpdatesDir)
		return
	}
	f.Set(azaharArmcadeSection, azaharUpdatesDir, qtString(dir))
}

// linkN3DSTitles makes titleDir hold a link, <high>/<low>, to each update and DLC installed in dir (its subfolders
// too), the newest version of each title; and no link into old or dir to anything else: a title removed, replaced
// by a newer one, or of a folder no longer the updates folder. A title titleDir already holds otherwise (one Azahar
// installed, the user's link elsewhere) is left alone and stays the one Azahar reads. While dir cannot be read (a
// card not in), its links stay as they are, to work again with it. old or dir may be "".
func linkN3DSTitles(titleDir, old, dir string) error {
	want := map[string]string{} // <high>/<low> → installed title
	readable := false
	if dir != "" {
		found, err := n3dsTitles(dir)
		readable = err == nil
		newest := map[string]int{}
		for _, f := range found {
			name := systems.N3DSTitleDir(f.Identity)
			if v, seen := newest[name]; name == "" || f.Version == nil || seen && v >= *f.Version {
				continue
			}
			newest[name], want[name] = *f.Version, f.Path
		}
	}
	have := map[string]bool{}
	for _, high := range azaharTitleHighs {
		entries, err := os.ReadDir(filepath.Join(titleDir, high))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		for _, e := range entries {
			name := filepath.Join(high, e.Name())
			path := filepath.Join(titleDir, name)
			target, err := os.Readlink(path)
			switch {
			case err != nil: // not a link: a title Azahar installed
			case inDir(target, dir) && (!readable || want[name] == target):
			case inDir(target, dir) || inDir(target, old):
				if err := os.Remove(path); err != nil {
					return err
				}
				continue
			}
			have[name] = true
		}
	}
	for name, target := range want {
		if have[name] {
			continue
		}
		path := filepath.Join(titleDir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.Symlink(target, path); err != nil {
			return err
		}
	}
	return nil
}

// n3dsTitles returns the installed updates and DLC under dir, in lexical order, without walking into them or into
// hidden folders (a copy under way). A CIA is not one: games copy unpacks it.
func n3dsTitles(dir string) ([]systems.File, error) {
	if _, err := os.ReadDir(dir); err != nil {
		return nil, err
	}
	var found []systems.File
	n3ds := []systems.System{systems.N3DS{}}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil || !d.IsDir():
			return nil // an unreadable subfolder must not hide the others
		case path != dir && strings.HasPrefix(d.Name(), "."):
			return filepath.SkipDir
		case len(systems.FolderCandidates(n3ds, path)) == 0:
			return nil
		}
		if f, err := systems.Recognise(n3ds, path); err == nil && f.Kind != systems.KindGame {
			found = append(found, f)
		}
		return filepath.SkipDir
	})
	return found, err
}

// inDir reports whether path is dir or inside it; never for a dir "".
func inDir(path, dir string) bool {
	if dir == "" {
		return false
	}
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
