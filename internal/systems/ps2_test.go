package systems

import (
	"testing"

	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

func TestPS2(t *testing.T) {
	gt4 := systemstest.PS2Disc("SCES_515.78")
	tests := []struct {
		name, file string
		data       []byte
		ok         bool
		identity   string
	}{
		{"a game", "game.iso", systemstest.PS2Disc("SLUS_200.62"), true, "ps2:SLUS-20062"},
		{"a dvd chd", "game.chd", systemstest.CHD(gt4, ""), true, "ps2:SCES-51578"},
		{"a cd chd", "game.chd", systemstest.CHD(gt4, "MODE2_RAW"), true, "ps2:SCES-51578"},
		{"a cso", "game.cso", systemstest.CSO(gt4), true, "ps2:SCES-51578"},
		{"an odd boot path", "game.iso",
			systemstest.ISO("PLAYSTATION", map[string]string{"SYSTEM.CNF": "BOOT2 = cdrom0:\\GAME.ELF;1"}), true, ""},
		{"a playstation 1 disc", "game.iso",
			systemstest.ISO("PLAYSTATION", map[string]string{"SYSTEM.CNF": "BOOT = cdrom:\\SCUS_944.26;1"}), false, ""},
		{"another console's iso", "game.iso", systemstest.ISO("WIN32", map[string]string{"SYSTEM.CNF": "BOOT2 = x"}),
			false, ""},
		{"no system.cnf", "game.iso", systemstest.ISO("PLAYSTATION", map[string]string{"README.TXT": "hi"}), false, ""},
		{"a chd that is not one", "game.chd", []byte("not a chd"), false, ""},
	}
	for _, tt := range tests {
		f, err := Recognise([]System{PS2{}}, write(t, tt.file, tt.data))
		if ok := err == nil; ok != tt.ok || f.Identity != tt.identity || (ok && f.System != PS2ID) {
			t.Errorf("%s: got %+v, %v; want ok %v, %q", tt.name, f, err, tt.ok, tt.identity)
		}
	}
}

// The CRC PCSX2 names a game's settings after: the XOR of the boot ELF's 32-bit little-endian words, a last partial
// word left out, whatever folder the ELF is in and in whatever container the disc is.
func TestPS2BootCRC(t *testing.T) {
	elf := "\x01\x00\x00\x00\x02\x00\x00\x10\xff"
	cnf := func(boot string) string { return "BOOT2 = cdrom0:\\" + boot + ";1\r\nVER = 1.00\r\n" }
	nested := systemstest.ISO("PLAYSTATION", map[string]string{"SYSTEM.CNF": cnf("DATA\\MAIN.ELF"), "DATA/MAIN.ELF": elf})
	tests := []struct {
		name, file string
		data       []byte
		crc        uint32
		ok         bool
	}{
		{"an iso", "game.iso", systemstest.ISO("PLAYSTATION",
			map[string]string{"SYSTEM.CNF": cnf("SLUS_200.62"), "SLUS_200.62": elf}), 0x10000003, true},
		{"an elf in a folder", "game.iso", nested, 0x10000003, true},
		{"a chd", "game.chd", systemstest.CHD(nested, ""), 0x10000003, true},
		{"a cso", "game.cso", systemstest.CSO(nested), 0x10000003, true},
		{"a playstation 1 disc", "game.iso",
			systemstest.ISO("PLAYSTATION", map[string]string{"SYSTEM.CNF": "BOOT = cdrom:\\SCUS_944.26;1"}), 0, false},
		{"no elf", "game.iso", systemstest.ISO("PLAYSTATION", map[string]string{"SYSTEM.CNF": cnf("GONE.ELF")}), 0, false},
		{"not a disc", "game.iso", []byte("not an iso"), 0, false},
	}
	for _, tt := range tests {
		crc, ok, err := PS2BootCRC(write(t, tt.file, tt.data))
		if err != nil || ok != tt.ok || crc != tt.crc {
			t.Errorf("%s: got %08X, %v, %v; want %08X, %v", tt.name, crc, ok, err, tt.crc, tt.ok)
		}
	}
}
