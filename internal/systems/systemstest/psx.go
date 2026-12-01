package systemstest

// PSXDisc returns a PlayStation disc whose SYSTEM.CNF boots serial ("SCUS_944.26").
func PSXDisc(serial string) []byte {
	return ISO("PLAYSTATION", map[string]string{
		"SYSTEM.CNF": "BOOT = cdrom:\\" + serial + ";1\r\nTCB = 4\r\nEVENT = 10\r\nSTACK = 801FFFF0\r\n",
		serial:       "a PS-X EXE",
	})
}

// RawBin returns iso as a MODE2/2352 track: each 2048-byte sector after a sync pattern, a header and a subheader
// (24 bytes) and before its error correction (280), as a .bin holds a CD.
func RawBin(iso []byte) []byte {
	const sector, raw = 2048, 2352
	out := make([]byte, 0, len(iso)/sector*raw)
	for i := 0; i < len(iso); i += sector {
		s := make([]byte, raw)
		copy(s, "\x00\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\x00")
		s[15] = 2 // mode 2
		copy(s[24:], iso[i:min(len(iso), i+sector)])
		out = append(out, s...)
	}
	return out
}
