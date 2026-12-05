package systems

import "testing"

// ngpROM returns the header of a Neo Geo Pocket ROM with the given licence text and colour flag.
func ngpROM(licence string, color byte) []byte {
	rom := make([]byte, 0x40)
	copy(rom, licence)
	rom[0x23] = color
	return rom
}

func TestOtherCartridges(t *testing.T) {
	a78 := append([]byte("\x01ATARI7800"), make([]byte, 118)...)
	recogniseROMs(t, []rom{
		{"pc engine", "g.pce", []byte("rom"), PCEngineID, ""},
		{"atari 2600", "g.a26", []byte("rom"), Atari2600ID, ""},
		{"atari 2600 empty", "g.a26", nil, "", ""},

		{"atari 7800", "g.a78", a78, Atari7800ID, ""},
		{"atari 7800 without a header", "g.a78", make([]byte, 128), "", ""},
		{"atari 7800 too short", "g.a78", a78[:5], "", ""},

		{"lynx", "g.lnx", []byte("LYNX\x00\x04"), AtariLynxID, ""},
		{"lynx without a header", "g.lnx", []byte("rom data"), "", ""},
		{"lynx too short", "g.lnx", []byte("LY"), "", ""},

		{"neo geo pocket", "g.ngp", ngpROM("COPYRIGHT BY SNK CORPORATION", 0x00), NGPID, ""},
		{"neo geo pocket color", "g.ngc", ngpROM(" LICENSED BY SNK CORPORATION", 0x10), NGPCID, ""},
		{"neo geo pocket color, named .ngp", "g.ngp", ngpROM("COPYRIGHT BY SNK CORPORATION", 0x10), NGPCID, ""},
		{"neo geo pocket, named .ngpc", "g.ngpc", ngpROM("COPYRIGHT BY SNK CORPORATION", 0x00), NGPID, ""},
		{"neo geo pocket without the licence", "g.ngp", ngpROM("COPYRIGHT BY SEGA", 0x00), "", ""},
		{"neo geo pocket too short", "g.ngp", []byte("COPYRIGHT BY SNK CORPORATION"), "", ""},

		{"wonderswan", "g.ws", []byte("rom"), WonderSwanID, ""},
		{"wonderswan color", "g.wsc", []byte("rom"), WonderSwanColorID, ""},
	})
}

func TestABinWithoutAHeaderIsNoCartridge(t *testing.T) {
	for name, data := range map[string][]byte{
		"an atari 2600 rom":  make([]byte, 4096),
		"an atari 7800 dump": append([]byte("\x01ATARI7800"), make([]byte, 118)...),
		"a lynx dump":        []byte("LYNX\x00\x04"),
	} {
		if f, err := Recognise(everySystem(), write(t, "g.bin", data)); err == nil {
			t.Errorf("%s named .bin: recognised as %s", name, f.System)
		}
	}
}
