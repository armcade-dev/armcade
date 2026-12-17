package retroachievements_test

import (
	"crypto/md5"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/retroachievements"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

// writeAt writes data to path with mtime at.
func writeAt(t *testing.T, path string, data []byte, at time.Time) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func md5Of(b []byte) string {
	sum := md5.Sum(b)
	return hex.EncodeToString(sum[:])
}

// snesROM writes a SNES ROM of 0x8000 bytes of fill at mtime at, and returns it with the hash rcheevos gives it.
func snesROM(t *testing.T, path string, fill byte, at time.Time) (systems.File, string) {
	t.Helper()
	body := make([]byte, 0x8000)
	for i := range body {
		body[i] = fill
	}
	writeAt(t, path, body, at)
	return systems.File{Path: path, System: systems.SNESID}, md5Of(body)
}

func hash(t *testing.T, c retroachievements.HashCache, f systems.File) string {
	t.Helper()
	h, err := c.Hash(f)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

var day = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

// The game is not read again while its mtime holds: bytes changed behind the same mtime still answer the first hash.
func TestAHashIsReadFromTheCacheWhileTheGameIsUnchanged(t *testing.T) {
	c := retroachievements.HashCache{Dir: t.TempDir()}
	path := filepath.Join(t.TempDir(), "g.sfc")
	f, want := snesROM(t, path, 0xA5, day)
	if got := hash(t, c, f); got != want {
		t.Fatalf("first hash %s, want %s", got, want)
	}
	snesROM(t, path, 0x5A, day)
	if got := hash(t, c, f); got != want {
		t.Errorf("second hash %s, want the cached %s", got, want)
	}
}

func TestAGameWithAnotherMTimeIsHashedAgain(t *testing.T) {
	c := retroachievements.HashCache{Dir: t.TempDir()}
	path := filepath.Join(t.TempDir(), "g.sfc")
	f, _ := snesROM(t, path, 0xA5, day)
	hash(t, c, f)
	_, want := snesROM(t, path, 0x5A, day.Add(-time.Hour)) // an older dump copied over it
	if got := hash(t, c, f); got != want {
		t.Errorf("hash %s, want %s", got, want)
	}
}

func TestACueIsCheckedAgainstItsDataTrack(t *testing.T) {
	c := retroachievements.HashCache{Dir: t.TempDir()}
	dir := t.TempDir()
	sheet := filepath.Join(dir, "g.cue")
	writeAt(t, sheet, []byte("FILE \"g.bin\" BINARY\n  TRACK 01 MODE1/2048\n    INDEX 01 00:00:00\n"), day)
	bin := filepath.Join(dir, "g.bin")
	track := systemstest.SegaCDTrack()
	writeAt(t, bin, track, day)
	f, err := systems.Recognise(systems.All(), sheet)
	if err != nil {
		t.Fatal(err)
	}
	first := hash(t, c, f)
	track[0x180] = 'X' // another release, within the 512 bytes rcheevos hashes of a Sega CD
	writeAt(t, bin, track, day.Add(time.Hour))
	want, err := retroachievements.HashGame(f.System, sheet)
	if err != nil {
		t.Fatal(err)
	}
	if want == first {
		t.Fatal("the fixture's two discs hash alike")
	}
	if got := hash(t, c, f); got != want {
		t.Errorf("hash %s, want %s of the new track", got, want)
	}
}

func TestAnUnreadableCacheEntryIsHashedAgain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "g.sfc")
	f, want := snesROM(t, path, 0xA5, day)
	for name, content := range map[string]string{
		"not a hash": "garbage\n",
		"empty":      "",
		"too short":  want[:31] + "\n",
		"not hex":    "zz" + want[2:] + "\n",
	} {
		c := retroachievements.HashCache{Dir: t.TempDir()}
		if err := os.MkdirAll(c.Dir, 0o700); err != nil {
			t.Fatal(err)
		}
		writeAt(t, filepath.Join(c.Dir, paths.GameFileName(path)+".ra"), []byte(content), day)
		if got := hash(t, c, f); got != want {
			t.Errorf("%s: hash %q, want %s", name, got, want)
		}
	}
}

func TestAForgottenHashIsHashedAgain(t *testing.T) {
	c := retroachievements.HashCache{Dir: t.TempDir()}
	path := filepath.Join(t.TempDir(), "g.sfc")
	f, _ := snesROM(t, path, 0xA5, day)
	hash(t, c, f)
	_, want := snesROM(t, path, 0x5A, day) // same mtime: only forgetting makes it hash again
	c.Forget(path)
	if got := hash(t, c, f); got != want {
		t.Errorf("hash %s, want %s", got, want)
	}
	c.Forget(filepath.Join(t.TempDir(), "never.sfc")) // nothing cached: nothing to do
}
