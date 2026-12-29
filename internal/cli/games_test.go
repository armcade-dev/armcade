package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/choices"
	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/games"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/switchfs"
	"github.com/armcade-dev/armcade/internal/systems"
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

// streamed splits a streamed command's stdout: its items, one JSON line each, and the envelope, last.
func streamed(t *testing.T, stdout string) ([]map[string]json.RawMessage, decoded) {
	t.Helper()
	lines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
	items := make([]map[string]json.RawMessage, 0, len(lines)-1)
	for _, line := range lines[:len(lines)-1] {
		var item map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &item); err != nil || item["ok"] != nil || item["type"] != nil {
			t.Fatalf("not an item: %q (%v)", line, err)
		}
		items = append(items, item)
	}
	return items, decode(t, lines[len(lines)-1])
}

// listGames returns the games games list --long printed with --json.
func listGames(t *testing.T, stdout string) []games.Game {
	t.Helper()
	items, d := streamed(t, stdout)
	if !d.OK {
		t.Fatalf("listing failed: %q", stdout)
	}
	out := make([]games.Game, len(items))
	for i, item := range items {
		b, _ := json.Marshal(item)
		if err := json.Unmarshal(b, &out[i]); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func TestGamesListJSON(t *testing.T) {
	dir := gameDir(t)
	r := armcade(t, "--json", "games", "ls", "--long", dir)
	items, d := streamed(t, r.stdout)
	if r.code != ExitOK || len(items) != 1 || string(items[0]["title"]) != `"Mario Kart 8 Deluxe"` ||
		string(d.Data) != `{"count":1}` {
		t.Errorf("got code %d, stdout %s", r.code, r.stdout)
	}
}

func TestGamesListGoesOnPastAMissingPath(t *testing.T) {
	dir := gameDir(t)
	gone := filepath.Join(t.TempDir(), "gone")
	for _, long := range []string{"--long=false", "--long"} {
		r := armcade(t, "--json", "games", "list", long, gone, dir)
		items, d := streamed(t, r.stdout)
		if r.code != ExitOK || len(items) != 2 || string(items[0]["reason"]) != `"missing"` ||
			string(items[0]["path"]) != `"`+gone+`"` || items[0]["system"] != nil || items[1]["title"] == nil ||
			string(d.Data) != `{"count":2}` {
			t.Errorf("%s: got code %d, stdout %s", long, r.code, r.stdout)
		}
	}
}

func TestGamesListAllShowsSkipped(t *testing.T) {
	r := armcade(t, "games", "list", "--long", "--all", gameDir(t))
	if r.code != ExitOK || !strings.Contains(r.stdout, "Mario Kart 8 Deluxe") || !strings.Contains(r.stdout, "unknown") {
		t.Errorf("got code %d, stdout %q", r.code, r.stdout)
	}
}

func TestGamesListUnknownSystem(t *testing.T) {
	r := armcade(t, "--json", "games", "list", "--system", "nosuchsystem", gameDir(t))
	if d := decode(t, r.stdout); r.code != ExitError || d.Error == nil || d.Error.Code != errs.CodeNotFound {
		t.Errorf("got code %d, envelope %+v", r.code, d)
	}
}

func TestGamesListEmptyFolderJSON(t *testing.T) {
	r := armcade(t, "--json", "games", "list", t.TempDir())
	if want := `{"ok":true,"data":{"count":0}}` + "\n"; r.code != ExitOK || r.stdout != want {
		t.Errorf("got code %d, stdout %q; want %q", r.code, r.stdout, want)
	}
}

func TestGamesListEmptyFolder(t *testing.T) {
	r := armcade(t, "games", "list", t.TempDir())
	if r.code != ExitOK || r.stdout != "no games found\n" {
		t.Errorf("got code %d, stdout %q", r.code, r.stdout)
	}
}

func TestGamesShowReportsTheEmulatorAndItsProblems(t *testing.T) {
	r := armcade(t, "--json", "games", "show", filepath.Join(gameDir(t), "Mario Kart 8 Deluxe (Europe).nsp"))
	var g gameShowOutput
	if err := json.Unmarshal(decode(t, r.stdout).Data, &g); err != nil {
		t.Fatal(err)
	}
	if g.Emulator != "eden" || len(g.Problems) != 2 ||
		g.Problems[0].Code != errs.CodeEmulatorMissing || g.Problems[1].Code != errs.CodeSystemFilesMissing {
		t.Errorf("got emulator %q, problems %+v", g.Emulator, g.Problems)
	}
}

// TestSwitchSetupEndToEnd follows a new user: install Eden, point armcade at the dumps, see the game ready.
func TestSwitchSetupEndToEnd(t *testing.T) {
	firmware := systemstest.Firmware("", 30)
	tests := map[string]func(t *testing.T, bios string) string{ // writes a firmware dump, returns what to pick
		"firmware folder": func(t *testing.T, bios string) string {
			t.Helper()
			for name, content := range firmware {
				write(t, filepath.Join(bios, "firmware", name), content)
			}
			return filepath.Join(bios, "firmware")
		},
		"firmware zip": func(t *testing.T, bios string) string {
			t.Helper()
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
			mk8 := filepath.Join(roms, "Mario Kart 8 Deluxe (Europe).nsp")
			// Pinned raw: the plugin reads problems as a list, so a ready game's is [] and never null.
			if out := runIn(t, dirs, "--json", "games", "show", mk8).stdout; !strings.Contains(out, `"problems":[]`) {
				t.Errorf("want the game ready, got %s", out)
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
	shown := func() gameShowOutput {
		t.Helper()
		var g gameShowOutput
		if err := json.Unmarshal(decode(t, runIn(t, dirs, "--json", "games", "show", mk8).stdout).Data, &g); err != nil {
			t.Fatal(err)
		}
		return g
	}

	steps := []struct {
		args   []string
		code   errs.Code      // "" when it succeeds
		choice choices.Source // what games show says afterwards
	}{
		{nil, "", "default"},
		{[]string{"games", "use", mk8, "eden"}, "", "game"},
		{[]string{"games", "use", mk8, "cemu"}, errs.CodeNotFound, "game"},
		{[]string{"games", "use", mk8, "eden", "v0.3.0"}, errs.CodeUsage, "game"}, // a build runs every game with one version
		{[]string{"games", "use", filepath.Join(roms, "notes.txt"), "eden"}, errs.CodeGameUnknown, "game"},
		{[]string{"games", "use", mk8, "--default"}, "", "default"},
	}
	for _, s := range steps {
		if s.args != nil {
			r := runIn(t, dirs, append([]string{"--json"}, s.args...)...)
			if d := decode(t, r.stdout); (s.code == "" && !d.OK) || (s.code != "" && (d.Error == nil || d.Error.Code != s.code)) {
				t.Errorf("%v: got %+v, want code %q", s.args, d, s.code)
			}
		}
		if g := shown(); g.Emulator != "eden" || g.EmulatorChoice != s.choice {
			t.Errorf("after %v: games show says %s (%s)", s.args, g.Emulator, g.EmulatorChoice)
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
		code errs.Code
	}{
		"unknown key":      {[]string{"bios=" + keys}, errs.CodeSystemFileUnknown},
		"no key":           {[]string{keys}, errs.CodeUsage},
		"key twice":        {[]string{"prod_keys=" + keys, "prod_keys=" + keys}, errs.CodeUsage},
		"no such file":     {[]string{"prod_keys=" + filepath.Join(dir, "nope")}, errs.CodeNotFound},
		"not a firmware":   {[]string{"firmware=" + notes}, errs.CodeInvalidFile},
		"unknown emulator": {nil, errs.CodeNotFound},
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
		return listGames(t, runIn(t, dirs, "--json", "games", "list", "--long", roms).stdout)[0].Identity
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

func TestGamesListReadsKeysFromAFlatpakEden(t *testing.T) {
	roms := t.TempDir()
	xci := systemstest.XCI(systemstest.Entry{Name: "a.cnmt.nca", Data: systemstest.NCA(switchfs.Meta, 0x0100152000022000)})
	write(t, filepath.Join(roms, "Mario Kart 8 Deluxe.xci"), string(xci))
	identity := func(env *Env) string {
		t.Helper()
		return listGames(t, runEnv(t, env, nil, "--json", "games", "list", "--long", roms).stdout)[0].Identity
	}
	keysIn := func(home emulators.Home, content string) {
		write(t, filepath.Join(home.Data, "eden", "keys", "prod.keys"), content)
	}
	setup := func() (*Env, emulators.Home) {
		env := testEnv(testDirs(t))
		return env, withFlatpak(t, env, "eden-flatpak", "eden", "dev.eden_emu.eden")
	}

	env, flatpak := setup()
	if id := identity(env); id != "" {
		t.Errorf("no keys anywhere: identity %q, want none", id)
	}
	keysIn(flatpak, systemstest.ProdKeys())
	if id := identity(env); id != "switch:0100152000022000" {
		t.Errorf("keys only in the Flatpak: identity %q", id)
	}

	env, flatpak = setup()
	keysIn(env.home(), systemstest.ProdKeys())
	keysIn(flatpak, "header_key = 0000000000000000000000000000000000000000000000000000000000000000\n")
	if id := identity(env); id != "switch:0100152000022000" {
		t.Errorf("keys in both: identity %q, want armcade's keys used", id)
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
		g.Settings[i].Value != "3" || g.Settings[i].From != config.ScopeGame {
		t.Errorf("got %+v", g)
	}
	for code, path := range map[errs.Code]string{
		errs.CodeGameUnknown: filepath.Join(roms, "notes.txt"), errs.CodeNotAGame: filepath.Join(roms, "MK8 Update.nsp"),
		errs.CodeGameMissing: filepath.Join(roms, "nope.nsp"),
	} {
		if d := decode(t, runIn(t, dirs, "--json", "games", "show", path).stdout); d.Error == nil || d.Error.Code != code {
			t.Errorf("%s: got %+v, want %s", path, d, code)
		}
	}
}

// games show is for one game: a library is read with games list --long and doctor.
func TestGamesShowTakesOnePath(t *testing.T) {
	roms := gameDir(t)
	mk8 := filepath.Join(roms, "Mario Kart 8 Deluxe (Europe).nsp")
	r := armcade(t, "--json", "games", "show", mk8, mk8)
	if d := decode(t, r.stdout); r.code != ExitUsage || d.Error == nil || d.Error.Code != errs.CodeUsage {
		t.Errorf("got code %d, stdout %s; want usage", r.code, r.stdout)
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
	if g := listGames(t, runIn(t, dirs, "--json", "games", "ls", link).stdout)[0]; g.Path != filepath.Join(roms, mk8) {
		t.Errorf("listed %s, want %s", g.Path, filepath.Join(roms, mk8))
	}
	var g gameShowOutput
	if err := json.Unmarshal(decode(t, runIn(t, dirs, "--json", "games", "show", filepath.Join(link, mk8)).stdout).Data,
		&g); err != nil {
		t.Fatal(err)
	}
	if g.Path != filepath.Join(roms, mk8) || g.EmulatorChoice != "game" {
		t.Errorf("got %s (choice %s), want %s with its own choice", g.Path, g.EmulatorChoice, filepath.Join(roms, mk8))
	}
}

func listKeys(t *testing.T, r result) []map[string]json.RawMessage {
	t.Helper()
	items, _ := streamed(t, r.stdout)
	return items
}

func TestGamesListBadKindIsUsage(t *testing.T) {
	r := armcade(t, "--json", "games", "list", gameDir(t), "--kind", "game,demo")
	if d := decode(t, r.stdout); d.OK || d.Error == nil || d.Error.Code != errs.CodeUsage || r.code != ExitUsage {
		t.Errorf("got %s, want usage", r.stdout)
	}
}

func TestGamesListIsByNameUnlessLong(t *testing.T) {
	dir := gameDir(t)
	byName := listKeys(t, armcade(t, "--json", "games", "list", dir))
	if len(byName) != 1 || len(byName[0]) != 4 || byName[0]["path"] == nil || byName[0]["title"] == nil ||
		byName[0]["systems"] == nil || string(byName[0]["kind"]) != `"game"` {
		t.Errorf("by name: got %v, want only path, title, systems and kind", byName)
	}
	long := listKeys(t, armcade(t, "--json", "games", "list", dir, "--long"))
	if len(long) != 1 {
		t.Fatalf("--long: got %v", long)
	}
	var files []string
	var size int64
	_ = json.Unmarshal(long[0]["files"], &files)
	_ = json.Unmarshal(long[0]["size"], &size)
	if long[0]["system"] == nil || long[0]["identity"] == nil || len(files) != 1 ||
		files[0] != filepath.Join(dir, "Mario Kart 8 Deluxe (Europe).nsp") || size <= 0 {
		t.Errorf("--long: got %v", long[0])
	}
	if string(long[0]["emulator"]) != `"eden"` || string(long[0]["emulator_choice"]) != `"default"` {
		t.Errorf("--long: got emulator %s (%s), want eden (default), as games show", long[0]["emulator"],
			long[0]["emulator_choice"])
	}
	if long[0]["own"] != nil {
		t.Errorf("--long gives own for a game without choices of its own")
	}
	if string(long[0]["problems"]) != "[]" {
		t.Errorf("--long: got problems %s, want []: the system's are doctor's", long[0]["problems"])
	}
}

// --long gives a game's own problems, those of the file, not its system's.
func TestGamesListGivesAGamesOwnProblems(t *testing.T) {
	dir := t.TempDir()
	iso := filepath.Join(dir, "Blur.iso")
	disc := systemstest.PS3Disc("BLUS30187", "Blur")
	copy(disc, []byte{0, 0, 0, 2}) // encrypted regions, as a Redump dump
	write(t, iso, string(disc))
	dump := filepath.Join(dir, "Mario Kart 7.3ds")
	write(t, dump, string(systemstest.NCSD(0x0004000000030800, false)))
	want := map[string]errs.Code{iso: errs.CodeDiscKeyMissing, dump: errs.CodeGameEncrypted}
	items, _ := streamed(t, armcade(t, "--json", "games", "list", "--long", dir).stdout)
	if len(items) != 2 {
		t.Fatalf("got %v", items)
	}
	for _, item := range items {
		var path string
		var problems []*errs.Error
		_ = json.Unmarshal(item["path"], &path)
		_ = json.Unmarshal(item["problems"], &problems)
		if len(problems) != 1 || problems[0].Code != want[path] || problems[0].Params["path"] != path {
			t.Errorf("%s: got problems %+v, want %s", path, problems, want[path])
		}
	}
}

// own marks a game with its own emulator choice or its own settings in the emulator that runs it.
func TestGamesListMarksAGameWithItsOwnChoices(t *testing.T) {
	roms := gameDir(t)
	mk8 := filepath.Join(roms, "Mario Kart 8 Deluxe (Europe).nsp")
	own := func(dirs paths.Dirs) string {
		t.Helper()
		items, _ := streamed(t, runIn(t, dirs, "--json", "games", "list", "--long", roms).stdout)
		if len(items) != 1 {
			t.Fatalf("got %v", items)
		}
		return string(items[0]["own"])
	}
	dirs := testDirs(t)
	if got := own(dirs); got != "" {
		t.Errorf("nothing chosen: got own %s", got)
	}
	runIn(t, dirs, "games", "use", mk8, "eden-nightly")
	if got := own(dirs); got != "true" {
		t.Errorf("its own emulator: got own %q", got)
	}
	runIn(t, dirs, "games", "use", mk8, "--default")
	runIn(t, dirs, "config", "set", "--emulator", "eden", "--game", mk8, "render_scale", "3")
	if got := own(dirs); got != "true" {
		t.Errorf("its own settings: got own %q", got)
	}
}

func TestGamesListAllNeedsLong(t *testing.T) {
	r := armcade(t, "--json", "games", "list", "--all", gameDir(t))
	if d := decode(t, r.stdout); r.code != ExitUsage || d.Error == nil || d.Error.Code != errs.CodeUsage {
		t.Errorf("got code %d, envelope %+v", r.code, d)
	}
}

func TestGamesListSystemFiltersCandidates(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a.nsp"), "")
	write(t, filepath.Join(dir, "b.chd"), "")
	for system, want := range map[string]string{"switch": "a.nsp", "psp": "b.chd"} {
		got := listKeys(t, armcade(t, "--json", "games", "list", "--system", system, dir))
		var path string
		if len(got) == 1 {
			_ = json.Unmarshal(got[0]["path"], &path)
		}
		if path != filepath.Join(dir, want) {
			t.Errorf("--system %s: got %v, want %s", system, got, want)
		}
	}
}

func TestAnnotateReportsASystemWithoutAnEmulator(t *testing.T) {
	dir := t.TempDir()
	chosen := choices.Store{Games: dir, Systems: dir, Builds: emulators.NewBuilds(catalog.Catalog{}, emulators.Finder{}),
		Arch: platform.Current()}
	game := systems.File{Path: "/roms/Patapon.iso", System: systems.PSPID, Kind: systems.KindGame}
	out, err := annotate(t.Context(), games.Of(game, systems.All()), testEnv(testDirs(t)).checker(), chosen)
	if err != nil || out.Emulator != "" || len(out.Problems) != 1 || out.Problems[0].Code != errs.CodeEmulatorUnsupported ||
		out.Problems[0].Params["system"] != systems.PSPID {
		t.Errorf("got %+v, %v; want emulator_unsupported for psp", out, err)
	}
}

func TestGamesShowGivesA3DSGameItsUpdateAndDLC(t *testing.T) {
	dirs := testDirs(t)
	dir := t.TempDir()
	const sun = 0x0004000000164800
	game := filepath.Join(dir, "Pokemon Sun.cxi")
	write(t, game, string(systemstest.NCCH(sun, true)))
	update := filepath.Join(dir, "Pokemon Sun update.cia")
	write(t, update, string(systemstest.N3DSCIA(0x0004000E00164800, 2112, systemstest.N3DSUpdate(sun, true))))
	dlc := filepath.Join(dir, "Pokemon Sun DLC") // installed, as games copy unpacks a CIA
	write(t, filepath.Join(dlc, systems.N3DSTMDMarker), string(systemstest.N3DSTMD(0x0004008C00164800, 0,
		systemstest.N3DSDLC(sun, 0))))
	moon := filepath.Join(dir, "Pokemon Moon update.cia") // another game's
	write(t, moon, string(systemstest.N3DSCIA(0x0004000E00175E00, 0, systemstest.N3DSUpdate(0x0004000000175E00, true))))
	show := func(arch platform.Arch) []string {
		t.Helper()
		env := testEnv(dirs)
		env.Arch = arch
		r := runEnv(t, env, nil, "--json", "games", "show", game)
		var g gameShowOutput
		if err := json.Unmarshal(decode(t, r.stdout).Data, &g); err != nil || r.code != ExitOK {
			t.Fatalf("got code %d, %v, stdout %q", r.code, err, r.stdout)
		}
		return g.Extras
	}
	if got := show(platform.ARM64); !slices.Equal(got, []string{dlc, update}) {
		t.Errorf("extras %v, want the DLC and update next to the game", got)
	}
	if got := show(platform.AMD64); !slices.Equal(got, []string{dlc, update}) {
		t.Errorf("extras %v without Azahar, want the same", got)
	}
}

func TestGamesShowDoesNotReadTheSiblingsOfAGameWithoutExtras(t *testing.T) {
	dir := t.TempDir()
	patapon := filepath.Join(dir, "Patapon.iso")
	write(t, patapon, string(systemstest.PSPDisc("UCES00995")))
	if err := os.Chmod(dir, 0o300); err != nil { // its files open, but the folder cannot be listed
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	r := armcade(t, "--json", "games", "show", patapon)
	var g gameShowOutput
	if err := json.Unmarshal(decode(t, r.stdout).Data, &g); err != nil || r.code != ExitOK {
		t.Fatalf("got code %d, %v, stdout %q", r.code, err, r.stdout)
	}
	info, _ := os.Stat(patapon)
	if !slices.Equal(g.Files, []string{patapon}) || g.Size != info.Size() || len(g.Extras) != 0 {
		t.Errorf("got files %v, size %d, extras %v", g.Files, g.Size, g.Extras)
	}
}

// jsonLines splits a job's --json output into its progress lines and its envelope.
func jsonLines(t *testing.T, out string) ([]progressLine, decoded) {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(out), "\n")
	progress := make([]progressLine, 0, len(lines)-1)
	for _, l := range lines[:len(lines)-1] {
		var p progressLine
		if err := json.Unmarshal([]byte(l), &p); err != nil || p.Type != "progress" {
			t.Fatalf("not a progress line: %q", l)
		}
		progress = append(progress, p)
	}
	return progress, decode(t, lines[len(lines)-1])
}

func TestGamesCopyJSON(t *testing.T) {
	roms := gameDir(t)
	mk8 := filepath.Join(roms, "Mario Kart 8 Deluxe (Europe).nsp")
	link := filepath.Join(t.TempDir(), "SD") // the destination through a link: the copy's path is the real one
	if err := os.Symlink(roms, link); err != nil {
		t.Fatal(err)
	}
	r := armcade(t, "--json", "games", "copy", mk8, filepath.Join(link, "copy"))
	progress, d := jsonLines(t, r.stdout)
	var c games.Copied
	if err := json.Unmarshal(d.Data, &c); err != nil || r.code != ExitOK {
		t.Fatalf("code %d, %v, stdout %q", r.code, err, r.stdout)
	}
	want := filepath.Join(roms, "copy", "Mario Kart 8 Deluxe (Europe).nsp")
	if c.Path != want || !slices.Equal(c.Files, []string{want}) {
		t.Errorf("got %+v, want %s", c, want)
	}
	if len(progress) == 0 || progress[0].Step != "copy" || progress[0].Item != mk8 ||
		progress[len(progress)-1].Progress != 1 {
		t.Errorf("progress %+v", progress)
	}
	if again := armcade(t, "--json", "games", "copy", mk8, roms); decode(t, again.stdout).Error.Code != errs.CodeAlreadyExists {
		t.Errorf("into its own folder: %q", again.stdout)
	}
}

func TestGamesMoveCarriesTheChoice(t *testing.T) {
	dirs := testDirs(t)
	roms := gameDir(t)
	mk8 := filepath.Join(roms, "Mario Kart 8 Deluxe (Europe).nsp")
	runIn(t, dirs, "games", "use", mk8, "eden")
	_, d := jsonLines(t, runIn(t, dirs, "--json", "games", "move", mk8, filepath.Join(roms, "moved")).stdout)
	var c games.Copied
	if err := json.Unmarshal(d.Data, &c); err != nil || !d.OK {
		t.Fatalf("move: %+v, %v", d, err)
	}
	var g gameShowOutput
	if err := json.Unmarshal(decode(t, runIn(t, dirs, "--json", "games", "show", c.Path).stdout).Data, &g); err != nil {
		t.Fatal(err)
	}
	if g.EmulatorChoice != "game" {
		t.Errorf("the moved game: choice %q, want game", g.EmulatorChoice)
	}
	if d := decode(t, runIn(t, dirs, "--json", "games", "show", mk8).stdout); d.Error == nil ||
		d.Error.Code != errs.CodeGameMissing {
		t.Errorf("the old path: %+v", d)
	}
}

func TestGamesRemove(t *testing.T) {
	dirs := testDirs(t)
	roms := gameDir(t)
	update := filepath.Join(roms, "MK8 Update.nsp")
	write(t, update, string(systemstest.SwitchGame("0100152000022800")))
	if d := decode(t, runIn(t, dirs, "--json", "games", "remove", update).stdout); !d.OK {
		t.Errorf("an update: %+v", d)
	}
	if _, err := os.Stat(update); !errors.Is(err, fs.ErrNotExist) {
		t.Error("the update is still there")
	}
	notes := filepath.Join(roms, "notes.txt")
	if d := decode(t, runIn(t, dirs, "--json", "games", "remove", notes).stdout); d.Error == nil ||
		d.Error.Code != errs.CodeGameUnknown {
		t.Errorf("not a game: %+v", d)
	}
	if _, err := os.Stat(notes); err != nil {
		t.Error("a file that is no game was removed")
	}
	mk8 := filepath.Join(roms, "Mario Kart 8 Deluxe (Europe).nsp")
	runIn(t, dirs, "games", "use", mk8, "eden")
	if err := os.Remove(mk8); err != nil {
		t.Fatal(err)
	}
	if d := decode(t, runIn(t, dirs, "--json", "games", "remove", mk8).stdout); !d.OK {
		t.Errorf("a game already gone: %+v", d)
	}
	write(t, mk8, string(systemstest.SwitchGame("0100152000022000")))
	var g gameShowOutput
	if err := json.Unmarshal(decode(t, runIn(t, dirs, "--json", "games", "show", mk8).stdout).Data, &g); err != nil {
		t.Fatal(err)
	}
	if g.EmulatorChoice == "game" {
		t.Error("removing a game gone by hand did not forget its choice")
	}
}

func TestGamesRemoveRefusesAFolderThatIsNoGame(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Photos")
	write(t, filepath.Join(dir, "holiday.jpg"), "jpeg")
	if d := decode(t, armcade(t, "--json", "games", "remove", dir).stdout); d.Error == nil || d.Error.Code != errs.CodeGameUnknown {
		t.Errorf("got %+v, want game_unknown", d)
	}
	if _, err := os.Stat(filepath.Join(dir, "holiday.jpg")); err != nil {
		t.Errorf("the folder lost its files: %v", err)
	}
}

func TestGamesRemoveRefusesAGameFolderHoldingOtherGames(t *testing.T) {
	ps3 := filepath.Join(t.TempDir(), "ps3")
	for rel, data := range systemstest.PS3Files("BLUS30187", "Blur") { // unpacked straight into the system's folder
		write(t, filepath.Join(ps3, rel), data)
		write(t, filepath.Join(ps3, "LittleBigPlanet", rel), data)
	}
	if d := decode(t, armcade(t, "--json", "games", "remove", ps3).stdout); d.Error == nil || d.Error.Code != errs.CodeHoldsGames {
		t.Errorf("got %+v, want holds_games", d)
	}
	if _, err := os.Stat(filepath.Join(ps3, "LittleBigPlanet", "PS3_DISC.SFB")); err != nil {
		t.Errorf("the other game is gone: %v", err)
	}
}

func TestFilesAddRunsTheEmulatorItInstalls(t *testing.T) {
	env := testEnv(testDirs(t))
	env.Arch = "riscv64" // no RPCS3 build: the firmware cannot be installed
	firmware := filepath.Join(t.TempDir(), "PS3UPDAT.PUP")
	write(t, firmware, "SCEUF")
	d := decode(t, runEnv(t, env, nil, "--json", "emulators", "files", "add", "rpcs3", "firmware="+firmware).stdout)
	if d.Error == nil || d.Error.Code != errs.CodeEmulatorUnsupported || d.Error.Params["arch"] != "riscv64" {
		t.Errorf("got %+v, want emulator_unsupported for riscv64", d)
	}
}

func TestGamesShowReportsAMissingDiscKey(t *testing.T) {
	iso := filepath.Join(t.TempDir(), "Blur.iso")
	disc := systemstest.PS3Disc("BLUS30187", "Blur")
	copy(disc, []byte{0, 0, 0, 2}) // encrypted regions, as a Redump dump
	write(t, iso, string(disc))
	var g gameShowOutput
	if err := json.Unmarshal(decode(t, armcade(t, "--json", "games", "show", iso).stdout).Data, &g); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(g.Problems, func(p *errs.Error) bool {
		return p.Code == errs.CodeDiscKeyMissing && p.Params["path"] == iso
	}) {
		t.Errorf("problems %+v, want disc_key_missing", g.Problems)
	}
}

func TestAnEncrypted3DSDumpIsListedAndRefusedToRun(t *testing.T) {
	dirs := testDirs(t)
	dump := filepath.Join(t.TempDir(), "Mario Kart 7.3ds")
	write(t, dump, string(systemstest.NCSD(0x0004000000030800, false)))
	var g gameShowOutput
	if err := json.Unmarshal(decode(t, runIn(t, dirs, "--json", "games", "show", dump).stdout).Data, &g); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(g.Problems, func(p *errs.Error) bool {
		return p.Code == errs.CodeGameEncrypted && p.Params["path"] == dump
	}) {
		t.Errorf("problems %+v, want game_encrypted", g.Problems)
	}

	env := testEnv(dirs)
	env.Arch = platform.ARM64 // Azahar's only build: run stops before installing it
	r := runEnv(t, env, nil, "--json", "run", dump)
	if d := decode(t, r.stdout); r.code != ExitError || d.Error == nil || d.Error.Code != errs.CodeGameEncrypted {
		t.Errorf("run: code %d, envelope %+v, want game_encrypted", r.code, d)
	}
}

func TestGamesListStopsWhenCancelled(t *testing.T) {
	dir := gameDir(t)
	dump := filepath.Join(dir, "dump") // a long walk with no item
	if err := os.Mkdir(dump, 0o700); err != nil {
		t.Fatal(err)
	}
	for i := range 500 {
		if err := os.WriteFile(filepath.Join(dump, strconv.Itoa(i)+".dat"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, long := range []string{"--long=false", "--long"} {
		before := runtime.NumGoroutine()
		ctx, cancel := context.WithCancel(t.Context())
		env := testEnv(testDirs(t))
		var reads atomic.Int32 // the walk asks the time at every entry it reads (--json): SIGTERM at the 20th
		env.Now = func() time.Time {
			if reads.Add(1) == 20 {
				cancel()
			}
			return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
		}
		var out, errOut bytes.Buffer
		env.Stdout, env.Stderr = &out, &errOut
		root := NewRootCmd(env)
		root.SetContext(ctx)
		code := execute(root, env, []string{"--json", "games", "list", long, dir}, &errOut)
		cancel()
		lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
		last := decode(t, lines[len(lines)-1])
		if code != ExitError || last.OK || last.Error.Code != errs.CodeCancelled {
			t.Errorf("%s: got code %d, stdout %s", long, code, out.String())
		}
		if n := reads.Load(); n > 20 {
			t.Errorf("%s: the walk read %d entries, want it stopped at the 20th", long, n)
		}
		// Every goroutine of the listing has ended when the command returns.
		if after := runtime.NumGoroutine(); after > before {
			t.Errorf("%s: %d goroutines before, %d after", long, before, after)
		}
	}
}

// A game's settings are in the config of the build that runs it: its pick, which --emulator must name.
func TestGameConfigGoesToTheBuildRunningIt(t *testing.T) {
	env := systemDolphinEnv(t) // the system's Dolphin, armcade's base config, runs GameCube games by default
	flatpak := withFlatpak(t, env, "dolphin-flatpak", "dolphin", "org.DolphinEmu.dolphin-emu")
	game := gameCubeGame(t)
	gameFile := func(home emulators.Home) string {
		return filepath.Join(home.Data, "dolphin-emu", "GameSettings", "GLMP01.ini")
	}
	set := func(emulator, scale string) result {
		return runEnv(t, env, nil, "--json", "config", "set", "--emulator", emulator, "--game", game, "render_scale", scale)
	}
	if r := set("dolphin", "2"); r.code != ExitOK || !exists(gameFile(env.home())) || exists(gameFile(flatpak)) {
		t.Fatalf("by default: code %d, stdout %q; want the system Dolphin's file only", r.code, r.stdout)
	}
	if r := runEnv(t, env, nil, "games", "use", game, "dolphin-flatpak"); r.code != ExitOK {
		t.Fatalf("games use: %q", r.stderr)
	}
	for _, emulator := range []string{"dolphin", "dolphin-flatpak"} {
		if err := os.RemoveAll(flatpak.Data); err != nil {
			t.Fatal(err)
		}
		if r := set(emulator, "3"); r.code != ExitOK || !exists(gameFile(flatpak)) {
			t.Errorf("--emulator %s: code %d, stdout %q; want the Flatpak's file", emulator, r.code, r.stdout)
		}
	}
	if d := decode(t, set("dolphin-dev", "3").stdout); d.Error == nil || d.Error.Code != errs.CodeUsage {
		t.Errorf("--emulator dolphin-dev for a game the Flatpak runs: %+v, want %s", d.Error, errs.CodeUsage)
	}
	var show gameShowOutput
	if err := jsonData(t, runEnv(t, env, nil, "--json", "games", "show", game), &show); err != nil {
		t.Fatal(err)
	}
	if i := slices.IndexFunc(show.Settings, func(v config.Value) bool { return v.Key == config.RenderScale }); i < 0 ||
		show.Settings[i].Value != "3" || show.Settings[i].From != config.ScopeGame {
		t.Errorf("games show: %+v, want the Flatpak's render_scale 3", show.Settings)
	}
}

// exists tells whether path is there.
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// A game's updates and DLC are the user's files: they stay unless asked for, and then only the game's own go.
func TestGamesRemoveTakesAGamesExtrasOnlyWhenAsked(t *testing.T) {
	dirs := testDirs(t)
	roms := gameDir(t)
	mk8 := filepath.Join(roms, "Mario Kart 8 Deluxe (Europe).nsp")
	update := filepath.Join(roms, "MK8 Update.nsp")
	other := filepath.Join(roms, "Another game's update.nsp")
	write(t, update, string(systemstest.SwitchGame("0100152000022800")))
	write(t, other, string(systemstest.SwitchGame("010015100B514800")))
	copyOf := filepath.Join(t.TempDir(), "kept")
	runIn(t, dirs, "games", "copy", mk8, copyOf)
	kept := filepath.Join(copyOf, filepath.Base(mk8))
	if r := runIn(t, dirs, "--json", "games", "remove", kept); r.code != ExitOK || there(kept) || !there(update) {
		t.Fatalf("without --extras: got %s, want the game alone removed", r.stdout)
	}
	r := runIn(t, dirs, "--json", "games", "remove", mk8, "--extras")
	var out gameRemoveOutput
	if err := json.Unmarshal(decode(t, r.stdout).Data, &out); err != nil {
		t.Fatal(err)
	}
	if r.code != ExitOK || !slices.Equal(out.Extras, []string{update}) || there(mk8) || there(update) {
		t.Errorf("got %s, want the game and its update removed", r.stdout)
	}
	if !there(other) {
		t.Error("another game's update is gone")
	}
	// An update is removed alone, whatever is asked.
	if r := runIn(t, dirs, "--json", "games", "remove", other, "--extras"); r.code != ExitOK || there(other) {
		t.Errorf("an update: got %s", r.stdout)
	}
}

// The plugin copies updates and DLC into updates.dir, not next to the game: they are its extras there too, in
// subfolders as the emulator reads them, each once when that folder is the game's own.
func TestAGamesExtrasAreFoundInTheUpdatesFolder(t *testing.T) {
	roms, updates := t.TempDir(), t.TempDir()
	mk8 := filepath.Join(roms, "Mario Kart 8 Deluxe.nsp")
	beside := filepath.Join(roms, "MK8 Update.nsp")
	inUpdates := filepath.Join(updates, "mk8", "MK8 DLC.nsp")
	other := filepath.Join(updates, "Another game's update.nsp")
	write(t, mk8, string(systemstest.SwitchGame("0100152000022000")))
	write(t, beside, string(systemstest.SwitchGame("0100152000022800")))
	write(t, inUpdates, string(systemstest.SwitchGame("0100152000023001")))
	write(t, other, string(systemstest.SwitchGame("010015100B514800")))

	dirs := testDirs(t)
	setDir := func(dir string) {
		t.Helper()
		if r := runIn(t, dirs, "config", "set", "--emulator", "eden", "updates.dir", dir); r.code != ExitOK {
			t.Fatalf("config set updates.dir: %+v", r)
		}
	}
	show := func() gameShowOutput {
		t.Helper()
		var g gameShowOutput
		if err := jsonData(t, runIn(t, dirs, "--json", "games", "show", mk8), &g); err != nil {
			t.Fatal(err)
		}
		return g
	}
	setDir(roms)
	if got := show().Extras; !slices.Equal(got, []string{beside}) {
		t.Errorf("updates.dir the game's folder: extras %v, want %v", got, []string{beside})
	}
	setDir(updates)
	want := []string{beside, inUpdates}
	if g := show(); !slices.Equal(g.Extras, want) || g.ExtrasSize == 0 {
		t.Errorf("extras %v (%d bytes), want %v", g.Extras, g.ExtrasSize, want)
	}
	var out gameRemoveOutput
	if err := jsonData(t, runIn(t, dirs, "--json", "games", "remove", mk8, "--extras"), &out); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(out.Extras, want) || there(mk8) || there(beside) || there(inUpdates) || !there(other) {
		t.Errorf("remove --extras: got %+v, want the game and its extras gone, another game's kept", out)
	}
}

// extrasFixture is a Switch game, and Eden's updates.dir set to a folder of its own.
func extrasFixture(t *testing.T) (dirs paths.Dirs, game, updates string) {
	t.Helper()
	dirs, updates = testDirs(t), t.TempDir()
	game = filepath.Join(t.TempDir(), "Mario Kart 8 Deluxe.nsp")
	write(t, game, string(systemstest.SwitchGame("0100152000022000")))
	if r := runIn(t, dirs, "config", "set", "--emulator", "eden", "updates.dir", updates); r.code != ExitOK {
		t.Fatalf("config set updates.dir: %+v", r)
	}
	return dirs, game, updates
}

// A link in the updates folder takes no room there, and what it points at is kept elsewhere for something else.
func TestAnExtraLinkedFromElsewhereIsNotDeleted(t *testing.T) {
	dirs, game, updates := extrasFixture(t)
	archived := filepath.Join(t.TempDir(), "MK8 Update.nsp")
	write(t, archived, string(systemstest.SwitchGame("0100152000022800")))
	if err := os.Symlink(archived, filepath.Join(updates, "MK8 Update.nsp")); err != nil {
		t.Fatal(err)
	}
	var g gameShowOutput
	if err := jsonData(t, runIn(t, dirs, "--json", "games", "show", game), &g); err != nil || len(g.Extras) != 0 {
		t.Errorf("show: extras %v, %v; want none", g.Extras, err)
	}
	if r := runIn(t, dirs, "--json", "games", "remove", game, "--extras"); r.code != ExitOK || there(game) {
		t.Errorf("remove: %s", r.stdout)
	}
	if !there(archived) {
		t.Error("the file linked from the updates folder is gone")
	}
}

// updates.dir may be a folder of everything: the files of other systems in it are not opened.
func TestLookingForExtrasOpensNoOtherSystemsFiles(t *testing.T) {
	_, game, updates := extrasFixture(t)
	update := filepath.Join(updates, "MK8 Update.nsp")
	write(t, update, string(systemstest.SwitchGame("0100152000022800")))
	write(t, filepath.Join(updates, "psp", "Patapon.iso"), string(systemstest.PSPDisc("UCES00995")))
	env := testEnv(testDirs(t))
	f, err := systems.Resolve(env.systems(), game)
	if err != nil {
		t.Fatal(err)
	}
	g := games.Of(f, env.systems())
	for _, s := range extrasOptions(env, g, true).Systems {
		if s.ID() != systems.SwitchID {
			t.Errorf("reads files of %s for a Switch game", s.ID())
		}
	}
	if found := extrasIn(env, g, updates, true); len(found) != 1 || found[0].Path != update {
		t.Errorf("got %v, want the update", found)
	}
}

// Every extra is checked before anything is deleted: one that cannot go leaves them all, and the game.
func TestAnExtraThatCannotBeRemovedLeavesEverything(t *testing.T) {
	dirs, updates, dir := testDirs(t), t.TempDir(), t.TempDir()
	game := filepath.Join(dir, "Patapon.iso")
	write(t, game, string(systemstest.PSPDisc("UCES00995")))
	if r := runIn(t, dirs, "config", "set", "--emulator", "ppsspp", "updates.dir", updates); r.code != ExitOK {
		t.Fatalf("config set updates.dir: %+v", r)
	}
	whole, holds := filepath.Join(updates, "UCES00995A"), filepath.Join(updates, "UCES00995B")
	for _, dlc := range []string{whole, holds, filepath.Join(holds, "UCES00995C")} {
		write(t, filepath.Join(dlc, "PARAM.PBP"), string(systemstest.PSPDLC("UCES00995", "Extra")))
	}
	r := runIn(t, dirs, "--json", "games", "remove", game, "--extras")
	if d := decode(t, r.stdout); d.Error == nil || d.Error.Code != errs.CodeHoldsGames {
		t.Fatalf("got %s, want holds_games", r.stdout)
	}
	if !there(game) || !there(whole) || !there(holds) {
		t.Error("something was deleted before the extra that cannot be")
	}
}
