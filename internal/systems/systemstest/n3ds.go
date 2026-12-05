package systemstest

import "encoding/binary"

// ncchNoCrypto is the NoCrypto bit of an NCCH's flags[7]: set on decrypted content.
const ncchNoCrypto = 0x04

// NCCH returns the 0x200-byte header of a 3DS executable (CXI) with programID, decrypted or not.
func NCCH(programID uint64, decrypted bool) []byte {
	b := make([]byte, 0x200)
	copy(b[0x100:], "NCCH")
	binary.LittleEndian.PutUint64(b[0x118:], programID)
	if decrypted {
		b[0x188+7] = ncchNoCrypto
	}
	return b
}

// NCSD returns a 3DS cartridge dump's header: the NCSD header, then the game's NCCH as partition 0 at media unit 1.
func NCSD(programID uint64, decrypted bool) []byte {
	b := make([]byte, 0x200, 0x400)
	copy(b[0x100:], "NCSD")
	binary.LittleEndian.PutUint32(b[0x120:], 1) // partition 0: offset in media units of 0x200
	binary.LittleEndian.PutUint32(b[0x124:], 1) // and size
	return append(b, NCCH(programID, decrypted)...)
}

// Z3DS returns the header of a compressed 3DS file whose content has the magic underlying ("NCSD", "NCCH", "3DSX",
// "CIA\x00"), laid out as a real .zcci: header of 0x20 bytes, then the metadata (titleinfo, maxframesize, date,
// compressor) and no zstd content. A programID of 0 leaves out the titleinfo item.
func Z3DS(underlying string, programID uint64) []byte {
	var meta []byte
	item := func(name string, data []byte) {
		meta = append(meta, 1, byte(len(name)), byte(len(data)), byte(len(data)>>8))
		meta = append(append(meta, name...), data...)
	}
	meta = append(meta, 1) // metadata version
	if programID != 0 {
		info := make([]byte, 24) // Service::AM::TitleInfo
		binary.LittleEndian.PutUint64(info, programID)
		item("titleinfo", info)
	}
	item("maxframesize", []byte{0, 0, 0x10, 0})
	item("date", []byte("2026-12-03T00:00:00Z"))
	item("compressor", []byte("azahar"))
	meta = append(meta, 0) // end of items
	h := make([]byte, 0x20, 0x20+len(meta))
	copy(h, "Z3DS")
	copy(h[4:], underlying)
	h[8] = 1
	binary.LittleEndian.PutUint16(h[0xA:], 0x20)
	binary.LittleEndian.PutUint32(h[0xC:], uint32(len(meta)))
	return append(h, meta...)
}
