package emulators

import (
	"path/filepath"
	"strings"

	"github.com/armcade-dev/armcade/internal/ini"
	"github.com/armcade-dev/armcade/internal/systems"
)

// Azahar reads a game's update and DLC only as titles installed on its SD card, title/<high>/<low>/, and boots no
// CIA. games copy unpacks a CIA into the folder Azahar would install it as (see systems.N3DSUnpack), and armcade
// links it there (see extraLinks) from the updates folder, kept in qt-config.ini.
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

// n3dsTitleLinks returns the links the updates and DLC installed in dir ask for in titleDir, <high>/<low>, the newest
// version of each title. A title Azahar installed itself stays the one it reads.
func n3dsTitleLinks(titleDir, dir string) extraLinks {
	found, read := findExtras(dir, systems.N3DS{})
	want, newest := map[string]string{}, map[string]int{}
	for _, f := range found {
		name := systems.N3DSTitleDir(f.Identity)
		if v, seen := newest[name]; name == "" || f.Version == nil || seen && v >= *f.Version {
			continue
		}
		newest[name], want[name] = *f.Version, f.Path
	}
	// Those folders hold nothing but updates and DLC: a link there into an updates folder is armcade's, even to a
	// title Azahar uninstalled, which it does through the link, leaving the folder empty.
	return extraLinks{root: titleDir, parents: azaharTitleHighs, want: want, read: read,
		ours: func(string) bool { return true }}
}
