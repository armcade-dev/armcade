package systemstest

// MegaDriveROM returns the first 0x200 bytes of a Mega Drive or 32X ROM: vectors, then a header naming console
// ("SEGA MEGA DRIVE", "SEGA 32X") and serial ("GM 00001009-00").
func MegaDriveROM(console, serial string) []byte {
	rom := make([]byte, 0x200)
	for i := range rom[0x100:] {
		rom[0x100+i] = ' '
	}
	copy(rom[0x100:0x110], console)
	copy(rom[0x180:0x18E], serial)
	return rom
}

// SMD returns rom as a Super Magic Drive dump: its 512-byte header, then rom, padded to 16 KiB blocks, each with
// its odd bytes first and its even ones after.
func SMD(rom []byte) []byte {
	const block = 0x4000
	padded := make([]byte, (len(rom)+block-1)/block*block)
	copy(padded, rom)
	out := make([]byte, 0x200+len(padded))
	out[0] = byte(len(padded) / block)
	out[1], out[8], out[9] = 3, 0xAA, 0xBB
	for i, b := range padded {
		at := 0x200 + i/block*block + i%block/2
		if i%2 == 0 {
			at += block / 2
		}
		out[at] = b
	}
	return out
}

// MasterSystemROM returns a Master System or Game Gear ROM of size bytes with a "TMR SEGA" header at its end
// whose region nibble is region (4: Master System export, 7: Game Gear international).
func MasterSystemROM(size int, region byte) []byte {
	rom := make([]byte, size)
	copy(rom[size-0x10:], "TMR SEGA")
	rom[size-1] = region << 4
	return rom
}
