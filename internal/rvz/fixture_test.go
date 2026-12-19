package rvz

import (
	"encoding/binary"
	"os"
	"testing"
)

// fixtureISO is the GameCube disc the RVZ fixtures in testdata hold (made with dolphin-tool convert; see
// testdata/README.md): a header, a stretch of counting bytes, zeroes, and padding as discs have it, generated per
// 32 KiB block from a seed.
func fixtureISO() []byte {
	iso := make([]byte, 4<<20)
	copy(iso, "GARM01")
	binary.BigEndian.PutUint32(iso[0x1C:], 0xC2339F3D)
	copy(iso[0x20:], "Armcade test disc")
	for i := 0x440; i < 0x20000; i++ {
		iso[i] = byte(i * 7)
	}
	var l lfg
	seed := make([]byte, lfgSeed*4)
	for b := 0x100000; b < 0x300000; b += sectorSize {
		for i := range seed {
			seed[i] = byte(b>>15 + i*13)
		}
		l.seed(seed)
		l.fill(iso[b : b+sectorSize])
	}
	return iso
}

// TestWriteFixtureISO writes fixtureISO to RVZ_WRITE_ISO, for dolphin-tool to convert.
func TestWriteFixtureISO(t *testing.T) {
	path := os.Getenv("RVZ_WRITE_ISO")
	if path == "" {
		t.Skip("RVZ_WRITE_ISO not set")
	}
	if err := os.WriteFile(path, fixtureISO(), 0o644); err != nil {
		t.Fatal(err)
	}
}
