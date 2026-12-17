package systemstest

import (
	"encoding/binary"
	"maps"
	"slices"
	"strings"
)

// ISO returns an ISO 9660 image whose system identifier is system ("PLAYSTATION") and that holds files (path →
// content, "DIR/SUB/NAME" for nested folders): the primary volume descriptor at sector 16, its terminator, the root
// directory, then each folder's directory, then the files, each in as many sectors as it needs.
func ISO(system string, files map[string]string) []byte {
	const sector = 2048
	names := slices.Sorted(maps.Keys(files))
	dirs := []string{""} // the root first, then every folder a path names
	for _, name := range names {
		for i, c := range name {
			if c == '/' && !slices.Contains(dirs, name[:i]) {
				dirs = append(dirs, name[:i])
			}
		}
	}
	const rootAt = 18
	dirAt := func(dir string) int { return rootAt + slices.Index(dirs, dir) }
	fileAt := make(map[string]int, len(names))
	next := rootAt + len(dirs)
	for _, name := range names {
		fileAt[name] = next
		next += max(1, (len(files[name])+sector-1)/sector)
	}
	img := make([]byte, next*sector)
	record := func(extent, size int, dir bool, name string) []byte {
		n := 33 + len(name)
		n += n % 2
		r := make([]byte, n)
		r[0] = byte(n)
		binary.LittleEndian.PutUint32(r[2:], uint32(extent))
		binary.BigEndian.PutUint32(r[6:], uint32(extent))
		binary.LittleEndian.PutUint32(r[10:], uint32(size))
		binary.BigEndian.PutUint32(r[14:], uint32(size))
		if dir {
			r[25] = 2
		}
		r[32] = byte(len(name))
		copy(r[33:], name)
		return r
	}
	// split returns the folder holding path ("" for the root) and its name in it.
	split := func(path string) (string, string) {
		if dir, base, ok := strings.CutLast(path, "/"); ok {
			return dir, base
		}
		return "", path
	}
	pvd := img[16*sector:]
	pvd[0] = 1
	copy(pvd[1:], "CD001")
	copy(pvd[8:40], system+strings.Repeat(" ", 32-len(system)))
	copy(pvd[156:], record(rootAt, sector, true, "\x00"))
	copy(img[17*sector:], "\xffCD001")
	offs := map[int]int{}
	add := func(at int, rec []byte) { offs[at] += copy(img[at*sector+offs[at]:], rec) }
	for _, dir := range dirs {
		parent, _ := split(dir)
		add(dirAt(dir), record(dirAt(dir), sector, true, "\x00"))
		add(dirAt(dir), record(dirAt(parent), sector, true, "\x01"))
	}
	for _, dir := range dirs[1:] {
		parent, base := split(dir)
		add(dirAt(parent), record(dirAt(dir), sector, true, base))
	}
	for _, name := range names {
		dir, base := split(name)
		add(dirAt(dir), record(fileAt[name], len(files[name]), false, base+";1"))
		copy(img[fileAt[name]*sector:], files[name])
	}
	return img
}

// PS2Disc returns a PS2 DVD whose SYSTEM.CNF boots serial ("SLUS_200.62").
func PS2Disc(serial string) []byte {
	return ISO("PLAYSTATION", map[string]string{
		"SYSTEM.CNF": "BOOT2 = cdrom0:\\" + serial + ";1\r\nVER = 1.00\r\nVMODE = NTSC\r\n",
		serial:       "an ELF",
	})
}
