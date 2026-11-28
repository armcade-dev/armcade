// Package systemstest builds minimal game files for tests.
package systemstest

import (
	"bytes"
	"encoding/binary"
)

// NSP returns a PFS0 container holding empty files with the given names.
func NSP(names ...string) []byte {
	var table bytes.Buffer
	offsets := make([]uint32, len(names))
	for i, n := range names {
		offsets[i] = uint32(table.Len())
		table.WriteString(n)
		table.WriteByte(0)
	}
	var b bytes.Buffer
	b.WriteString("PFS0")
	_ = binary.Write(&b, binary.LittleEndian, []uint32{uint32(len(names)), uint32(table.Len()), 0})
	for _, off := range offsets {
		_ = binary.Write(&b, binary.LittleEndian, struct {
			Offset, Size uint64
			Name, _      uint32
		}{Name: off})
	}
	b.Write(table.Bytes())
	return b.Bytes()
}

// SwitchGame returns an NSP whose ticket names titleID (16 hex digits).
func SwitchGame(titleID string) []byte {
	return NSP(titleID+"0000000000000000.tik", "program.nca")
}

// XCI returns the start of an XCI image: enough for its "HEAD" magic.
func XCI() []byte {
	b := make([]byte, 0x200)
	copy(b[0x100:], "HEAD")
	return b
}
