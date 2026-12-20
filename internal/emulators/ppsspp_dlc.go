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

// PPSSPP reads a game's DLC from its memory stick only, PSP/GAME/<ID>/, as a PSP does: it has no folder to point at.
// So armcade keeps the updates folder in ppsspp.ini, in a section of its own that PPSSPP keeps as it is (it loads
// the file before saving it), and links each DLC folder found in it into PSP/GAME, under the name the game opens it
// by: when the setting changes, and before each run, as Eden scans its folder when it boots a game. The DLC stays
// where the user keeps it, on the memory stick of every build that shares the config.
const (
	ppssppArmcadeSection = "Armcade"
	ppssppUpdatesDir     = "UpdatesDir"
)

// ppssppGameDir is the memory stick's PSP/GAME, where the PSP keeps PSN games and DLC.
func ppssppGameDir(userConfig string) string {
	return filepath.Join(userConfig, "ppsspp", "PSP", "GAME")
}

// readPPSSPPUpdatesDir returns the updates folder kept in ppsspp.ini, "" when none.
func readPPSSPPUpdatesDir(f *ini.File) string {
	dir, _ := f.Get(ppssppArmcadeSection, ppssppUpdatesDir)
	return dir
}

// setPPSSPPUpdatesDir keeps dir in f, or with "" removes it.
func setPPSSPPUpdatesDir(f *ini.File, dir string) {
	if dir == "" {
		f.Delete(ppssppArmcadeSection, ppssppUpdatesDir)
		return
	}
	f.Set(ppssppArmcadeSection, ppssppUpdatesDir, dir)
}

// linkPSPDLC makes PSP/GAME hold a link to each DLC folder in dir (its subfolders too), and no link into old or
// dir to anything else: a DLC removed or renamed, a folder no longer the updates folder. A name PSP/GAME already
// holds otherwise (a real folder, the user's link elsewhere) is left alone, and of two DLC folders of one name the
// first found is linked. While dir cannot be read (a card not in), its links stay as they are, to work again with
// it. old or dir may be "".
func linkPSPDLC(gameDir, old, dir string) error {
	want := map[string]string{} // link name → DLC folder
	readable := false
	if dir != "" {
		found, err := pspDLC(dir)
		readable = err == nil
		for _, f := range found {
			name := pspDLCLinkName(f)
			if _, taken := want[name]; name != "" && !taken {
				want[name] = f.Path
			}
		}
	}
	entries, err := os.ReadDir(gameDir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	have := map[string]bool{}
	for _, e := range entries {
		path := filepath.Join(gameDir, e.Name())
		target, err := os.Readlink(path)
		switch {
		case err != nil: // not a link: the user's own folder
		case under(target, dir) && (!readable || want[e.Name()] == target):
		case under(target, dir) || under(target, old):
			if err := os.Remove(path); err != nil {
				return err
			}
			continue
		}
		have[e.Name()] = true
	}
	for name, target := range want {
		if have[name] {
			continue
		}
		if err := os.MkdirAll(gameDir, 0o755); err != nil {
			return err
		}
		if err := os.Symlink(target, filepath.Join(gameDir, name)); err != nil {
			return err
		}
	}
	return nil
}

// pspDLC returns the PSP DLC folders under dir, in lexical order, without walking into them or into hidden folders
// (a copy under way).
func pspDLC(dir string) ([]systems.File, error) {
	if _, err := os.ReadDir(dir); err != nil {
		return nil, err
	}
	var found []systems.File
	psp := []systems.System{systems.PSP{}}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil || !d.IsDir():
			return nil // an unreadable subfolder must not hide the others
		case path != dir && strings.HasPrefix(d.Name(), "."):
			return filepath.SkipDir
		case len(systems.FolderCandidates(psp, path)) == 0:
			return nil
		}
		if f, err := systems.Recognise(psp, path); err == nil && f.Kind == systems.KindDLC {
			found = append(found, f)
		}
		return filepath.SkipDir
	})
	return found, err
}

// pspDLCLinkName returns the name a DLC folder goes by in PSP/GAME: its own, when it starts with its game's ID as
// on a memory stick, else that ID; "" when it has neither.
func pspDLCLinkName(f systems.File) string {
	if systems.PSPDLCName(f.Path) != "" {
		return filepath.Base(f.Path)
	}
	id, _ := strings.CutPrefix(f.Base, string(systems.PSPID)+":")
	return id
}

// under reports whether path is dir or inside it; never for a dir "".
func under(path, dir string) bool {
	if dir == "" {
		return false
	}
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
