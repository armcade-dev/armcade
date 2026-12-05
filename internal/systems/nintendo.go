package systems

import "strings"

// Nintendo's cartridge consoles, by ES-DE's folder names.
const (
	NESID        ID = "nes"
	SNESID       ID = "snes"
	GBID         ID = "gb"
	GBCID        ID = "gbc"
	GBAID        ID = "gba"
	N64ID        ID = "n64"
	VirtualBoyID ID = "virtualboy"
)

func nintendoCartridges() []System {
	return []System{
		cartridge{id: NESID, extensions: []string{".nes", ".unf", ".unif", ".fds"}, header: 16, match: matchNES},
		cartridge{id: SNESID, extensions: []string{".sfc", ".smc"}, match: matchSNES},
		cartridge{id: GBID, extensions: gbExtensions(), header: gbHeaderLen, match: matchGB(GBID)},
		cartridge{id: GBCID, extensions: gbExtensions(), header: gbHeaderLen, match: matchGB(GBCID)},
		cartridge{id: GBAID, extensions: []string{".gba"}, header: gbaHeaderLen, match: matchGBA},
		cartridge{id: N64ID, extensions: []string{".z64", ".n64", ".v64"}, header: n64HeaderLen, match: matchN64},
		cartridge{id: VirtualBoyID, extensions: []string{".vb"}},
	}
}

// matchNES takes an iNES or NES 2.0 dump, a UNIF one, and a Famicom Disk System disk, with fwNES's header or
// without (its first block then starts the file).
func matchNES(rom []byte, _ int64, _ string) (string, bool) {
	for _, magic := range []string{"NES\x1a", "UNIF", "FDS\x1a", "\x01*NINTENDO-HVC*"} {
		if strings.HasPrefix(string(rom), magic) {
			return "", true
		}
	}
	return "", false
}

// snesMinSize is the smallest Super Nintendo ROM: one 32 KiB bank.
const snesMinSize = 0x8000

// matchSNES goes by the extension and a size a ROM can have, with or without a copier's 512-byte header. The ROM
// has no magic, and the checksum and its complement in the internal header, the usual heuristic, are wrong in
// translations, hacks and homebrew that run fine: refusing those would cost more than taking a stray .sfc.
func matchSNES(_ []byte, size int64, _ string) (string, bool) {
	return "", size >= snesMinSize
}

// Game Boy header layout (Pan Docs "The Cartridge Header").
const (
	gbTitle     = 0x134 // the checksum covers the header from here
	gbCGBFlag   = 0x143
	gbChecksum  = 0x14D
	gbHeaderLen = 0x150
	gbCGBOnly   = 0xC0 // the game runs on a Game Boy Color only
	gbColorExt  = ".gbc"
)

func gbExtensions() []string { return []string{".gb", gbColorExt} }

// matchGB takes a ROM whose header checksum is right, the check the console's boot ROM refuses to start without.
// The Nintendo logo before it is not compared: that would mean holding its bitmap here. A game for the Game Boy
// Color alone is gbc; one that runs on both (most .gbc dumps) is what its extension says.
func matchGB(console ID) func([]byte, int64, string) (string, bool) {
	return func(rom []byte, _ int64, ext string) (string, bool) {
		if len(rom) < gbHeaderLen {
			return "", false
		}
		var sum byte
		for _, b := range rom[gbTitle:gbChecksum] {
			sum -= b + 1
		}
		if sum != rom[gbChecksum] {
			return "", false
		}
		is := GBID
		if rom[gbCGBFlag] == gbCGBOnly || ext == gbColorExt {
			is = GBCID
		}
		return "", is == console
	}
}

// Game Boy Advance header layout (GBATEK "GBA Cartridge Header").
const (
	gbaTitle      = 0xA0 // the complement check covers the header from here
	gbaGameCode   = 0xAC
	gbaFixed      = 0xB2
	gbaComplement = 0xBD
	gbaHeaderLen  = 0xC0
	gbaFixedValue = 0x96
)

// matchGBA takes a ROM with the header's fixed byte and a right complement check; its identity is the game code
// ("gba:AMKE").
func matchGBA(rom []byte, _ int64, _ string) (string, bool) {
	if len(rom) < gbaHeaderLen || rom[gbaFixed] != gbaFixedValue {
		return "", false
	}
	sum := byte(0x100 - 0x19)
	for _, b := range rom[gbaTitle:gbaComplement] {
		sum -= b
	}
	if sum != rom[gbaComplement] {
		return "", false
	}
	return gameCode(field(rom, gbaGameCode, 4)), true
}

// Nintendo 64 header layout, in the console's own byte order (big endian, a .z64).
const (
	n64GameCode  = 0x3B // media, two characters of cartridge ID, region
	n64HeaderLen = 0x40
)

// matchN64 takes a ROM by its first four bytes, which also say the dump's byte order, whatever the extension; its
// identity is the game code ("n64:NSME").
func matchN64(rom []byte, _ int64, _ string) (string, bool) {
	if len(rom) < n64HeaderLen {
		return "", false
	}
	h := make([]byte, n64HeaderLen)
	switch field(rom, 0, 4) {
	case "\x80\x37\x12\x40": // big endian (.z64)
		copy(h, rom)
	case "\x37\x80\x40\x12": // each pair of bytes swapped (.v64)
		for i := range h {
			h[i] = rom[i^1]
		}
	case "\x40\x12\x37\x80": // little endian (.n64)
		for i := range h {
			h[i] = rom[i^3]
		}
	default:
		return "", false
	}
	return gameCode(field(h, n64GameCode, 4)), true
}

// gameCode returns code when it is one of Nintendo's four-character game codes, "" otherwise (homebrew leaves it
// blank).
func gameCode(code string) string {
	if !ndsGameCodeRE.MatchString(code) {
		return ""
	}
	return code
}
