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

// N3DSContent is a content of a 3DS title, for TMD and CIA fixtures: its bytes, and the flags its TMD gives it.
type N3DSContent struct {
	Data      []byte
	Encrypted bool
	Optional  bool // a DLC's
	Absent    bool // left out of the CIA, as a DLC CIA may
}

// N3DSTMD returns the TMD of a title: an RSA-2048 signature (zeros), its header and a chunk record per content,
// whose ID is 0x10 + its index.
func N3DSTMD(titleID uint64, version uint16, contents []N3DSContent) []byte {
	const sig = 4 + 0x100 + 0x3C
	b := make([]byte, sig+0xC4+64*0x24+len(contents)*0x30)
	binary.BigEndian.PutUint32(b, 0x10004)
	binary.BigEndian.PutUint64(b[sig+0x4C:], titleID)
	binary.BigEndian.PutUint16(b[sig+0x9C:], version)
	binary.BigEndian.PutUint16(b[sig+0x9E:], uint16(len(contents)))
	for i, c := range contents {
		r := b[sig+0xC4+64*0x24+i*0x30:]
		binary.BigEndian.PutUint32(r, uint32(0x10+i))
		binary.BigEndian.PutUint16(r[4:], uint16(i))
		var typ uint16
		if c.Encrypted {
			typ |= 0x0001
		}
		if c.Optional {
			typ |= 0x4000
		}
		binary.BigEndian.PutUint16(r[6:], typ)
		binary.BigEndian.PutUint64(r[8:], uint64(len(c.Data)))
	}
	return b
}

// N3DSCIA returns a CIA of a title: its header, a certificate chain and a ticket (zeros), its TMD, then the
// contents present, each section aligned to 64 bytes.
func N3DSCIA(titleID uint64, version uint16, contents []N3DSContent) []byte {
	align := func(b []byte) []byte { return append(b, make([]byte, (64-len(b)%64)%64)...) }
	tmd := N3DSTMD(titleID, version, contents)
	h := make([]byte, 0x2020)
	binary.LittleEndian.PutUint32(h, 0x2020)
	binary.LittleEndian.PutUint32(h[8:], 0xA00)
	binary.LittleEndian.PutUint32(h[0xC:], 0x350)
	binary.LittleEndian.PutUint32(h[0x10:], uint32(len(tmd)))
	var data []byte
	for i, c := range contents {
		if c.Absent {
			continue
		}
		h[0x20+i/8] |= 0x80 >> (i % 8)
		data = append(data, c.Data...)
	}
	binary.LittleEndian.PutUint64(h[0x18:], uint64(len(data)))
	b := align(h)
	b = align(append(b, make([]byte, 0xA00)...))
	b = align(append(b, make([]byte, 0x350)...))
	b = align(append(b, tmd...))
	return append(b, data...)
}

// N3DSUpdate returns the contents of an update of the game of programID: its executable (an NCCH of the update's
// ID), decrypted or not, and a manual.
func N3DSUpdate(programID uint64, decrypted bool) []N3DSContent {
	return []N3DSContent{{Data: NCCH(programID&0xFFFFFFFF|0x0004000E<<32, decrypted)}, {Data: make([]byte, 0x400)}}
}

// N3DSDLC returns the contents of a DLC of the game of programID: its first content, then n optional ones.
func N3DSDLC(programID uint64, n int) []N3DSContent {
	id := programID&0xFFFFFFFF | 0x0004008C<<32
	out := make([]N3DSContent, 1, 1+n)
	out[0] = N3DSContent{Data: NCCH(id, true)}
	for range n {
		out = append(out, N3DSContent{Data: NCCH(id, true), Optional: true})
	}
	return out
}
