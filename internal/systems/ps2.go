package systems

import (
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path"
	"regexp"
	"strings"

	"github.com/armcade-dev/armcade/internal/iso9660"
)

// PS2ID is the PlayStation 2.
const PS2ID ID = "ps2"

// PS2 recognises PlayStation 2 discs: an ISO 9660 image of a "PLAYSTATION" disc whose SYSTEM.CNF boots with BOOT2
// (PlayStation 1 discs say BOOT), plain, in a CHD (package chd, which libchdr opens by path) or a CSO (package cso).
// The identity is the disc's serial ("ps2:SLUS-20062"), as PCSX2 names games.
type PS2 struct{}

func (PS2) ID() ID               { return PS2ID }
func (PS2) Extensions() []string { return []string{".iso", ".chd", ".cso"} }

var boot2 = regexp.MustCompile(`(?m)^\s*BOOT2\s*=\s*(\S+)`)

func (PS2) Match(r io.ReaderAt, _ int64, path string) (File, bool, error) {
	return matchImage(r, path, matchPS2)
}

// matchPS2 is Match of the disc r, the image at path.
func matchPS2(r io.ReaderAt, path string) (File, bool, error) {
	im, err := iso9660.Open(r)
	if errors.Is(err, iso9660.ErrFormat) || (err == nil && im.SystemID != "PLAYSTATION") {
		return File{}, false, nil
	}
	if err != nil {
		return File{}, false, err
	}
	cnf, ok, err := readSmall(im, "SYSTEM.CNF", 1<<16)
	if err != nil || !ok {
		return File{}, false, err
	}
	m := boot2.FindSubmatch(cnf)
	if m == nil {
		return File{}, false, nil // a PlayStation 1 disc
	}
	f := File{Path: path, System: PS2ID, Kind: KindGame}
	if serial := playstationSerial(string(m[1])); serial != "" {
		f.Identity = identity(PS2ID, serial)
	}
	return f, true, nil
}

var playstationSerialForm = regexp.MustCompile(`^[A-Z]{4}-\d{5}$`)

// cdromDevice is a boot path's device: "cdrom0:" on PS2 discs, "cdrom:" on PlayStation ones, some of which give the
// file right after it, with no backslash ("cdrom:SLUS_000.67;1").
var cdromDevice = regexp.MustCompile(`(?i)^cdrom\d?:`)

// bootFile turns a PlayStation or PS2 boot path ("cdrom0:\DATA\MAIN.ELF;1") into the file's name on the disc
// ("DATA/MAIN.ELF").
func bootFile(boot string) string {
	name, _, _ := strings.Cut(strings.ReplaceAll(cdromDevice.ReplaceAllString(boot, ""), `\`, "/"), ";")
	return strings.TrimPrefix(name, "/")
}

// playstationSerial turns a PlayStation or PS2 boot path ("cdrom0:\SLUS_200.62;1") into the disc's serial
// ("SLUS-20062").
func playstationSerial(boot string) string {
	name := path.Base(bootFile(boot))
	serial := strings.Replace(strings.ReplaceAll(strings.ToUpper(name), ".", ""), "_", "-", 1)
	if !playstationSerialForm.MatchString(serial) {
		return ""
	}
	return serial
}

// PS2BootCRC returns the CRC PCSX2, and ARMSX2 with it, names a disc's game settings file after
// (VMManager::GetGameSettingsPath): the XOR of the 32-bit little-endian words of the ELF its SYSTEM.CNF boots with
// BOOT2 (ElfObject::GetCRC). ok is false for a file that is no PS2 disc, or whose ELF is not on it.
func PS2BootCRC(path string) (crc uint32, ok bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, false, readError(err)
	}
	defer func() { _ = f.Close() }() // read only
	_, ok, err = matchImage(f, path, func(disc io.ReaderAt, _ string) (File, bool, error) {
		var found bool
		crc, found, err = ps2BootCRC(disc)
		return File{}, found, err
	})
	return crc, ok, err
}

// ps2BootCRC is PS2BootCRC of the disc r.
func ps2BootCRC(r io.ReaderAt) (uint32, bool, error) {
	im, err := iso9660.Open(r)
	if errors.Is(err, iso9660.ErrFormat) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	cnf, ok, err := readSmall(im, "SYSTEM.CNF", 1<<16)
	if err != nil || !ok {
		return 0, false, err
	}
	m := boot2.FindSubmatch(cnf)
	if m == nil {
		return 0, false, nil
	}
	elf, ok, err := readSmall(im, bootFile(string(m[1])), 64<<20) // a PS2 has 32 MiB of memory
	if err != nil || !ok {
		return 0, false, err
	}
	var crc uint32
	for i := 0; i+4 <= len(elf); i += 4 {
		crc ^= binary.LittleEndian.Uint32(elf[i:])
	}
	return crc, true, nil
}
