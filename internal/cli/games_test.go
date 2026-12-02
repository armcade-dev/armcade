package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/games"
	"github.com/armcade-dev/armcade/internal/switchfs"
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
	firmware := systemstest.Firmware("", 30)
	tests := map[string]func(t *testing.T, bios string) string{ // writes a firmware dump, returns what to pick
		"firmware folder": func(t *testing.T, bios string) string {
			for name, content := range firmware {
				write(t, filepath.Join(bios, "firmware", name), content)
			}
			return filepath.Join(bios, "firmware")
		},
		"firmware zip": func(t *testing.T, bios string) string {
			path := filepath.Join(bios, "Firmware.21.2.0.zip")
			write(t, path, string(systemstest.Zip(firmware)))
			return path
		},
	}
	for name, dumpFirmware := range tests {
		t.Run(name, func(t *testing.T) {
			dirs := testDirs(t)
			roms := gameDir(t)
			bios := t.TempDir()
			keys := filepath.Join(bios, "my-keys.txt")
			write(t, keys, "header_key = 00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff\n")
			fw := dumpFirmware(t, bios)
			self, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}

			for _, args := range [][]string{
				{"emulators", "install", "eden", "--from", self},
				{"emulators", "files", "add", "eden", "prod_keys=" + keys, "firmware=" + fw},
			} {
				if r := runIn(t, dirs, args...); r.code != ExitOK {
					t.Fatalf("%v: code %d, stderr %q", args, r.code, r.stderr)
				}
			}

			if data, _ := os.ReadFile(filepath.Join(dirs.UserData, "eden", "keys", "prod.keys")); len(data) == 0 {
				t.Error("prod.keys not copied")
			}
			registered := filepath.Join(dirs.UserData, "eden", "nand", "system", "Contents", "registered")
			if entries, _ := os.ReadDir(registered); len(entries) != len(firmware) {
				t.Errorf("%d firmware files copied, want %d", len(entries), len(firmware))
			}
			var l games.Listing
			if err := json.Unmarshal(decode(t, runIn(t, dirs, "--json", "games", "ls", roms).stdout).Data, &l); err != nil {
				t.Fatal(err)
			}
			if len(l.Games) != 1 || len(l.Games[0].Problems) != 0 {
				t.Errorf("want the game ready, got %+v", l.Games)
			}
		})
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestGamesUse(t *testing.T) {
	dirs := testDirs(t)
	roms := gameDir(t)
	mk8 := filepath.Join(roms, "Mario Kart 8 Deluxe (Europe).nsp")
	listed := func() games.Game {
		t.Helper()
		var l games.Listing
		if err := json.Unmarshal(decode(t, runIn(t, dirs, "--json", "games", "ls", roms).stdout).Data, &l); err != nil {
			t.Fatal(err)
		}
		return l.Games[0]
	}

	steps := []struct {
		args   []string
		code   string // "" when it succeeds
		choice string // what games list says afterwards
	}{
		{nil, "", "default"},
		{[]string{"games", "use", mk8, "eden"}, "", "game"},
		{[]string{"games", "use", mk8, "cemu"}, errs.NotFound, "game"},
		{[]string{"games", "use", mk8, "eden", "v0.3.0"}, errs.Usage, "game"}, // a build runs every game with one version
		{[]string{"games", "use", filepath.Join(roms, "notes.txt"), "eden"}, errs.GameUnknown, "game"},
		{[]string{"games", "use", mk8, "--default"}, "", "default"},
	}
	for _, s := range steps {
		if s.args != nil {
			r := runIn(t, dirs, append([]string{"--json"}, s.args...)...)
			if d := decode(t, r.stdout); (s.code == "" && !d.OK) || (s.code != "" && (d.Error == nil || d.Error.Code != s.code)) {
				t.Errorf("%v: got %+v, want code %q", s.args, d, s.code)
			}
		}
		if g := listed(); g.Emulator != "eden" || g.EmulatorChoice != s.choice {
			t.Errorf("after %v: games list says %s (%s)", s.args, g.Emulator, g.EmulatorChoice)
		}
	}
}

func TestEmulatorsFilesAddErrors(t *testing.T) {
	dir := t.TempDir()
	notes := filepath.Join(dir, "notes.txt")
	write(t, notes, "hi")
	keys := filepath.Join(dir, "a.keys")
	write(t, keys, "header_key = 00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff\n")
	tests := map[string]struct {
		args []string
		code string
	}{
		"unknown key":      {[]string{"bios=" + keys}, errs.SystemFileUnknown},
		"no key":           {[]string{keys}, errs.Usage},
		"key twice":        {[]string{"prod_keys=" + keys, "prod_keys=" + keys}, errs.Usage},
		"no such file":     {[]string{"prod_keys=" + filepath.Join(dir, "nope")}, errs.NotFound},
		"not a firmware":   {[]string{"firmware=" + notes}, errs.InvalidFile},
		"unknown emulator": {nil, errs.NotFound},
	}
	for name, tt := range tests {
		emulator := "eden"
		if tt.args == nil {
			emulator, tt.args = "cemu", []string{"prod_keys=" + keys}
		}
		args := append([]string{"--json", "emulators", "files", "add", emulator}, tt.args...)
		if d := decode(t, armcade(t, args...).stdout); d.Error == nil || d.Error.Code != tt.code {
			t.Errorf("%s: got %+v, want %s", name, d, tt.code)
		}
	}
}

func TestGamesListIdentifiesXCIsWithTheInstalledKeys(t *testing.T) {
	dirs := testDirs(t)
	roms := t.TempDir()
	xci := systemstest.XCI(systemstest.Entry{Name: "a.cnmt.nca", Data: systemstest.NCA(switchfs.Meta, 0x0100152000022000)})
	write(t, filepath.Join(roms, "Mario Kart 8 Deluxe.xci"), string(xci))
	identity := func() string {
		t.Helper()
		var l games.Listing
		if err := json.Unmarshal(decode(t, runIn(t, dirs, "--json", "games", "list", roms).stdout).Data, &l); err != nil {
			t.Fatal(err)
		}
		return l.Games[0].Identity
	}
	if id := identity(); id != "" {
		t.Errorf("without keys: identity %q, want none", id)
	}
	keys := filepath.Join(t.TempDir(), "prod.keys")
	write(t, keys, systemstest.ProdKeys())
	runIn(t, dirs, "emulators", "files", "add", "eden", "prod_keys="+keys)
	if id := identity(); id != "switch:0100152000022000" {
		t.Errorf("with prod.keys installed: identity %q", id)
	}
}

func TestGamesShow(t *testing.T) {
	dirs := testDirs(t)
	roms := gameDir(t)
	mk8 := filepath.Join(roms, "Mario Kart 8 Deluxe (Europe).nsp")
	write(t, filepath.Join(roms, "MK8 Update.nsp"), string(systemstest.SwitchGame("0100152000022800")))
	runIn(t, dirs, "config", "set", "--emulator", "eden", "--game", mk8, "render_scale", "3")
	var g gameShowOutput
	if err := json.Unmarshal(decode(t, runIn(t, dirs, "--json", "games", "show", mk8).stdout).Data, &g); err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(g.Settings, func(v config.Value) bool { return v.Key == config.RenderScale })
	if g.Identity != "switch:0100152000022000" || len(g.Extras) != 1 || g.Emulator == "" || i < 0 ||
		g.Settings[i].Value != "3" || g.Settings[i].From != config.FromGame {
		t.Errorf("got %+v", g)
	}
	for code, path := range map[string]string{
		errs.GameUnknown: filepath.Join(roms, "notes.txt"), errs.NotAGame: filepath.Join(roms, "MK8 Update.nsp"),
		errs.GameMissing: filepath.Join(roms, "nope.nsp"),
	} {
		if d := decode(t, runIn(t, dirs, "--json", "games", "show", path).stdout); d.Error == nil || d.Error.Code != code {
			t.Errorf("%s: got %+v, want %s", path, d, code)
		}
	}
}

// Several paths give one entry each, in order: a path that cannot be shown carries its error and the rest still show.
func TestGamesShowSeveral(t *testing.T) {
	dirs := testDirs(t)
	roms := gameDir(t)
	mk8 := filepath.Join(roms, "Mario Kart 8 Deluxe (Europe).nsp")
	gone := filepath.Join(roms, "nope.nsp")
	var out struct {
		Games []struct {
			Path   string      `json:"path"`
			System string      `json:"system"`
			Error  *errs.Error `json:"error"`
		} `json:"games"`
	}
	data := decode(t, runIn(t, dirs, "--json", "games", "show", gone, mk8, filepath.Join(roms, "notes.txt")).stdout).Data
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Games) != 3 {
		t.Fatalf("got %d entries, want 3", len(out.Games))
	}
	if e := out.Games[0]; e.Error == nil || e.Error.Code != errs.GameMissing || e.Path != gone {
		t.Errorf("missing game: got %+v", e)
	}
	if e := out.Games[1]; e.Error != nil || e.Path != mk8 || e.System != "switch" {
		t.Errorf("game: got %+v", e)
	}
	if e := out.Games[2]; e.Error == nil || e.Error.Code != errs.GameUnknown {
		t.Errorf("not a game: got %+v", e)
	}
}

// A game reached through a symlinked folder is the same game: games list gives its real path, and a choice made
// through the link holds for the real path.
func TestGamesThroughALinkAreTheirRealPath(t *testing.T) {
	dirs := testDirs(t)
	roms := gameDir(t)
	link := filepath.Join(t.TempDir(), "SD")
	if err := os.Symlink(roms, link); err != nil {
		t.Fatal(err)
	}
	mk8 := "Mario Kart 8 Deluxe (Europe).nsp"
	if d := decode(t, runIn(t, dirs, "--json", "games", "use", filepath.Join(link, mk8), "eden").stdout); !d.OK {
		t.Fatalf("games use through the link: %+v", d)
	}
	var l games.Listing
	if err := json.Unmarshal(decode(t, runIn(t, dirs, "--json", "games", "ls", link).stdout).Data, &l); err != nil {
		t.Fatal(err)
	}
	if g := l.Games[0]; g.Path != filepath.Join(roms, mk8) || g.EmulatorChoice != "game" {
		t.Errorf("got %s (choice %s), want %s with its own choice", g.Path, g.EmulatorChoice, filepath.Join(roms, mk8))
	}
}
