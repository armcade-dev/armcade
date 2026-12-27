package systems

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"testing"

	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

// A damaged disc is not an I/O error: it is no game when the file that says so cannot be read whole, and a game
// without an identity when only what names it is missing.
func TestDamagedDiscs(t *testing.T) {
	ps2 := systemstest.PS2Disc("SLUS_200.62")
	psp := systemstest.ISO("PSP GAME", map[string]string{"PSP_GAME/PARAM.SFO": "\x00PSF"})
	ps3 := systemstest.PS3Disc("BCES00611", "Game")
	psx := systemstest.ISO("PLAYSTATION", map[string]string{"PSX.EXE": "an executable"})
	xbox := systemstest.XboxDisc(0x4D530004, "Halo")
	xboxFolder := bytes.Clone(xbox)
	xboxFolder[bytes.Index(xbox, []byte("default.xbe"))-2] = 0x10 // its attributes: a directory
	for _, tt := range []struct {
		name   string
		system System
		data   []byte
		ok     bool
	}{
		{"ps2, cut in its last file, SYSTEM.CNF", PS2{}, ps2[:len(ps2)-2048+10], false},
		{"ps2, a SYSTEM.CNF of 4 GiB", PS2{}, resized(t, ps2, "SYSTEM.CNF;1", 0xFFFFFFFF), false},
		{"ps2, a SYSTEM.CNF past the image's end", PS2{}, moved(t, ps2, "SYSTEM.CNF;1", 0xFFFFFF), false},
		{"psx, a SYSTEM.CNF of 4 GiB", PSX{}, resized(t, ps2, "SYSTEM.CNF;1", 0xFFFFFFFF), false},
		{"psx, cut in its PSX.EXE", PSX{}, psx[:len(psx)-2048+10], false},
		{"psx, a PSX.EXE of 4 GiB", PSX{}, resized(t, psx, "PSX.EXE;1", 0xFFFFFFFF), false},
		{"psp, cut before its PARAM.SFO", PSP{}, psp[:len(psp)-2048], false},
		{"psp, a PSP_GAME of 4 GiB", PSP{}, resized(t, psp, "PSP_GAME", 0xFFFFFFFF), false},
		{"ps3, a PARAM.SFO of 4 GiB", PS3{}, resized(t, ps3, "PARAM.SFO;1", 0xFFFFFFFF), false},
		{"xbox, cut in its executable", Xbox{}, xbox[:34*2048+10], true},
		{"xbox, a folder named default.xbe", Xbox{}, xboxFolder, false},
	} {
		f, ok, err := tt.system.Match(bytes.NewReader(tt.data), int64(len(tt.data)), "game.iso")
		if err != nil || ok != tt.ok || f.Identity != "" {
			t.Errorf("%s: got %+v, %v, %v; want ok %v and no identity", tt.name, f, ok, err, tt.ok)
		}
	}
}

var errDisc = errors.New("input/output error")

// failing is a disc that cannot be read from a point on.
type failing struct {
	io.ReaderAt
	from int64
}

func (f failing) ReadAt(p []byte, off int64) (int, error) {
	if off+int64(len(p)) > f.from {
		return 0, errDisc
	}
	return f.ReaderAt.ReadAt(p, off)
}

// A disc that fails to read is an error, not "no game".
func TestDiscsThatFailToRead(t *testing.T) {
	for name, tt := range map[string]struct {
		system System
		data   []byte
	}{
		"ps2's SYSTEM.CNF":  {PS2{}, systemstest.PS2Disc("SLUS_200.62")},
		"psx's PSX.EXE":     {PSX{}, systemstest.ISO("PLAYSTATION", map[string]string{"PSX.EXE": "an executable"})},
		"psp's PARAM.SFO":   {PSP{}, systemstest.ISO("PSP GAME", map[string]string{"PSP_GAME/PARAM.SFO": "\x00PSF"})},
		"xbox's executable": {Xbox{}, systemstest.XboxDisc(0x4D530004, "Halo")},
	} {
		size := int64(len(tt.data)) // the file is in the last sector
		_, ok, err := tt.system.Match(failing{bytes.NewReader(tt.data), size - 2048}, size, "game.iso")
		if ok || !errors.Is(err, errDisc) {
			t.Errorf("%s: got %v, %v", name, ok, err)
		}
	}
}

// A container is opened by its extension: one that is something else is no match, and one that cannot be opened is an
// error.
func TestContainersThatDoNotOpen(t *testing.T) {
	for _, tt := range []struct {
		system System
		ext    string
	}{{PSX{}, ".cue"}, {PSX{}, ".chd"}, {PS2{}, ".chd"}, {PS2{}, ".cso"}, {PSP{}, ".cso"}, {PSP{}, ".chd"}, {SegaCD{}, ".cue"},
		{SegaCD{}, ".chd"}, {Xbox{}, ".chd"}} {
		data := []byte("not a disc image")
		path := write(t, "game"+tt.ext, data)
		if _, ok, err := tt.system.Match(bytes.NewReader(data), int64(len(data)), path); ok || err != nil {
			t.Errorf("%s %s: got %v, %v", tt.system.ID(), tt.ext, ok, err)
		}
		broken := failing{bytes.NewReader(data), 0} // a CSO is read from it, the others by their path
		if _, ok, err := tt.system.Match(broken, 0, path+".missing"+tt.ext); ok || err == nil {
			t.Errorf("%s %s, unreadable: got %v, %v", tt.system.ID(), tt.ext, ok, err)
		}
	}
}

// isoRecord returns a copy of the ISO 9660 image iso, and the directory record in it of the entry named name.
func isoRecord(t *testing.T, iso []byte, name string) (img, record []byte) {
	t.Helper()
	const nameAt = 33
	at := bytes.Index(iso, []byte(name))
	if at < nameAt {
		t.Fatalf("no entry %q", name)
	}
	img = bytes.Clone(iso)
	return img, img[at-nameAt:]
}

func resized(t *testing.T, iso []byte, name string, size uint32) []byte {
	t.Helper()
	img, record := isoRecord(t, iso, name)
	binary.LittleEndian.PutUint32(record[10:], size)
	return img
}

func moved(t *testing.T, iso []byte, name string, sector uint32) []byte {
	t.Helper()
	img, record := isoRecord(t, iso, name)
	binary.LittleEndian.PutUint32(record[2:], sector)
	return img
}
