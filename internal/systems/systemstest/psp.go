package systemstest

import (
	"encoding/binary"
	"maps"
	"slices"
)

// ParamSFO returns a PARAM.SFO holding the UTF-8 values given (key → value), as a PSP game's PSP_GAME/PARAM.SFO.
func ParamSFO(values map[string]string) []byte {
	keys := slices.Sorted(maps.Keys(values))
	var keyTable, dataTable []byte
	index := make([]byte, 16*len(keys))
	for i, k := range keys {
		e := index[i*16:]
		v := append([]byte(values[k]), 0)
		binary.LittleEndian.PutUint16(e, uint16(len(keyTable)))
		binary.LittleEndian.PutUint16(e[2:], 0x0204) // UTF-8, NUL-terminated
		binary.LittleEndian.PutUint32(e[4:], uint32(len(v)))
		binary.LittleEndian.PutUint32(e[8:], uint32(len(v)))
		binary.LittleEndian.PutUint32(e[12:], uint32(len(dataTable)))
		keyTable = append(keyTable, append([]byte(k), 0)...)
		dataTable = append(dataTable, v...)
	}
	h := make([]byte, 20)
	copy(h, "\x00PSF")
	binary.LittleEndian.PutUint32(h[4:], 0x0101)
	binary.LittleEndian.PutUint32(h[8:], uint32(20+len(index)))
	binary.LittleEndian.PutUint32(h[12:], uint32(20+len(index)+len(keyTable)))
	binary.LittleEndian.PutUint32(h[16:], uint32(len(keys)))
	return slices.Concat(h, index, keyTable, dataTable)
}

// PSPDisc returns a PSP UMD game whose PARAM.SFO says discID ("ULUS10041").
func PSPDisc(discID string) []byte {
	return ISO("PSP GAME", map[string]string{
		"UMD_DATA.BIN":       discID[:4] + "-" + discID[4:] + "|0000000000000000|0001|G",
		"PSP_GAME/PARAM.SFO": string(ParamSFO(map[string]string{"DISC_ID": discID, "CATEGORY": "UG", "TITLE": "A game"})),
	})
}
