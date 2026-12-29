package systems

import (
	"regexp"
	"strings"
)

// Sega's cartridge consoles, by ES-DE's folder names.
const (
	MegaDriveID    ID = "megadrive"
	Sega32XID      ID = "sega32x"
	MasterSystemID ID = "mastersystem"
	GameGearID     ID = "gamegear"
	SG1000ID       ID = "sg-1000"
)

func segaCartridges() []System {
	md, sms := megaDriveExtensions(), []string{masterSystemExt, gameGearExt}
	return []System{
		cartridge{id: MegaDriveID, extensions: md, header: smdHeaderLen + smdBlockLen, match: matchMegaDrive(false)},
		cartridge{id: Sega32XID, extensions: []string{".32x", ".bin"}, header: mdHeaderEnd, match: matchMegaDrive(true)},
		cartridge{id: MasterSystemID, extensions: sms, header: smsHeaderEnd, match: matchMasterSystem(MasterSystemID)},
		cartridge{id: GameGearID, extensions: sms, header: smsHeaderEnd, match: matchMasterSystem(GameGearID)},
		cartridge{id: SG1000ID, extensions: []string{".sg"}},
	}
}

func megaDriveExtensions() []string { return []string{".md", ".gen", ".smd", ".bin"} }

// Mega Drive header layout: 0x100 bytes at 0x100 of the ROM. A 32X game has the same one.
const (
	mdHeader    = 0x100
	mdHeaderEnd = 0x200
	mdSerial    = 0x183 // within the ROM: the product code and its revision ("00001009-00", "T-50396 -00")
	mdSerialLen = 11

	// A Super Magic Drive dump (.smd): a 512-byte header marked 0xAA 0xBB, then the ROM in 16 KiB blocks, each
	// holding its odd bytes and then its even ones.
	smdHeaderLen = 0x200
	smdBlockLen  = 0x4000
)

// matchMegaDrive takes a ROM whose header names a Sega console ("SEGA MEGA DRIVE", "SEGA GENESIS"; some start with
// a space), plain or interleaved by a Super Magic Drive: a 32X game when it says "SEGA 32X", a Mega Drive one
// otherwise. A .bin that is something else (a CD's track) has no such header. The identity is the product code with
// its revision ("megadrive:T-50396-00").
func matchMegaDrive(is32X bool) func([]byte, int64, string) (string, bool) {
	return func(rom []byte, _ int64, _ string) (string, bool) {
		if strings.HasPrefix(string(rom), segaCDMagic) {
			return "", false // a Sega CD's data track: its boot sector holds a Mega Drive header too
		}
		h := megaDriveHeader(rom)
		console := strings.TrimPrefix(field(h, mdHeader, 16), " ")
		if !strings.HasPrefix(console, "SEGA") || strings.HasPrefix(console, "SEGA 32X") != is32X {
			return "", false
		}
		return segaSerial(field(h, mdSerial, mdSerialLen)), true
	}
}

// segaCDMagic starts a Sega CD's data track.
const segaCDMagic = "SEGADISCSYSTEM"

// megaDriveHeader returns the start of the ROM, up to the end of its header: rom itself, or its first block put
// back in order when a Super Magic Drive interleaved it.
func megaDriveHeader(rom []byte) []byte {
	if len(rom) < smdHeaderLen+smdBlockLen || rom[8] != 0xAA || rom[9] != 0xBB {
		return rom
	}
	block := rom[smdHeaderLen:]
	h := make([]byte, mdHeaderEnd)
	for i := range h {
		if i%2 == 1 {
			h[i] = block[i/2]
		} else {
			h[i] = block[smdBlockLen/2+i/2]
		}
	}
	return h
}

var (
	segaSerialForm  = regexp.MustCompile(`^[A-Z0-9]+(-[A-Z0-9]+)*$`)
	segaSerialBlank = regexp.MustCompile(`^[0-]*$`)
)

// segaSerial returns a Mega Drive product code without its padding, or "" when the header holds none: garbage, or
// the zeros many homebrew games share.
func segaSerial(code string) string {
	code = strings.ReplaceAll(code, " ", "")
	if !segaSerialForm.MatchString(code) || segaSerialBlank.MatchString(code) {
		return ""
	}
	return code
}

// segaDiscProduct returns the product number a Saturn's or a Dreamcast's disc gives in field, without its padding
// ("MK-51058", "T-12705H"), or "" when the field holds none.
func segaDiscProduct(field string) string {
	product := strings.TrimSpace(field)
	if !segaSerialForm.MatchString(product) {
		return ""
	}
	return product
}

// Master System header layout: 16 bytes at the end of the ROM's first 32, 16 or 8 KiB, which many dumps lack.
const (
	smsMagic     = "TMR SEGA"
	smsRegion    = 0xF // within the header: the region in the high nibble
	smsHeaderLen = 0x10
	smsHeaderEnd = 0x8000

	masterSystemExt = ".sms"
	gameGearExt     = ".gg"
)

// matchMasterSystem takes every .sms and .gg: the Master System and the Game Gear share their cartridge format,
// and a ROM without a header is as valid as one with it. A header's region says which console the game is for (3
// and 4 the Master System, 5 to 7 the Game Gear); without one the extension does.
func matchMasterSystem(console ID) func([]byte, int64, string) (string, bool) {
	return func(rom []byte, _ int64, ext string) (string, bool) {
		is := MasterSystemID
		if ext == gameGearExt {
			is = GameGearID
		}
		for _, end := range []int{0x8000, 0x4000, 0x2000} {
			if field(rom, end-smsHeaderLen, len(smsMagic)) != smsMagic {
				continue
			}
			switch rom[end-smsHeaderLen+smsRegion] >> 4 {
			case 3, 4:
				is = MasterSystemID
			case 5, 6, 7:
				is = GameGearID
			}
			break
		}
		return "", is == console
	}
}
