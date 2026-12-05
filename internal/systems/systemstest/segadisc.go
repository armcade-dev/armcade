package systemstest

// SegaCDTrack returns the first 2048-byte sector of a Sega CD's data track: the disc's magic, then a Mega Drive
// header at 0x100.
func SegaCDTrack() []byte {
	s := make([]byte, 2048)
	copy(s, "SEGADISCSYSTEM  ")
	copy(s[0x100:], "SEGA MEGA DRIVE ")
	return s
}

// DreamcastBoot returns the start of a Dreamcast boot sector (IP.BIN) of product number product ("MK-51058"), as
// the 2048 bytes of data of a sector, or as a raw 2352-byte one, its sync and header first.
func DreamcastBoot(product string, raw bool) []byte {
	s := make([]byte, 2048)
	copy(s, "SEGA SEGAKATANA SEGA ENTERPRISES")
	copy(s[0x40:0x4A], product+"          ")
	if !raw {
		return s
	}
	out := make([]byte, 2352)
	copy(out, "\x00\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\x00")
	out[15] = 1 // mode 1
	copy(out[16:], s)
	return out
}
