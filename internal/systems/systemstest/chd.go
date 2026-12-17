package systemstest

import "encoding/binary"

// CHD returns a CHD v5 image of the 2048-byte sectors of image, uncompressed (the format allows it, and libchdr
// reads it as any other): a DVD when track is "", else a CD whose first track is of that type ("MODE2_RAW"), each
// sector in a 2448-byte frame at the offset its type puts the data.
func CHD(image []byte, track string) []byte {
	if track == "" {
		return chd(frames(image, 2048, 2048, 0), 2048, "DVD ", "")
	}
	return chd(frames(image, 2048, cdFrame, trackOffset[track]), cdFrame, "CHT2",
		"TRACK:1 TYPE:"+track+" SUBTYPE:NONE FRAMES:"+itoa(len(image)/2048)+
			" PREGAP:0 PGTYPE:MODE1 PGSUB:NONE POSTGAP:0\x00")
}

// GDROM returns a CHD v5 image of a GD-ROM, a Dreamcast disc, whose first track holds the sectors of image: as a
// CD's, described by GD-ROM metadata.
func GDROM(image []byte) []byte {
	return chd(frames(image, 2048, cdFrame, 16), cdFrame, "CHGD", "TRACK:1 TYPE:MODE1_RAW SUBTYPE:NONE FRAMES:"+
		itoa(len(image)/2048)+" PAD:0 PREGAP:0 PGTYPE:MODE1 PGSUB:NONE POSTGAP:0\x00")
}

// Track is a CD track for CDTracks: its type ("AUDIO", "MODE1_RAW"), its sectors' data (2352 bytes each for audio,
// 2048 for data) and the frames of pregap stored before them, as chdman stores a cue sheet's INDEX 00.
type Track struct {
	Type   string
	Data   []byte
	Pregap int
}

// CDTracks returns a CHD v5 image of a CD of tracks, uncompressed, each described by its CHT2 metadata and padded
// to a multiple of four frames in the file, as chdman does.
func CDTracks(tracks []Track) []byte {
	padded := 0
	for _, t := range tracks {
		padded += (t.frames() + 3) / 4 * 4
	}
	data := make([]byte, 0, padded*cdFrame)
	metas := make([]string, 0, len(tracks))
	for i, t := range tracks {
		n := t.frames()
		data = append(data, make([]byte, t.Pregap*cdFrame)...)
		data = append(data, frames(t.Data, t.sectorSize(), cdFrame, trackOffset[t.Type])...)
		data = append(data, make([]byte, ((n+3)/4*4-n)*cdFrame)...)
		pgtype := "MODE1"
		if t.Pregap > 0 {
			pgtype = "V" + t.Type
		}
		metas = append(metas, "TRACK:"+itoa(i+1)+" TYPE:"+t.Type+" SUBTYPE:NONE FRAMES:"+itoa(n)+
			" PREGAP:"+itoa(t.Pregap)+" PGTYPE:"+pgtype+" PGSUB:NONE POSTGAP:0\x00")
	}
	return chd(data, cdFrame, "CHT2", metas...)
}

// sectorSize is the bytes of Data per sector.
func (t Track) sectorSize() int {
	if t.Type == "AUDIO" {
		return 2352
	}
	return 2048
}

// frames is the track's length in frames, its pregap included.
func (t Track) frames() int { return t.Pregap + (len(t.Data)+t.sectorSize()-1)/t.sectorSize() }

// cdFrame is a CD frame in a CHD: a 2352-byte sector and 96 bytes of subcode.
const cdFrame = 2448

// trackOffset is where a track type puts a sector's data in its frame.
var trackOffset = map[string]int{"MODE1": 0, "MODE1_RAW": 16, "MODE2_RAW": 24, "MODE2_FORM1": 0, "AUDIO": 0}

// frames returns the sectors of image, each of size bytes, at offset in units of unit bytes.
func frames(image []byte, size, unit, offset int) []byte {
	n := (len(image) + size - 1) / size
	out := make([]byte, n*unit)
	for i := range n {
		copy(out[i*unit+offset:], image[i*size:min((i+1)*size, len(image))])
	}
	return out
}

// chd returns a CHD v5 image of data, units of unit bytes in hunks of four, with a metadata entry of tag for each
// of metas, chained in order.
func chd(data []byte, unit int, tag string, metas ...string) []byte {
	hunkBytes := unit * 4
	units := len(data) / unit
	hunks := (len(data) + hunkBytes - 1) / hunkBytes
	// The header, map and metadata come first, in as many hunk-sized blocks as they need; hunks follow them.
	const header = 124
	metaAt := header + 4*hunks
	end := metaAt
	for _, m := range metas {
		end += 16 + len(m)
	}
	first := (end + hunkBytes - 1) / hunkBytes
	file := make([]byte, first*hunkBytes, (first+hunks)*hunkBytes)
	copy(file, "MComprHD")
	be := binary.BigEndian
	be.PutUint32(file[8:], header)
	be.PutUint32(file[12:], 5)
	be.PutUint64(file[32:], uint64(units*unit))
	be.PutUint64(file[40:], header) // the map, right after the header
	be.PutUint64(file[48:], uint64(metaAt))
	be.PutUint32(file[56:], uint32(hunkBytes))
	be.PutUint32(file[60:], uint32(unit))
	for i := range hunks {
		be.PutUint32(file[header+4*i:], uint32(first+i))
	}
	for i, m := range metas {
		copy(file[metaAt:], tag)
		be.PutUint32(file[metaAt+4:], 1<<24|uint32(len(m))) // flags (checksummed) and length
		next := metaAt + 16 + len(m)
		if i < len(metas)-1 {
			be.PutUint64(file[metaAt+8:], uint64(next))
		}
		copy(file[metaAt+16:], m)
		metaAt = next
	}
	return append(append(file, data...), make([]byte, hunks*hunkBytes-len(data))...)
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
