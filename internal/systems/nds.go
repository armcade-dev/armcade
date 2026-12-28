package systems

import (
	"encoding/binary"
	"errors"
	"io"
	"regexp"
)

// NDSID is the Nintendo DS (ES-DE's folder name).
const NDSID ID = "nds"

// NDS recognises Nintendo DS games by their cartridge header: a plain .nds ROM. The identity is the game code
// ("nds:AMCP"). The title is left empty: the banner title lies deep in the ROM, and reading it from a zip would
// mean inflating megabytes during a library scan.
type NDS struct{}

func (NDS) ID() ID               { return NDSID }
func (NDS) Extensions() []string { return []string{".nds"} }

// ArchiveHeader covers the whole 0x200-byte header, more than Match reads.
func (NDS) ArchiveHeader() int64 { return 0x200 }

// Header layout (GBATEK "DS Cartridge Header").
const (
	ndsGameCode  = 0x00C
	ndsUnitCode  = 0x012
	ndsLogoCRC   = 0x15C
	ndsHeaderCRC = 0x15E
	ndsHeaderLen = 0x160

	ndsLogoCRCValue = 0xCF56 // the Nintendo logo's CRC16, the same on every DS ROM
	ndsDSiOnly      = 3      // unit code of DSi-only games: they need DSi mode, BIOS and NAND
)

// Match reads only the first 0x160 bytes, so it also works on a header alone. A file that is no DS ROM is not a
// match, not an error.
func (NDS) Match(r io.ReaderAt, _ int64, path string) (File, bool, error) {
	h := make([]byte, ndsHeaderLen)
	if n, err := r.ReadAt(h, 0); n < len(h) {
		if errors.Is(err, io.EOF) {
			return File{}, false, nil // shorter than a header
		}
		return File{}, false, err
	}
	if binary.LittleEndian.Uint16(h[ndsLogoCRC:]) != ndsLogoCRCValue ||
		binary.LittleEndian.Uint16(h[ndsHeaderCRC:]) != ndsCRC16(h[:ndsHeaderCRC]) ||
		h[ndsUnitCode] == ndsDSiOnly {
		return File{}, false, nil
	}
	f := File{Path: path, System: NDSID, Kind: KindGame}
	if code := string(h[ndsGameCode : ndsGameCode+4]); ndsGameCodeRE.MatchString(code) {
		f.Identity = identity(NDSID, code)
	}
	return f, true, nil
}

var ndsGameCodeRE = regexp.MustCompile(`^[A-Z0-9]{4}$`)

// ndsCRC16 is CRC-16/MODBUS (initial 0xFFFF, reflected polynomial 0xA001, no final XOR).
func ndsCRC16(b []byte) uint16 {
	crc := uint16(0xFFFF)
	for _, c := range b {
		crc ^= uint16(c)
		for range 8 {
			if crc&1 != 0 {
				crc = crc>>1 ^ 0xA001
			} else {
				crc >>= 1
			}
		}
	}
	return crc
}
