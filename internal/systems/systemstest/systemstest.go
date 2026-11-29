// Package systemstest builds minimal game files for tests.
package systemstest

import (
	"bytes"
	"encoding/binary"
)

// NSP returns a PFS0 container holding empty files with the given names.
func NSP(names ...string) []byte {
	entries := make([]Entry, len(names))
	for i, n := range names {
		entries[i] = Entry{Name: n}
	}
	return NSPOf(entries...)
}

// Entry is a file inside a test container.
type Entry struct {
	Name string
	Data []byte
}

// NSPOf returns a PFS0 container holding entries.
func NSPOf(entries ...Entry) []byte {
	var table, data bytes.Buffer
	type header struct {
		Offset, Size uint64
		Name, _      uint32
	}
	headers := make([]header, len(entries))
	for i, e := range entries {
		headers[i] = header{Offset: uint64(data.Len()), Size: uint64(len(e.Data)), Name: uint32(table.Len())}
		table.WriteString(e.Name)
		table.WriteByte(0)
		data.Write(e.Data)
	}
	var b bytes.Buffer
	b.WriteString("PFS0")
	_ = binary.Write(&b, binary.LittleEndian, []uint32{uint32(len(entries)), uint32(table.Len()), 0})
	_ = binary.Write(&b, binary.LittleEndian, headers)
	b.Write(table.Bytes())
	b.Write(data.Bytes())
	return b.Bytes()
}

// ContentMeta returns a .cnmt.xml naming titleID (16 hex digits), as dump tools write it.
func ContentMeta(titleID string) Entry {
	return Entry{Name: "62d9351e57ddb5d9c6096a846794d756.cnmt.xml", Data: []byte(`<?xml version="1.0" encoding="utf-8"?>
<ContentMeta>
  <Type>Application</Type>
  <Id>0x` + titleID + `</Id>
  <Version>0</Version>
</ContentMeta>
`)}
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
