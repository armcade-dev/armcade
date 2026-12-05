package systemstest

// GBHeader returns the first 0x150 bytes of a Game Boy ROM with a valid header checksum and the given CGB flag
// (0x00: Game Boy, 0x80: both, 0xC0: Game Boy Color only). The Nintendo logo is left blank.
func GBHeader(cgbFlag byte) []byte {
	h := make([]byte, 0x150)
	copy(h[0x134:], "TETRIS")
	h[0x143] = cgbFlag
	for _, b := range h[0x134:0x14D] {
		h[0x14D] -= b + 1
	}
	return h
}

// GBAHeader returns the 0xC0-byte header of a Game Boy Advance ROM of game code ("AMKE"), with its fixed byte and
// a valid complement check.
func GBAHeader(gameCode string) []byte {
	h := make([]byte, 0xC0)
	copy(h[0xA0:], "MARIOKART")
	copy(h[0xAC:0xB0], gameCode)
	h[0xB2] = 0x96
	h[0xBD] = 0x100 - 0x19
	for _, b := range h[0xA0:0xBD] {
		h[0xBD] -= b
	}
	return h
}

// N64Header returns the 0x40-byte header of a Nintendo 64 ROM of game code ("NSME") as a dump of extension ext
// holds it: ".z64" big endian, ".v64" with each pair of bytes swapped, ".n64" little endian.
func N64Header(gameCode, ext string) []byte {
	h := make([]byte, 0x40)
	copy(h, "\x80\x37\x12\x40")
	copy(h[0x20:], "SUPER MARIO 64")
	copy(h[0x3B:0x3F], gameCode)
	flip := map[string]int{".z64": 0, ".v64": 1, ".n64": 3}[ext]
	out := make([]byte, len(h))
	for i := range h {
		out[i] = h[i^flip]
	}
	return out
}
