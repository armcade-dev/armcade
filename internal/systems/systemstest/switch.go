package systemstest

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strconv"

	"github.com/armcade-dev/armcade/internal/switchfs"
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
func NSPOf(entries ...Entry) []byte { return partition("PFS0", 0x18, entries) }

// HFS0Of returns an HFS0 partition holding entries, as an XCI has them.
func HFS0Of(entries ...Entry) []byte { return partition("HFS0", 0x40, entries) }

// partition returns a PFS0 or HFS0 container: header, one entry per file (data offset, size, name offset), the
// name table, then the data.
func partition(magic string, entrySize int, entries []Entry) []byte {
	var table, data bytes.Buffer
	headers := make([]byte, entrySize*len(entries))
	for i, e := range entries {
		h := headers[i*entrySize:]
		binary.LittleEndian.PutUint64(h[0:], uint64(data.Len()))
		binary.LittleEndian.PutUint64(h[8:], uint64(len(e.Data)))
		binary.LittleEndian.PutUint32(h[16:], uint32(table.Len()))
		table.WriteString(e.Name)
		table.WriteByte(0)
		data.Write(e.Data)
	}
	var b bytes.Buffer
	b.WriteString(magic)
	_ = binary.Write(&b, binary.LittleEndian, []uint32{uint32(len(entries)), uint32(table.Len()), 0})
	b.Write(headers)
	b.Write(table.Bytes())
	b.Write(data.Bytes())
	return b.Bytes()
}

// ContentMeta returns a .cnmt.xml naming titleID (16 hex digits), as dump tools write it.
func ContentMeta(titleID string) Entry { return ContentMetaOf(titleID, 0) }

// ContentMetaOf returns a .cnmt.xml naming titleID (16 hex digits) at version.
func ContentMetaOf(titleID string, version int) Entry {
	return Entry{Name: "62d9351e57ddb5d9c6096a846794d756.cnmt.xml", Data: []byte(`<?xml version="1.0" encoding="utf-8"?>
<ContentMeta>
  <Type>Application</Type>
  <Id>0x` + titleID + `</Id>
  <Version>` + strconv.Itoa(version) + `</Version>
</ContentMeta>
`)}
}

// SwitchGame returns an NSP whose ticket names titleID (16 hex digits).
func SwitchGame(titleID string) []byte {
	return NSP(titleID+"0000000000000000.tik", "program.nca")
}

// XCI returns an XCI image whose secure partition holds entries, as a game card dump has it: the header ("HEAD" at
// 0x100, the root partition's offset at 0x130), then the root HFS0 holding the update and secure partitions.
func XCI(entries ...Entry) []byte {
	const root = 0x200
	partitions := HFS0Of(Entry{Name: "update", Data: HFS0Of(Entry{Name: "x.nca"})},
		Entry{Name: "secure", Data: HFS0Of(entries...)})
	b := make([]byte, root, root+len(partitions))
	copy(b[0x100:], "HEAD")
	binary.LittleEndian.PutUint64(b[0x130:], root)
	return append(b, partitions...)
}

// HeaderKey is the header key of the test NCAs: any 32 bytes do.
var HeaderKey = switchfs.HeaderKey{0: 1, 16: 2}

// NCA returns the encrypted header of an NCA holding content of type for titleID, under HeaderKey: enough for
// armcade, which never reads past it.
func NCA(content switchfs.ContentType, titleID uint64) []byte {
	h := make([]byte, 0x400)
	copy(h[0x200:], "NCA3")
	h[0x205] = byte(content)
	binary.LittleEndian.PutUint64(h[0x210:], titleID)
	switchfs.EncryptNCAHeader(h, HeaderKey)
	return h
}

// ProdKeys returns a prod.keys holding HeaderKey.
func ProdKeys() string {
	return fmt.Sprintf("header_key = %x\nkey_area_key_application_00 = 00\n", HeaderKey[:])
}

// Firmware returns the files of a minimal Switch firmware dump: n NCAs, each name starting with prefix.
func Firmware(prefix string, n int) map[string]string {
	files := make(map[string]string, n)
	for i := range n {
		files[fmt.Sprintf("%s%02d.nca", prefix, i)] = strconv.Itoa(i)
	}
	return files
}
