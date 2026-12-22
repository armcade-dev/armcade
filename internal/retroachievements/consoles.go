package retroachievements

import (
	"archive/zip"
	"path/filepath"
	"strings"

	"github.com/armcade-dev/armcade/internal/systems"
)

// consoles are rcheevos' console ids (rc_consoles.h) by system. Switch, Switch 2, 3DS, PS3, Xbox and Xbox 360 have none:
// RetroAchievements has no sets for them.
var consoles = map[systems.ID]uint32{
	systems.NESID: 7, systems.SNESID: 3, systems.GBID: 4, systems.GBCID: 6, systems.GBAID: 5, systems.N64ID: 2,
	systems.VirtualBoyID: 28, systems.NDSID: 18, systems.GameCubeID: 16, systems.WiiID: 19,
	systems.MegaDriveID: 1, systems.Sega32XID: 10, systems.MasterSystemID: 11, systems.GameGearID: 15,
	systems.SG1000ID: 33, systems.SegaCDID: 9, systems.PCEngineID: 8, systems.Atari2600ID: 25,
	systems.Atari7800ID: 51, systems.AtariLynxID: 13, systems.NGPID: 14, systems.NGPCID: 14,
	systems.WonderSwanID: 53, systems.WonderSwanColorID: 53, systems.PSXID: 12, systems.PS2ID: 21,
	systems.PSPID: 41, systems.DreamcastID: 40,
}

// ConsoleOf returns the RetroAchievements console of a system, and false for one without sets.
func ConsoleOf(s systems.ID) (uint32, bool) {
	c, ok := consoles[s]
	return c, ok
}

// famicomDiskSystem is rcheevos' console of Famicom Disk System disks, which armcade runs as NES games.
const famicomDiskSystem = 81

// ConsoleOfFile returns the console the game at path of system s is hashed and looked up under: its system's, but
// RetroAchievements lists a Famicom Disk System disk (.fds, bare or the only file of a zip) under a console of its
// own. A zip that cannot be read gives its system's console; hashing it then fails.
func ConsoleOfFile(s systems.ID, path string) (uint32, bool) {
	if !strings.EqualFold(filepath.Ext(path), ".zip") {
		return consoleOfName(s, path)
	}
	r, err := zip.OpenReader(path)
	if err != nil {
		return ConsoleOf(s)
	}
	defer func() { _ = r.Close() }()
	if entry, ok := systems.OnlyFile(&r.Reader); ok {
		return consoleOfName(s, entry.Name)
	}
	return ConsoleOf(s)
}

// consoleOfName returns the console of a game of system s whose file (a zip's entry, for a zip) is named name.
func consoleOfName(s systems.ID, name string) (uint32, bool) {
	if s == systems.NESID && strings.EqualFold(filepath.Ext(name), ".fds") {
		return famicomDiskSystem, true
	}
	return ConsoleOf(s)
}
