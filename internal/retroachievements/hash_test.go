package retroachievements_test

import (
	"archive/zip"
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/armcade-dev/armcade/internal/archive/archivetest"
	"github.com/armcade-dev/armcade/internal/retroachievements"
	"github.com/armcade-dev/armcade/internal/systems"
)

func TestEverySystemWithSetsHasAConsole(t *testing.T) {
	want := map[systems.ID]uint32{
		"nes": 7, "snes": 3, "gb": 4, "gbc": 6, "gba": 5, "n64": 2, "virtualboy": 28, "nds": 18, "gc": 16,
		"wii": 19, "megadrive": 1, "sega32x": 10, "mastersystem": 11, "gamegear": 15, "sg-1000": 33,
		"segacd": 9, "pcengine": 8, "atari2600": 25, "atari7800": 51, "atarilynx": 13, "ngp": 14, "ngpc": 14,
		"wonderswan": 53, "wonderswancolor": 53, "psx": 12, "ps2": 21, "psp": 41, "dreamcast": 40, "saturn": 39,
	}
	for id, console := range want {
		if got, ok := retroachievements.ConsoleOf(id); !ok || got != console {
			t.Errorf("%s: console %d, %v; want %d", id, got, ok, console)
		}
	}
	for _, id := range []systems.ID{"switch", "switch2", "n3ds", "ps3", "xbox", "xbox360"} {
		if _, ok := retroachievements.ConsoleOf(id); ok {
			t.Errorf("%s has a console", id)
		}
	}
}

// zipOf writes a zip holding name with data and returns its path.
func zipOf(t *testing.T, name string, data []byte) string {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	e, err := w.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "game.zip")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// RetroAchievements lists Famicom Disk System disks under a console of their own, though armcade runs them as NES
// games.
func TestAFamicomDiskSystemDiskHasItsOwnConsole(t *testing.T) {
	disk := append([]byte("FDS\x1a"), make([]byte, 12+65500)...)
	cases := []struct {
		path string
		want uint32
	}{
		{"/roms/nes/Zelda no Densetsu (Japan).fds", 81},
		{"/roms/nes/Zelda no Densetsu (Japan).FDS", 81},
		{zipOf(t, "Zelda no Densetsu (Japan).fds", disk), 81},
		{"/roms/nes/Super Mario Bros. (World).nes", 7},
		{zipOf(t, "Super Mario Bros. (World).nes", disk), 7},
	}
	for _, c := range cases {
		if got, ok := retroachievements.ConsoleOfFile(systems.NESID, c.path); !ok || got != c.want {
			t.Errorf("%s: console %d, %v; want %d", c.path, got, ok, c.want)
		}
	}
	if got, _ := retroachievements.ConsoleOfFile(systems.SNESID, "/roms/snes/x.fds"); got != 3 {
		t.Errorf("an .fds of another system: console %d, want 3", got)
	}
}

func TestAnArchivedGameIsHashedByItsOnlyFile(t *testing.T) {
	body := bytes.Repeat([]byte{0xA5}, 0x8000)
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	e, err := w.Create("game.sfc")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Write(append(make([]byte, 512), body...)); err != nil { // with a copier header
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "game.zip")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	sevenZip := filepath.Join(t.TempDir(), "game.7z") // the same ROM
	if err := os.WriteFile(sevenZip, archivetest.SevenZip(t, "snes.7z"), 0o600); err != nil {
		t.Fatal(err)
	}

	sum := md5.Sum(body)
	want := hex.EncodeToString(sum[:])
	for _, p := range []string{path, sevenZip} {
		if got, err := retroachievements.HashGame(systems.SNESID, p); err != nil || got != want {
			t.Errorf("%s: hash %s, %v; want %s", filepath.Base(p), got, err, want)
		}
	}
}

func TestAnUnreadableGameIsUnsupported(t *testing.T) {
	cases := []struct {
		system systems.ID
		path   string
		format string
	}{
		{systems.GameCubeID, "x.wbfs", ".wbfs"},
		{systems.WiiID, "x.WBFS", ".wbfs"},
		{systems.DreamcastID, "x.cdi", ".cdi"},
		{systems.PSXID, "x.m3u", ".m3u"},
		{systems.PS3ID, "x.iso", ""},
		{systems.SwitchID, "x.nsp", ""},
	}
	for _, c := range cases {
		_, err := retroachievements.HashGame(c.system, c.path)
		var u *retroachievements.UnsupportedError
		if !errors.As(err, &u) || u.System != c.system || u.Format != c.format {
			t.Errorf("%s %s: %v, want unsupported with format %q", c.system, c.path, err, c.format)
		}
	}
}

func TestAMissingFileIsAnErrorNotUnsupported(t *testing.T) {
	_, err := retroachievements.HashGame(systems.GBAID, filepath.Join(t.TempDir(), "x.gba"))
	var u *retroachievements.UnsupportedError
	if err == nil || errors.As(err, &u) {
		t.Errorf("got %v", err)
	}
}

// A wrong hash would be cached, and the game taken for one RetroAchievements does not know.
func TestADamagedArchiveIsNotHashed(t *testing.T) {
	rom := bytes.Repeat([]byte{0xA5}, 0x8000)
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	e, err := w.CreateHeader(&zip.FileHeader{Name: "game.sfc", Method: zip.Store}) // only its checksum can tell
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Write(rom); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	data[bytes.Index(data, rom)+100] ^= 0xFF
	sevenZip := archivetest.SevenZip(t, "copy.7z") // uncompressed too
	sevenZip[len(sevenZip)/2] ^= 0xFF
	for name, damaged := range map[string][]byte{"game.zip": data, "game.7z": sevenZip} {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, damaged, 0o600); err != nil {
			t.Fatal(err)
		}
		if hash, err := retroachievements.HashGame(systems.SNESID, path); err == nil {
			t.Errorf("%s: hashed as %s", name, hash)
		}
	}
}
