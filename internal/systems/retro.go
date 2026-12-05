package systems

// The other cartridge consoles, by ES-DE's folder names.
const (
	PCEngineID        ID = "pcengine"
	Atari2600ID       ID = "atari2600"
	Atari7800ID       ID = "atari7800"
	AtariLynxID       ID = "atarilynx"
	NGPID             ID = "ngp"
	NGPCID            ID = "ngpc"
	WonderSwanID      ID = "wonderswan"
	WonderSwanColorID ID = "wonderswancolor"
)

func otherCartridges() []System {
	ngp := []string{".ngp", ".ngc", ".ngpc"}
	return []System{
		cartridge{id: PCEngineID, extensions: []string{".pce"}},
		cartridge{id: Atari2600ID, extensions: []string{".a26"}},
		cartridge{id: Atari7800ID, extensions: []string{".a78"}, header: 10, match: matchAtari7800},
		cartridge{id: AtariLynxID, extensions: []string{".lnx"}, header: 4, match: matchLynx},
		cartridge{id: NGPID, extensions: ngp, header: ngpHeaderLen, match: matchNGP(NGPID)},
		cartridge{id: NGPCID, extensions: ngp, header: ngpHeaderLen, match: matchNGP(NGPCID)},
		// The WonderSwan's header is the ROM's last 10 bytes, which a zip would have to be inflated whole for: the
		// extension says whether a game is for the Color.
		cartridge{id: WonderSwanID, extensions: []string{".ws"}},
		cartridge{id: WonderSwanColorID, extensions: []string{".wsc"}},
	}
}

// matchAtari7800 takes a dump with the 128-byte header emulators need to know the cartridge's hardware.
func matchAtari7800(rom []byte, _ int64, _ string) (string, bool) {
	return "", field(rom, 1, 9) == "ATARI7800"
}

// matchLynx takes a dump with Handy's header.
func matchLynx(rom []byte, _ int64, _ string) (string, bool) {
	return "", field(rom, 0, 4) == "LYNX"
}

// Neo Geo Pocket header layout.
const (
	ngpLicence   = 16   // bytes of the licence text compared, of its 28
	ngpColor     = 0x23 // 0x10 on a game for the Neo Geo Pocket Color, 0x00 on a monochrome one
	ngpHeaderLen = 0x24
	ngpIsColor   = 0x10
)

// matchNGP takes a ROM that starts with SNK's licence text, as the console's BIOS demands: a Color game when its
// header says so, whatever the extension.
func matchNGP(console ID) func([]byte, int64, string) (string, bool) {
	return func(rom []byte, _ int64, _ string) (string, bool) {
		licence := field(rom, 0, ngpLicence)
		if len(rom) < ngpHeaderLen || (licence != "COPYRIGHT BY SNK" && licence != " LICENSED BY SNK") {
			return "", false
		}
		is := NGPID
		if rom[ngpColor] == ngpIsColor {
			is = NGPCID
		}
		return "", is == console
	}
}
