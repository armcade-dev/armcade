package systemstest

import (
	"encoding/binary"
	"unicode/utf16"
)

// XBE returns the start of an Xbox executable whose certificate holds titleID and title.
func XBE(titleID uint32, title string) []byte {
	const base, certAt = 0x10000, 0x180
	xbe := make([]byte, certAt+0x1D0)
	le := binary.LittleEndian
	copy(xbe, "XBEH")
	le.PutUint32(xbe[0x104:], base)
	le.PutUint32(xbe[0x118:], base+certAt)
	le.PutUint32(xbe[certAt+8:], titleID)
	for i, u := range utf16.Encode([]rune(title)) {
		le.PutUint16(xbe[certAt+0xC+2*i:], u)
	}
	return xbe
}

// XISO returns an Xbox game partition (XDVDFS) whose root holds a Media folder and the file named boot
// ("default.xbe"; an Xbox 360's is "default.xex"), with content.
func XISO(boot string, content []byte) []byte {
	const sector, descriptor, root, data = 2048, 32, 33, 34
	img := make([]byte, data*sector+(len(content)+sector-1)/sector*sector)
	le := binary.LittleEndian
	d := img[descriptor*sector:]
	copy(d, "MICROSOFT*XBOX*MEDIA")
	le.PutUint32(d[20:], root)
	le.PutUint32(d[24:], sector)
	copy(d[sector-20:], "MICROSOFT*XBOX*MEDIA")

	dir := img[root*sector : (root+1)*sector]
	for i := range dir {
		dir[i] = 0xFF // unused entries
	}
	entry := func(at int, left uint16, start, size uint32, attrs byte, name string) {
		e := dir[at:]
		le.PutUint16(e, left)
		le.PutUint16(e[2:], 0)
		le.PutUint32(e[4:], start)
		le.PutUint32(e[8:], size)
		e[12], e[13] = attrs, byte(len(name))
		copy(e[14:], name)
	}
	// The tree's root is Media; the boot file, sorted before it, is its left subtree, 20 bytes in.
	entry(0, 20/4, 0, 0, 0x10, "Media")
	entry(20, 0, data, uint32(len(content)), 0x20, boot)
	copy(img[data*sector:], content)
	return img
}

// XboxDisc returns an XISO of the game with titleID and title in its default.xbe.
func XboxDisc(titleID uint32, title string) []byte { return XISO("default.xbe", XBE(titleID, title)) }
