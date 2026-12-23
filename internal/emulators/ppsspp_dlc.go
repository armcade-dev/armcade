package emulators

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/armcade-dev/armcade/internal/ini"
	"github.com/armcade-dev/armcade/internal/systems"
)

// PPSSPP reads a game's DLC from its memory stick, PSP/GAME/<ID>/, as a PSP does: armcade links it there (see
// extraLinks) from the updates folder, kept in ppsspp.ini.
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

// pspDLCLinks returns the links the DLC in dir asks for in PSP/GAME, each under the name its game opens it by. Of
// folders of one name, one already named so wins over a renamed one, then the nearest to dir, where games copy puts
// them.
func pspDLCLinks(gameDir, dir string) extraLinks {
	psp := systems.PSP{}
	found, read := findExtras(dir, psp)
	want := map[string]string{}
	for _, named := range []bool{true, false} {
		for _, f := range found {
			name := pspDLCLinkName(f)
			if _, taken := want[name]; !taken && named == (name == filepath.Base(f.Path)) {
				want[name] = f.Path
			}
		}
	}
	return extraLinks{root: gameDir, parents: []string{"."}, want: want, read: read, ours: func(target string) bool {
		f, err := systems.Recognise([]systems.System{psp}, target)
		return err == nil && f.Kind == systems.KindDLC
	}}
}

// pspDLCName is a DLC folder's name as a game opens it: its ID, which some follow with more letters and digits.
var pspDLCName = regexp.MustCompile(`^[A-Z]{4}\d{5}[A-Z0-9_]*$`)

// pspDLCLinkName returns the name a DLC folder goes by in PSP/GAME: its own when a game can open it by it, else its
// game's ID ("ULUS10418 - Rock Band DLC" is the user's name for it).
func pspDLCLinkName(f systems.File) string {
	if name := filepath.Base(f.Path); pspDLCName.MatchString(name) {
		return name
	}
	return strings.TrimPrefix(f.Base, string(systems.PSPID)+":")
}
