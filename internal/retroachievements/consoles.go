package retroachievements

import "github.com/armcade-dev/armcade/internal/systems"

// consoles are rcheevos' console ids (rc_consoles.h) by system. Switch, 3DS, PS3, Xbox and Xbox 360 have none:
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
