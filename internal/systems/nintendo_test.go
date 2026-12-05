package systems

import (
	"testing"

	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

func TestNintendoCartridges(t *testing.T) {
	gb := systemstest.GBHeader(0x00)
	gba := systemstest.GBAHeader("AMKE")
	z64 := systemstest.N64Header("NSME", ".z64")
	recogniseROMs(t, []rom{
		{"nes", "g.nes", []byte("NES\x1a\x02\x01"), NESID, ""},
		{"nes, uppercase extension", "G.NES", []byte("NES\x1a\x02\x01"), NESID, ""},
		{"nes unif", "g.unf", []byte("UNIF\x07"), NESID, ""},
		{"nes disk with a header", "g.fds", []byte("FDS\x1a\x01"), NESID, ""},
		{"nes disk without one", "g.fds", []byte("\x01*NINTENDO-HVC*\x01"), NESID, ""},
		{"nes without magic", "g.nes", []byte("not a rom"), "", ""},
		{"nes too short", "g.nes", []byte("NE"), "", ""},
		{"nes empty", "g.nes", nil, "", ""},

		{"snes", "g.sfc", make([]byte, 0x8000), SNESID, ""},
		{"snes with a copier header", "g.smc", make([]byte, 0x8200), SNESID, ""},
		{"snes too short", "g.sfc", make([]byte, 0x200), "", ""},

		{"gb", "g.gb", gb, GBID, ""},
		{"gb that runs on a gbc too", "g.gb", systemstest.GBHeader(0x80), GBID, ""},
		{"gbc by extension", "g.gbc", systemstest.GBHeader(0x80), GBCID, ""},
		{"gbc only, named .gb", "g.gb", systemstest.GBHeader(0xC0), GBCID, ""},
		{"gb wrong checksum", "g.gb", with(gb, 0x14D, gb[0x14D]+1), "", ""},
		{"gb too short", "g.gb", gb[:0x14D], "", ""},

		{"gba", "g.gba", gba, GBAID, "gba:AMKE"},
		{"gba without a game code", "g.gba", systemstest.GBAHeader("\x00\x00\x00\x00"), GBAID, ""},
		{"gba wrong complement", "g.gba", with(gba, 0xBD, gba[0xBD]+1), "", ""},
		{"gba without the fixed byte", "g.gba", with(gba, 0xB2, 0), "", ""},
		{"gba too short", "g.gba", gba[:0xB0], "", ""},

		{"n64 big endian", "g.z64", z64, N64ID, "n64:NSME"},
		{"n64 byte swapped", "g.v64", systemstest.N64Header("NSME", ".v64"), N64ID, "n64:NSME"},
		{"n64 little endian", "g.n64", systemstest.N64Header("NSME", ".n64"), N64ID, "n64:NSME"},
		{"n64 byte order against its extension", "g.z64", systemstest.N64Header("NSME", ".v64"), N64ID, "n64:NSME"},
		{"n64 homebrew", "g.z64", systemstest.N64Header("\x00\x00\x00\x00", ".z64"), N64ID, ""},
		{"n64 without magic", "g.z64", with(z64, 0, 0x81), "", ""},
		{"n64 too short", "g.z64", z64[:0x20], "", ""},

		{"virtual boy", "g.vb", []byte("rom"), VirtualBoyID, ""},
		{"virtual boy empty", "g.vb", nil, "", ""},
	})
}
