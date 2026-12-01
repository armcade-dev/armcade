package systems

import (
	"errors"
	"io"
	"io/fs"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/armcade-dev/armcade/internal/chd"
	"github.com/armcade-dev/armcade/internal/iso9660"
)

// PS2ID is the PlayStation 2.
const PS2ID ID = "ps2"

// PS2 recognises PlayStation 2 discs: an ISO 9660 image of a "PLAYSTATION" disc whose SYSTEM.CNF boots with BOOT2
// (PlayStation 1 discs say BOOT), plain or in a CHD (package chd, which libchdr opens by path). The identity is the
// disc's serial ("ps2:SLUS-20062"), as PCSX2 names games.
type PS2 struct{}

func (PS2) ID() ID               { return PS2ID }
func (PS2) Extensions() []string { return []string{".iso", ".chd"} }

var boot2 = regexp.MustCompile(`(?m)^\s*BOOT2\s*=\s*(\S+)`)

func (PS2) Match(r io.ReaderAt, _ int64, path string) (File, bool, error) {
	if strings.EqualFold(filepath.Ext(path), ".chd") {
		d, err := chd.Open(path)
		if errors.Is(err, chd.ErrFormat) {
			return File{}, false, nil
		}
		if err != nil {
			return File{}, false, err
		}
		defer d.Close()
		r = d
	}
	im, err := iso9660.Open(r)
	if errors.Is(err, iso9660.ErrFormat) || (err == nil && im.SystemID != "PLAYSTATION") {
		return File{}, false, nil
	}
	if err != nil {
		return File{}, false, err
	}
	cnf, err := im.ReadFile("SYSTEM.CNF", 1<<16)
	switch {
	case errors.Is(err, fs.ErrNotExist) || errors.Is(err, iso9660.ErrFormat):
		return File{}, false, nil
	case err != nil:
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

// playstationSerial turns a PlayStation or PS2 boot path ("cdrom0:\SLUS_200.62;1") into the disc's serial
// ("SLUS-20062").
func playstationSerial(boot string) string {
	name := path.Base(strings.ReplaceAll(cdromDevice.ReplaceAllString(boot, ""), `\`, "/"))
	name, _, _ = strings.Cut(name, ";")
	serial := strings.Replace(strings.ReplaceAll(strings.ToUpper(name), ".", ""), "_", "-", 1)
	if !playstationSerialForm.MatchString(serial) {
		return ""
	}
	return serial
}
