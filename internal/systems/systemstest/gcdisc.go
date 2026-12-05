package systemstest

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
)

// Disc returns the header of a GameCube or Wii disc of game id (6 characters), as an ISO starts.
func Disc(id string, wii bool) []byte {
	h := make([]byte, 0x400)
	copy(h, id)
	if wii {
		binary.BigEndian.PutUint32(h[0x18:], 0x5D1C9EA3)
	} else {
		binary.BigEndian.PutUint32(h[0x1C:], 0xC2339F3D)
	}
	return h
}

// RVZ returns an RVZ (or WIA: magic "WIA\x01") holding disc: Dolphin's header 1, then header 2 with the disc
// header's copy.
func RVZ(magic string, disc []byte) []byte {
	b := make([]byte, 0x58+0x80+0x100)
	copy(b, magic)
	binary.BigEndian.PutUint32(b[0x48:], 2) // disc type, informative here
	copy(b[0x58:], disc[:0x80])
	return b
}

// GCZ returns a GCZ of one block holding disc, compressed with zlib unless raw.
func GCZ(disc []byte, raw bool) []byte {
	block := disc
	pointer := uint64(0)
	if raw {
		pointer |= 1 << 63
	} else {
		var z bytes.Buffer
		w := zlib.NewWriter(&z)
		_, _ = w.Write(disc)
		_ = w.Close()
		block = z.Bytes()
	}
	h := make([]byte, 32+12, 32+12+len(block))
	binary.LittleEndian.PutUint32(h[0:], 0xB10BC001)
	binary.LittleEndian.PutUint64(h[8:], uint64(len(block)))
	binary.LittleEndian.PutUint64(h[16:], uint64(len(disc)))
	binary.LittleEndian.PutUint32(h[24:], uint32(len(disc)))
	binary.LittleEndian.PutUint32(h[28:], 1)
	binary.LittleEndian.PutUint64(h[32:], pointer)
	return append(h, block...)
}

// WBFS returns a WBFS image holding disc, with 512-byte hard disk sectors.
func WBFS(disc []byte) []byte {
	b := make([]byte, 0x200, 0x200+len(disc))
	copy(b, "WBFS")
	b[8] = 9 // 1 << 9 = 0x200
	return append(b, disc...)
}

// CISO returns a CISO image holding disc: the 0x8000-byte block map, then the disc.
func CISO(disc []byte) []byte {
	b := make([]byte, 0x8000, 0x8000+len(disc))
	copy(b, "CISO")
	b[8] = 1 // block 0 used
	return append(b, disc...)
}
