package systemstest

import (
	"encoding/binary"
	"maps"
	"slices"
	"strings"
)

// ISO returns an ISO 9660 image whose system identifier is system ("PLAYSTATION") and that holds files (path →
// content, "DIR/NAME" one folder deep): the primary volume descriptor at sector 16, its terminator, the root
// directory, then each folder's directory, then the files.
func ISO(system string, files map[string]string) []byte {
	const sector = 2048
	names := slices.Sorted(maps.Keys(files))
	var dirs []string
	for _, name := range names {
		if dir, _, ok := strings.Cut(name, "/"); ok && !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}
	rootAt := 18
	dirAt := func(dir string) int { return rootAt + 1 + slices.Index(dirs, dir) }
	dataAt := rootAt + 1 + len(dirs)
	img := make([]byte, (dataAt+len(names))*sector)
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
	pvd := img[16*sector:]
	pvd[0] = 1
	copy(pvd[1:], "CD001")
	copy(pvd[8:40], system+strings.Repeat(" ", 32-len(system)))
	copy(pvd[156:], record(rootAt, sector, true, "\x00"))
	copy(img[17*sector:], "\xffCD001")
	offs := map[int]int{}
	add := func(at int, rec []byte) { offs[at] += copy(img[at*sector+offs[at]:], rec) }
	add(rootAt, record(rootAt, sector, true, "\x00"))
	add(rootAt, record(rootAt, sector, true, "\x01"))
	for _, dir := range dirs {
		add(rootAt, record(dirAt(dir), sector, true, dir))
		add(dirAt(dir), record(dirAt(dir), sector, true, "\x00"))
		add(dirAt(dir), record(rootAt, sector, true, "\x01"))
	}
	for i, name := range names {
		at, base := rootAt, name
		if dir, file, ok := strings.Cut(name, "/"); ok {
			at, base = dirAt(dir), file
		}
		add(at, record(dataAt+i, len(files[name]), false, base+";1"))
		copy(img[(dataAt+i)*sector:], files[name])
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
