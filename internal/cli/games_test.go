package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/games"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

func gameDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string][]byte{
		"Mario Kart 8 Deluxe (Europe).nsp": systemstest.SwitchGame("0100152000022000"),
		"notes.txt":                        []byte("hi"),
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestGamesListJSON(t *testing.T) {
	dir := gameDir(t)
	r := armcade(t, "--json", "games", "ls", dir)
	d := decode(t, r.stdout)
	var l games.Listing
	if err := json.Unmarshal(d.Data, &l); err != nil {
		t.Fatal(err)
	}
	if r.code != ExitOK || len(l.Games) != 1 || l.Games[0].Title != "Mario Kart 8 Deluxe" || l.Skipped != nil {
		t.Errorf("got code %d, listing %+v", r.code, l)
	}
}

func TestGamesListAllShowsSkipped(t *testing.T) {
	r := armcade(t, "games", "list", "--all", gameDir(t))
	if r.code != ExitOK || !strings.Contains(r.stdout, "Mario Kart 8 Deluxe") || !strings.Contains(r.stdout, "skipped: unknown") {
		t.Errorf("got code %d, stdout %q", r.code, r.stdout)
	}
}

func TestGamesListUnknownSystem(t *testing.T) {
	r := armcade(t, "--json", "games", "list", "--system", "dreamcast", gameDir(t))
	if d := decode(t, r.stdout); r.code != ExitError || d.Error == nil || d.Error.Code != errs.NotFound {
		t.Errorf("got code %d, envelope %+v", r.code, d)
	}
}

// TestGamesListEmptyFolderJSON pins the raw JSON: the plugin iterates data.games, so it must be [] and not null.
func TestGamesListEmptyFolderJSON(t *testing.T) {
	r := armcade(t, "--json", "games", "list", t.TempDir())
	if want := `{"ok":true,"data":{"games":[]}}` + "\n"; r.code != ExitOK || r.stdout != want {
		t.Errorf("got code %d, stdout %q; want %q", r.code, r.stdout, want)
	}
}

func TestGamesListEmptyFolder(t *testing.T) {
	r := armcade(t, "games", "list", t.TempDir())
	if r.code != ExitOK || r.stdout != "no games found\n" {
		t.Errorf("got code %d, stdout %q", r.code, r.stdout)
	}
}

func TestGamesListReportsTheEmulatorAndItsProblems(t *testing.T) {
	r := armcade(t, "--json", "games", "ls", gameDir(t))
	var l games.Listing
	if err := json.Unmarshal(decode(t, r.stdout).Data, &l); err != nil {
		t.Fatal(err)
	}
	g := l.Games[0]
	if g.Emulator != "eden" || len(g.Problems) != 2 ||
		g.Problems[0].Code != errs.EmulatorMissing || g.Problems[1].Code != errs.SystemFilesMissing {
		t.Errorf("got emulator %q, problems %+v", g.Emulator, g.Problems)
	}
}

// TestSwitchSetupEndToEnd follows a new user: install Eden, point armcade at the dumps, see the game ready.
func TestSwitchSetupEndToEnd(t *testing.T) {
	dirs := testDirs(t)
	roms := gameDir(t)
	bios := t.TempDir()
	keys := "header_key = 00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff\n"
	if err := os.WriteFile(filepath.Join(bios, "prod.keys"), []byte(keys), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(bios, "firmware"), 0o700); err != nil {
		t.Fatal(err)
	}
	for i := range 30 {
		if err := os.WriteFile(filepath.Join(bios, "firmware", fmt.Sprintf("%02d.nca", i)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{
		{"emulators", "install", "eden", "--from", self},
		{"config", "set", "system_files.dir", bios},
	} {
		if r := runIn(t, dirs, args...); r.code != ExitOK {
			t.Fatalf("%v: code %d, stderr %q", args, r.code, r.stderr)
		}
	}

	link := filepath.Join(dirs.UserData, "eden", "keys", "prod.keys")
	if target, _ := os.Readlink(link); target != filepath.Join(bios, "prod.keys") {
		t.Errorf("prod.keys -> %q", target)
	}
	var l games.Listing
	if err := json.Unmarshal(decode(t, runIn(t, dirs, "--json", "games", "ls", roms).stdout).Data, &l); err != nil {
		t.Fatal(err)
	}
	if len(l.Games) != 1 || len(l.Games[0].Problems) != 0 {
		t.Errorf("want the game ready, got %+v", l.Games)
	}
}
