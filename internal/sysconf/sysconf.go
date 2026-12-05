// Package sysconf reads and writes a Wii's SYSCONF, the binary file in its NAND (/shared2/sys/SYSCONF) holding the
// console's settings, as Dolphin does (Source/Core/Core/SysConf.cpp): "SCv0", a big-endian u16 entry count, a u16
// offset per entry plus one past the last, the entries, zero padding to 0x4000 bytes and "SCed" at the end. An entry
// is a byte (type << 5 | name length - 1), the name ("IPL.LNG"), then its data.
package sysconf

import (
	"bytes"
	"encoding/binary"
	"errors"
)

// ErrFormat is returned when the data is not a SYSCONF.
var ErrFormat = errors.New("sysconf: not a SYSCONF")

// Size is a SYSCONF's size: the Wii and Dolphin read no other.
const Size = 0x4000

// Type is how an entry's data is stored.
type Type byte

// The entry types.
const (
	BigArray   Type = 1 // u16 length - 1, then the bytes
	SmallArray Type = 2 // u8 length - 1, then the bytes
	Byte       Type = 3
	Short      Type = 4
	Long       Type = 5
	LongLong   Type = 6
	Bool       Type = 7
)

// Entry is one setting.
type Entry struct {
	Type Type
	Name string
	Data []byte
}

// File is a SYSCONF's entries, in their order.
type File struct {
	Entries []Entry
}

func fixedSize(t Type) int {
	return map[Type]int{Byte: 1, Bool: 1, Short: 2, Long: 4, LongLong: 8}[t]
}

// Parse reads a SYSCONF.
func Parse(data []byte) (*File, error) {
	if len(data) != Size || string(data[:4]) != "SCv0" {
		return nil, ErrFormat
	}
	count := int(binary.BigEndian.Uint16(data[4:]))
	if 6+2*(count+1) > Size {
		return nil, ErrFormat
	}
	f := &File{}
	for i := range count {
		off := int(binary.BigEndian.Uint16(data[6+2*i:]))
		if off >= Size {
			return nil, ErrFormat
		}
		head := data[off]
		t, name := Type(head>>5), int(head&0x1f)+1
		pos := off + 1 + name
		if pos > Size {
			return nil, ErrFormat
		}
		e := Entry{Type: t, Name: string(data[off+1 : pos])}
		size := fixedSize(t)
		switch t {
		case BigArray:
			if pos+2 > Size {
				return nil, ErrFormat
			}
			size, pos = int(binary.BigEndian.Uint16(data[pos:]))+1, pos+2
		case SmallArray:
			if pos+1 > Size {
				return nil, ErrFormat
			}
			size, pos = int(data[pos])+1, pos+1
		case Byte, Short, Long, LongLong, Bool: // fixedSize's
		}
		if size == 0 || pos+size > Size {
			return nil, ErrFormat
		}
		e.Data = bytes.Clone(data[pos : pos+size])
		f.Entries = append(f.Entries, e)
	}
	return f, nil
}

// Bytes writes the SYSCONF as Dolphin does. Entries that no longer fit in 0x4000 bytes are an error.
func (f *File) Bytes() ([]byte, error) {
	var head, body bytes.Buffer
	head.WriteString("SCv0")
	_ = binary.Write(&head, binary.BigEndian, uint16(len(f.Entries)))
	start := 6 + 2*(len(f.Entries)+1)
	for _, e := range f.Entries {
		_ = binary.Write(&head, binary.BigEndian, uint16(start+body.Len()))
		body.WriteByte(byte(e.Type)<<5 | byte(len(e.Name)-1))
		body.WriteString(e.Name)
		switch e.Type {
		case BigArray:
			_ = binary.Write(&body, binary.BigEndian, uint16(len(e.Data)-1))
		case SmallArray:
			body.WriteByte(byte(len(e.Data) - 1))
		case Byte, Short, Long, LongLong, Bool: // no size: fixed by the type
		}
		body.Write(e.Data)
	}
	_ = binary.Write(&head, binary.BigEndian, uint16(start+body.Len()))
	out := append(head.Bytes(), body.Bytes()...)
	if len(out) > Size-4 {
		return nil, errors.New("sysconf: the entries do not fit in a SYSCONF")
	}
	out = append(out, make([]byte, Size-len(out))...)
	copy(out[Size-4:], "SCed")
	return out, nil
}

// Byte returns the value of a Byte entry.
func (f *File) Byte(name string) (byte, bool) {
	for _, e := range f.Entries {
		if e.Name == name && e.Type == Byte {
			return e.Data[0], true
		}
	}
	return 0, false
}

// SetByte sets a Byte entry, adding it when missing.
func (f *File) SetByte(name string, v byte) {
	for i, e := range f.Entries {
		if e.Name == name {
			f.Entries[i] = Entry{Type: Byte, Name: name, Data: []byte{v}}
			return
		}
	}
	f.Entries = append(f.Entries, Entry{Type: Byte, Name: name, Data: []byte{v}})
}

// Defaults returns the SYSCONF Dolphin creates when its NAND has none (SysConf::InsertDefaultEntries).
func Defaults() *File {
	nick := make([]byte, 22) // "dolphin" in UTF-16BE, its length in the last byte
	for i, c := range "dolphin" {
		nick[2*i+1] = byte(c)
	}
	nick[21] = 7
	sadr := make([]byte, 0x1008)
	sadr[0] = 0x6c
	pc := make([]byte, 0x4a)
	pc[1], pc[2] = 0x04, 0x14
	return &File{Entries: []Entry{
		{BigArray, "BT.DINF", make([]byte, 0x461)},
		{BigArray, "BT.CDIF", make([]byte, 0x205)},
		{Long, "BT.SENS", []byte{0, 0, 0, 3}},
		{Byte, "BT.BAR", []byte{1}},
		{Byte, "BT.SPKV", []byte{0x58}},
		{Byte, "BT.MOT", []byte{1}},
		{SmallArray, "IPL.NIK", nick},
		{Byte, "IPL.LNG", []byte{1}},
		{BigArray, "IPL.SADR", sadr},
		{SmallArray, "IPL.PC", pc},
		{Long, "IPL.CB", []byte{0, 0, 0, 0}},
		{Byte, "IPL.AR", []byte{1}},
		{Byte, "IPL.SSV", []byte{1}},
		{Bool, "IPL.CD", []byte{0}},
		{Bool, "IPL.CD2", []byte{0}},
		{Bool, "IPL.EULA", []byte{1}},
		{Byte, "IPL.UPT", []byte{2}},
		{Byte, "IPL.PGS", []byte{0}},
		{Byte, "IPL.E60", []byte{1}},
		{Byte, "IPL.DH", []byte{0}},
		{Long, "IPL.INC", []byte{0, 0, 0, 8}},
		{Long, "IPL.FRC", []byte{0, 0, 0, 0x28}},
		{SmallArray, "IPL.IDL", []byte{0, 1}},
		{Long, "NET.WCFG", []byte{0, 0, 0, 1}},
		{Long, "NET.CTPC", make([]byte, 4)},
		{Byte, "WWW.RST", []byte{0}},
		{Bool, "MPLS.MOVIE", []byte{1}},
	}}
}
