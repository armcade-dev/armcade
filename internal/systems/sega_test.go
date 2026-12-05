package systems

import (
	"testing"

	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

func TestSegaCartridges(t *testing.T) {
	sonic := systemstest.MegaDriveROM("SEGA MEGA DRIVE", "GM 00001009-00")
	doom := systemstest.MegaDriveROM("SEGA 32X", "GM MK-84506-00")
	recogniseROMs(t, []rom{
		{"megadrive", "g.md", sonic, MegaDriveID, "megadrive:00001009-00"},
		{"megadrive as .bin", "g.bin", sonic, MegaDriveID, "megadrive:00001009-00"},
		{"genesis", "g.gen", systemstest.MegaDriveROM("SEGA GENESIS", "GM T-50396 -01"), MegaDriveID,
			"megadrive:T-50396-01"},
		{"megadrive, a space first", "g.md", systemstest.MegaDriveROM(" SEGA MEGA DRIVE", "GM 00001009-00"),
			MegaDriveID, "megadrive:00001009-00"},
		{"megadrive interleaved", "g.smd", systemstest.SMD(sonic), MegaDriveID, "megadrive:00001009-00"},
		{"megadrive plain, named .smd", "g.smd", sonic, MegaDriveID, "megadrive:00001009-00"},
		{"megadrive homebrew", "g.md", systemstest.MegaDriveROM("SEGA MEGA DRIVE", "GM 00000000-00"), MegaDriveID, ""},
		{"megadrive without a serial", "g.md", systemstest.MegaDriveROM("SEGA MEGA DRIVE", ""), MegaDriveID, ""},
		{"megadrive without a header", "g.md", make([]byte, 0x200), "", ""},
		{"megadrive too short", "g.md", sonic[:0x102], "", ""},
		{"a cartridge of another console as .bin", "g.bin", make([]byte, 0x8000), "", ""},
		{"a sega cd track as .bin", "g.bin", append([]byte("SEGADISCSYSTEM  "), sonic[0x10:]...), "", ""},

		{"32x", "g.32x", doom, Sega32XID, "sega32x:MK-84506-00"},
		{"32x as .bin", "g.bin", doom, Sega32XID, "sega32x:MK-84506-00"},
		{"a megadrive game named .32x", "g.32x", sonic, "", ""},

		{"master system", "g.sms", systemstest.MasterSystemROM(0x8000, 4), MasterSystemID, ""},
		{"master system, header at 16 KiB", "g.sms", systemstest.MasterSystemROM(0x4000, 3), MasterSystemID, ""},
		{"master system without a header", "g.sms", make([]byte, 0x2000), MasterSystemID, ""},
		{"master system, tiny", "g.sms", []byte("rom"), MasterSystemID, ""},
		{"game gear", "g.gg", systemstest.MasterSystemROM(0x8000, 7), GameGearID, ""},
		{"game gear without a header", "g.gg", make([]byte, 0x8000), GameGearID, ""},
		{"game gear by its header, named .sms", "g.sms", systemstest.MasterSystemROM(0x8000, 6), GameGearID, ""},
		{"master system by its header, named .gg", "g.gg", systemstest.MasterSystemROM(0x8000, 4), MasterSystemID, ""},
		{"a region of neither console", "g.gg", systemstest.MasterSystemROM(0x8000, 0), GameGearID, ""},
		{"master system empty", "g.sms", nil, "", ""},

		{"sg-1000", "g.sg", []byte("rom"), SG1000ID, ""},
	})
}
