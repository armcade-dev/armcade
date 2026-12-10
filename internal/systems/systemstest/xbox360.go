package systemstest

import (
	"encoding/binary"
	"slices"
	"strings"
)

// XEX returns the start of an Xbox 360 executable whose execution info holds titleID, after another optional header.
func XEX(titleID uint32) []byte {
	const headers, info = 2, 0x40
	xex := make([]byte, info+0x18)
	be := binary.BigEndian
	copy(xex, "XEX2")
	be.PutUint32(xex[0x14:], headers)
	be.PutUint32(xex[0x18:], 0x000002FF) // another header, its value in place: no offset to follow
	be.PutUint32(xex[0x1C:], 0x12345678)
	be.PutUint32(xex[0x20:], 0x00040006) // execution info, at info
	be.PutUint32(xex[0x24:], info)
	be.PutUint32(xex[info+0xC:], titleID)
	return xex
}

// Xbox360Disc returns an XISO whose default.xex holds titleID.
func Xbox360Disc(titleID uint32) []byte { return XISO("default.xex", XEX(titleID)) }

// ZAR returns a ZArchive (Cemu's format, which Xenia mounts as a disc) holding files by path: in its root, or in a
// folder of it ("media/default.xex"); "media/" is an empty folder. Their data is left out: only the file tree and its
// names are read.
func ZAR(paths ...string) []byte {
	const entrySize, footerSize, file = 16, 144, 0x80000000
	be := binary.BigEndian
	var top []string                // the root's entries, folders ending in "/"
	inside := map[string][]string{} // a folder's files
	for _, p := range paths {
		folder, name, nested := strings.Cut(p, "/")
		key := p
		if nested {
			key = folder + "/"
		}
		if !slices.Contains(top, key) {
			top = append(top, key)
		}
		if nested && name != "" {
			inside[key] = append(inside[key], name)
		}
	}
	table := []byte{0} // the root's name, empty
	name := func(n string) uint32 {
		at := len(table)
		table = append(append(table, byte(len(n))), n...)
		return uint32(at)
	}
	tree := make([]byte, entrySize*(1+len(top)))
	be.PutUint32(tree[4:], 1) // the root: a folder named at 0, its entries from 1
	be.PutUint32(tree[8:], uint32(len(top)))
	for i, entry := range top {
		e := tree[entrySize*(1+i):]
		folder, ok := strings.CutSuffix(entry, "/")
		if !ok {
			be.PutUint32(e, file|name(entry))
			continue
		}
		be.PutUint32(e, name(folder))
		be.PutUint32(e[4:], uint32(len(tree)/entrySize))
		be.PutUint32(e[8:], uint32(len(inside[entry])))
		for _, f := range inside[entry] {
			child := make([]byte, entrySize)
			be.PutUint32(child, file|name(f))
			tree = append(tree, child...)
		}
	}
	data := []byte("compressed data")
	zar := append(append(append([]byte{}, data...), table...), tree...)
	footer := make([]byte, footerSize)
	section := func(i, offset, size int) {
		be.PutUint64(footer[16*i:], uint64(offset))
		be.PutUint64(footer[16*i+8:], uint64(size))
	}
	section(0, 0, len(data))
	section(2, len(data), len(table))
	section(3, len(data)+len(table), len(tree))
	be.PutUint64(footer[footerSize-16:], uint64(len(zar)+footerSize))
	be.PutUint32(footer[footerSize-8:], 0x61BF3A01)
	be.PutUint32(footer[footerSize-4:], 0x169F52D6)
	return append(zar, footer...)
}
