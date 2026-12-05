package systemstest

import "encoding/binary"

// CHD returns a CHD v5 image of the 2048-byte sectors of image, uncompressed (the format allows it, and libchdr
// reads it as any other): a DVD when track is "", else a CD whose first track is of that type ("MODE2_RAW"), each
// sector in a 2448-byte frame at the offset its type puts the data.
func CHD(image []byte, track string) []byte {
	if track == "" {
		return chd(image, 2048, 0, "DVD ", "")
	}
	offset := map[string]int{"MODE1": 0, "MODE1_RAW": 16, "MODE2_RAW": 24, "MODE2_FORM1": 0}[track]
	return chd(image, 2448, offset, "CHT2", "TRACK:1 TYPE:"+track+" SUBTYPE:NONE FRAMES:"+itoa(len(image)/2048)+
		" PREGAP:0 PGTYPE:MODE1 PGSUB:NONE POSTGAP:0\x00")
}

// GDROM returns a CHD v5 image of a GD-ROM, a Dreamcast disc, whose first track holds the sectors of image: as a
// CD's, described by GD-ROM metadata.
func GDROM(image []byte) []byte {
	return chd(image, 2448, 16, "CHGD", "TRACK:1 TYPE:MODE1_RAW SUBTYPE:NONE FRAMES:"+itoa(len(image)/2048)+
		" PAD:0 PREGAP:0 PGTYPE:MODE1 PGSUB:NONE POSTGAP:0\x00")
}

// chd returns a CHD v5 image of the 2048-byte sectors of image, each at offset in a unit of unit bytes, with one
// metadata entry of tag.
func chd(image []byte, unit, offset int, tag, meta string) []byte {
	const sector = 2048
	units := (len(image) + sector - 1) / sector
	hunkBytes := unit * 4
	hunks := (units*unit + hunkBytes - 1) / hunkBytes
	data := make([]byte, hunks*hunkBytes)
	for i := range units {
		copy(data[i*unit+offset:], image[i*sector:min((i+1)*sector, len(image))])
	}
	// The header, map and metadata fit in the first hunk-sized block; hunk i is stored at block i+1.
	file := make([]byte, hunkBytes, hunkBytes+len(data))
	copy(file, "MComprHD")
	be := binary.BigEndian
	be.PutUint32(file[8:], 124)
	be.PutUint32(file[12:], 5)
	be.PutUint64(file[32:], uint64(units*unit))
	be.PutUint64(file[40:], 124) // the map, right after the header
	metaAt := 124 + 4*hunks
	be.PutUint64(file[48:], uint64(metaAt))
	be.PutUint32(file[56:], uint32(hunkBytes))
	be.PutUint32(file[60:], uint32(unit))
	for i := range hunks {
		be.PutUint32(file[124+4*i:], uint32(i+1))
	}
	copy(file[metaAt:], tag)
	be.PutUint32(file[metaAt+4:], 1<<24|uint32(len(meta))) // flags (checksummed) and length
	copy(file[metaAt+16:], meta)
	return append(file, data...)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}
