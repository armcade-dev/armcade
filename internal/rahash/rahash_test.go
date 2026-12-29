package rahash_test

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/rahash"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

func write(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestHashesACartridgeAsRetroAchievementsDoes(t *testing.T) {
	body := bytes.Repeat([]byte{0xA5}, 0x8000)
	cases := []struct {
		name    string
		console uint32
		file    []byte
		want    []byte
	}{
		{"gba.gba", 5, body, body}, // whole file
		{"nes.nes", 7, append([]byte("NES\x1a"+strings.Repeat("\x00", 12)), body...), body}, // iNES header dropped
		{"snes.sfc", 3, append(make([]byte, 512), body...), body},                           // copier header dropped
	}
	for _, c := range cases {
		got, err := rahash.Hash(c.console, write(t, c.name, c.file))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		sum := md5.Sum(c.want)
		if want := hex.EncodeToString(sum[:]); got != want {
			t.Errorf("%s: hash %s, want %s", c.name, got, want)
		}
	}
}

func TestARomRetroAchievementsCannotReadIsUnhashable(t *testing.T) {
	_, err := rahash.Hash(0, write(t, "unknown.rom", []byte("not a game")))
	if !errors.Is(err, rahash.ErrUnhashable) {
		t.Fatalf("err %v, want ErrUnhashable", err)
	}
	if !strings.Contains(err.Error(), "Unsupported console") {
		t.Errorf("err %q does not carry rcheevos' message", err)
	}
}

func TestANonexistentGameIsUnhashable(t *testing.T) {
	_, err := rahash.Hash(5, filepath.Join(t.TempDir(), "missing.gba"))
	if !errors.Is(err, rahash.ErrUnhashable) {
		t.Fatalf("err %v, want ErrUnhashable", err)
	}
}

// psxExe is a PlayStation executable whose header gives no size past itself: rcheevos hashes its 2048 bytes.
func psxExe() string {
	exe := make([]byte, 2048)
	copy(exe, "PS-X EXE")
	exe[2047] = 0x5A
	return string(exe)
}

func md5Hex(parts ...[]byte) string {
	sum := md5.Sum(bytes.Join(parts, nil))
	return hex.EncodeToString(sum[:])
}

func TestAPS1DiscHashesAsRetroAchievementsDoes(t *testing.T) {
	iso := systemstest.ISO("PLAYSTATION", map[string]string{
		"SYSTEM.CNF":  "BOOT = cdrom:\\SLUS_000.67;1\r\nTCB = 4\r\n",
		"SLUS_000.67": psxExe(),
	})
	got, err := rahash.Hash(12, write(t, "game.iso", iso))
	if err != nil {
		t.Fatal(err)
	}
	if want := md5Hex([]byte("SLUS_000.67"), []byte(psxExe())); got != want {
		t.Errorf("hash %s, want %s", got, want)
	}
}

func TestADiscHashesTheSameAsISOAndAsCHD(t *testing.T) {
	psxISO := systemstest.ISO("PLAYSTATION", map[string]string{
		"SYSTEM.CNF":  "BOOT = cdrom:\\SLUS_000.67;1\r\n",
		"SLUS_000.67": psxExe(),
	})
	ps2ISO := systemstest.ISO("PLAYSTATION", map[string]string{
		"SYSTEM.CNF":  "BOOT2 = cdrom0:\\SLUS_200.62;1\r\nVER = 1.00\r\n",
		"SLUS_200.62": "\x7fELF a PS2 executable",
	})
	pspISO := systemstest.ISO("PSP GAME", map[string]string{
		"PSP_GAME/PARAM.SFO":        string(systemstest.ParamSFO(map[string]string{"DISC_ID": "ULUS10041"})),
		"PSP_GAME/SYSDIR/EBOOT.BIN": "~PSP an encrypted executable",
	})
	cases := []struct {
		name     string
		console  uint32
		iso, chd []byte
	}{
		{"ps1", 12, psxISO, systemstest.CHD(psxISO, "MODE2_RAW")},
		{"ps2", 21, ps2ISO, systemstest.CHD(ps2ISO, "")},
		{"psp", 41, pspISO, systemstest.CHD(pspISO, "")},
		{"segacd", 9, systemstest.SegaCDTrack(), systemstest.CHD(systemstest.SegaCDTrack(), "MODE1")},
		{"saturn", 39, systemstest.SaturnTrack("T-12705H"), systemstest.CHD(systemstest.SaturnTrack("T-12705H"), "MODE1")},
	}
	for _, c := range cases {
		fromISO, err := rahash.Hash(c.console, write(t, c.name+".iso", c.iso))
		if err != nil {
			t.Fatalf("%s iso: %v", c.name, err)
		}
		fromCHD, err := rahash.Hash(c.console, write(t, c.name+".chd", c.chd))
		if err != nil {
			t.Fatalf("%s chd: %v", c.name, err)
		}
		if fromISO != fromCHD {
			t.Errorf("%s: chd hashes %s, iso %s", c.name, fromCHD, fromISO)
		}
	}
}

// pceTrack returns a PC Engine CD's data track: the boot header in its second sector points at a two-sector program
// in its third and fourth, sectors counted from the track's start.
func pceTrack() (track, program []byte) {
	track = make([]byte, 4*2048)
	header := track[2048:]
	copy(header, []byte{0, 0, 2, 2}) // the program's sector and its length in sectors
	copy(header[32:], "PC Engine CD-ROM SYSTEM")
	copy(header[106:], "A PC ENGINE GAME      ")
	for i := 2 * 2048; i < len(track); i++ {
		track[i] = byte(i)
	}
	return track, track[2*2048:]
}

func TestADataTrackAfterAudioIsReadFromItsOwnStart(t *testing.T) {
	// A PC Engine CD opens with an audio track and boots from the data track after it, whose sectors rcheevos counts
	// from the track's own start: past the audio's pregap, its frames, the padding chdman adds after them and the
	// data track's own stored pregap.
	data, program := pceTrack()
	disc := systemstest.CDTracks([]systemstest.Track{
		{Type: "AUDIO", Data: bytes.Repeat([]byte{0x11}, 5*2352), Pregap: 150},
		{Type: "MODE1_RAW", Data: data, Pregap: 2},
	})
	got, err := rahash.Hash(76, write(t, "disc.chd", disc))
	if err != nil {
		t.Fatal(err)
	}
	if want := md5Hex([]byte("A PC ENGINE GAME      "), program); got != want {
		t.Errorf("hash %s, want %s", got, want)
	}
}

// A CHD's track metadata is text read with libchdr's bare %s formats: a word as long as the text itself (a crafted
// or corrupt file) makes the disc unhashable, never writes past the fields it is read into.
func TestACHDWithALongTrackTypeIsUnhashable(t *testing.T) {
	long := strings.Repeat("X", 200)
	for _, pregap := range []int{0, 2} { // with a pregap, its PGTYPE is as long too
		disc := systemstest.CDTracks([]systemstest.Track{{Type: long, Data: make([]byte, 4*2048), Pregap: pregap}})
		_, err := rahash.Hash(12, write(t, "disc.chd", disc))
		if !errors.Is(err, rahash.ErrUnhashable) {
			t.Fatalf("pregap %d: err %v, want ErrUnhashable", pregap, err)
		}
	}
}

func TestACSOHashesAsItsISO(t *testing.T) {
	pspISO := systemstest.ISO("PSP GAME", map[string]string{
		"PSP_GAME/PARAM.SFO":        string(systemstest.ParamSFO(map[string]string{"DISC_ID": "ULUS10041"})),
		"PSP_GAME/SYSDIR/EBOOT.BIN": "~PSP an encrypted executable",
	})
	fromISO, err := rahash.Hash(41, write(t, "x.iso", pspISO))
	if err != nil {
		t.Fatal(err)
	}
	fromCSO, err := rahash.Hash(41, write(t, "x.cso", systemstest.CSO(pspISO)))
	if err != nil {
		t.Fatal(err)
	}
	if fromCSO != fromISO {
		t.Errorf("cso hashes %s, iso %s", fromCSO, fromISO)
	}
}

func TestAReaderHashesAsTheFile(t *testing.T) {
	nes := append([]byte("NES\x1a"+strings.Repeat("\x00", 12)), bytes.Repeat([]byte{0x5A}, 0x8000)...)
	fromFile, err := rahash.Hash(7, write(t, "g.nes", nes))
	if err != nil {
		t.Fatal(err)
	}
	fromReader, err := rahash.HashReader(7, "g.nes", bytes.NewReader(nes), int64(len(nes)))
	if err != nil {
		t.Fatal(err)
	}
	if fromReader != fromFile {
		t.Errorf("reader hashes %s, file %s", fromReader, fromFile)
	}
}

type failingReader struct{}

func (failingReader) ReadAt([]byte, int64) (int, error) { return 0, errors.New("disk on fire") }

func TestAReaderThatFailsIsUnhashable(t *testing.T) {
	_, err := rahash.HashReader(5, "g.gba", failingReader{}, 0x8000)
	if !errors.Is(err, rahash.ErrUnhashable) || !strings.Contains(err.Error(), "disk on fire") {
		t.Fatalf("err %v, want ErrUnhashable with the read error", err)
	}
}

func TestAReaderShorterThanItsSizeIsUnhashable(t *testing.T) {
	short := bytes.Repeat([]byte{0x5A}, 0x4000)
	_, err := rahash.HashReader(5, "g.gba", bytes.NewReader(short), 0x8000)
	if !errors.Is(err, rahash.ErrUnhashable) {
		t.Fatalf("err %v, want ErrUnhashable", err)
	}
}

func TestACorruptCSOIsUnhashable(t *testing.T) {
	_, err := rahash.Hash(41, write(t, "x.cso", []byte("not a CSO")))
	if !errors.Is(err, rahash.ErrUnhashable) {
		t.Fatalf("err %v, want ErrUnhashable", err)
	}
}

// rcheevos v12.5.0 recurses without bound, until the process crashes, on a PC Engine CD image named .iso (it buffers
// the file, then reopens it as a disc) and on a playlist that leads back to itself.
func TestInputsRcheevosRecursesOnAreUnhashable(t *testing.T) {
	data, _ := pceTrack()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "self.m3u"), []byte("self.m3u\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		hash func() (string, error)
	}{
		{"pce cd iso", func() (string, error) { return rahash.Hash(76, write(t, "x.iso", data)) }},
		{"pce cd ISO", func() (string, error) { return rahash.Hash(76, write(t, "X.ISO", data)) }},
		{"pce cd cso", func() (string, error) { return rahash.Hash(76, write(t, "x.cso", systemstest.CSO(data))) }},
		{"pce cd reader", func() (string, error) {
			return rahash.HashReader(76, "x.iso", bytes.NewReader(data), int64(len(data)))
		}},
		{"playlist", func() (string, error) { return rahash.Hash(12, filepath.Join(dir, "self.m3u")) }},
		{"playlist reader", func() (string, error) {
			return rahash.HashReader(12, "self.m3u", strings.NewReader("self.m3u\n"), 9)
		}},
	}
	for _, c := range cases {
		if _, err := c.hash(); !errors.Is(err, rahash.ErrUnhashable) {
			t.Errorf("%s: err %v, want ErrUnhashable", c.name, err)
		}
	}
}

func TestAPCEngineCartridgeNamedISOStillHashes(t *testing.T) {
	// The PC Engine (8), unlike its CD, hashes a buffered file as a cartridge: an .iso name does not recurse.
	rom := bytes.Repeat([]byte{0x3C}, 0x8000)
	got, err := rahash.Hash(8, write(t, "x.iso", rom))
	if err != nil {
		t.Fatal(err)
	}
	if want := md5Hex(rom); got != want {
		t.Errorf("hash %s, want %s", got, want)
	}
}
