package cli

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"slices"
	"testing"

	"github.com/armcade-dev/armcade/internal/choices"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

// formatFixture is a device of arch, with a home, and a folder of games written by content, whatever they are named.
type formatFixture struct {
	t    *testing.T
	env  *Env
	roms string
}

func newFormatFixture(t *testing.T, arch platform.Arch) formatFixture {
	t.Helper()
	dirs := testDirs(t)
	dirs.Home = filepath.Join(t.TempDir(), "home")
	env := testEnv(dirs)
	env.Arch = arch
	return formatFixture{t: t, env: env, roms: t.TempDir()}
}

// nup writes a NUP file holding the game titleID, named name; nsp a package.
func (f formatFixture) nup(name string, titleID uint64) string {
	f.t.Helper()
	path := filepath.Join(f.roms, name)
	write(f.t, path, string(systemstest.NUP(systemstest.NUPPackage{TitleID: titleID})))
	return path
}

func (f formatFixture) nsp(name string) string {
	f.t.Helper()
	path := filepath.Join(f.roms, name)
	write(f.t, path, string(systemstest.SwitchGame("0100152000022000")))
	return path
}

func (f formatFixture) run(args ...string) (result, decoded) {
	f.t.Helper()
	r := runEnv(f.t, f.env, nil, append([]string{"--json"}, args...)...)
	return r, decode(f.t, r.stdout)
}

func (f formatFixture) show(game string) gameShowOutput {
	f.t.Helper()
	var g gameShowOutput
	_, d := f.run("games", "show", game)
	if err := json.Unmarshal(d.Data, &g); err != nil {
		f.t.Fatalf("games show: %v (%+v)", err, d)
	}
	return g
}

// listed are the problems games list --long gives of the only game in the folder.
func (f formatFixture) listed() []*errs.Error {
	f.t.Helper()
	r := runEnv(f.t, f.env, nil, "--json", "games", "list", "--long", f.roms)
	items, d := streamed(f.t, r.stdout)
	if !d.OK || len(items) != 1 {
		f.t.Fatalf("games list: %s", r.stdout)
	}
	var problems []*errs.Error
	if err := json.Unmarshal(items[0]["problems"], &problems); err != nil {
		f.t.Fatal(err)
	}
	return problems
}

func codesOf(problems []*errs.Error) []errs.Code {
	out := make([]errs.Code, len(problems))
	for i, p := range problems {
		out[i] = p.Code
	}
	return out
}

const (
	wonderID  = 0x010015100B514000 // a Switch game
	bananzaID = 0x04000000000A0000 // a Switch 2 game
)

func TestANUPFileGoesToBananaNativeOnBothConsoles(t *testing.T) {
	f := newFormatFixture(t, platform.ARM64)
	for system, game := range map[systems.ID]string{
		systems.SwitchID:  f.nup("Super Mario Bros. Wonder [010015100B514000][v0].nup", wonderID),
		systems.Switch2ID: f.nup("Donkey Kong Bananza [04000000000A0000][v0].nup", bananzaID),
	} {
		g := f.show(game)
		if g.System != system || g.Emulator != "banana-native" || g.EmulatorChoice != choices.SourceDefault {
			t.Errorf("%s: show says %s, %s (%s)", system, g.System, g.Emulator, g.EmulatorChoice)
		}
	}
}

// The file's content decides, not its name: a NUP file named as a package is no game for Eden, nor a package named
// as a NUP file one for Banana Native.
func TestTheEmulatorFollowsTheContentNotTheName(t *testing.T) {
	f := newFormatFixture(t, platform.ARM64)
	if g := f.show(f.nup("x.nsp", wonderID)); g.Emulator != "banana-native" || g.Identity != "switch:010015100B514000" {
		t.Errorf("a NUP file named x.nsp: %s runs %q", g.Emulator, g.Identity)
	}
	if g := f.show(f.nsp("x.nup")); g.Emulator != "eden" || g.Identity != "switch:0100152000022000" {
		t.Errorf("a package named x.nup: %s runs %q", g.Emulator, g.Identity)
	}
}

// A game's updates and DLC are its extras whatever runs it: they take room on disk, and go with the game when asked,
// even where its emulator reads none (Banana Native reads the NUP file alone).
func TestAGamesExtrasDoNotDependOnItsEmulator(t *testing.T) {
	f := newFormatFixture(t, platform.ARM64)
	updates := t.TempDir()
	if r, _ := f.run("config", "set", "--emulator", "eden", "updates.dir", updates); r.code != ExitOK {
		t.Fatalf("config set updates.dir: %+v", r)
	}
	extra := func(dir, titleID string) string {
		path := filepath.Join(dir, "Extra ["+titleID+"][v65536].nsp")
		write(t, path, string(systemstest.SwitchGame(titleID)))
		return path
	}
	nup := f.nup("Super Mario Bros. Wonder [010015100B514000][v0].nup", wonderID)
	nsp := f.nsp("Mario Kart 8 Deluxe (Europe).nsp")
	kart := []string{extra(f.roms, "0100152000022800")}
	wonder := []string{extra(f.roms, "010015100B514800"), extra(updates, "010015100B515001")}
	if g := f.show(nup); g.Emulator != "banana-native" || !slices.Equal(g.Extras, wonder) {
		t.Errorf("a NUP file, run by %s: extras %v, want %v", g.Emulator, g.Extras, wonder)
	}
	if g := f.show(nsp); g.Emulator != "eden" || !slices.Equal(g.Extras, kart) {
		t.Errorf("a package, run by %s: extras %v, want %v", g.Emulator, g.Extras, kart)
	}
	r, _ := f.run("games", "remove", nup, "--extras")
	if r.code != ExitOK || there(nup) || there(wonder[0]) || there(wonder[1]) || !there(kart[0]) || !there(nsp) {
		t.Errorf("remove --extras: got %s, want the NUP file and its extras gone, the other game's kept", r.stdout)
	}
}

func TestGamesShowReportsAGameNotPrepared(t *testing.T) {
	f := newFormatFixture(t, platform.ARM64)
	g := f.show(f.nup("Wonder.nup", wonderID))
	if got := codesOf(g.Problems); !slices.Equal(got, []errs.Code{errs.CodeEmulatorMissing, errs.CodeGameNotPrepared}) {
		t.Fatalf("got %v, want emulator_missing, game_not_prepared", got)
	}
	if p := g.Problems[1].Params; p["emulator"] != "banana-native" {
		t.Errorf("game_not_prepared params %v, want emulator banana-native", p)
	}
}

// A listing says what stops each game alone; that its emulator is not installed is doctor's to say.
func TestGamesListReportsAGameNotPrepared(t *testing.T) {
	f := newFormatFixture(t, platform.ARM64)
	f.nup("Wonder.nup", wonderID)
	if got := codesOf(f.listed()); !slices.Equal(got, []errs.Code{errs.CodeGameNotPrepared}) {
		t.Errorf("got %v, want game_not_prepared", got)
	}
}

// Nothing is downloaded for a game that would not run.
func TestRunRefusesAGameNotPrepared(t *testing.T) {
	f := newFormatFixture(t, platform.ARM64)
	r, d := f.run("run", f.nup("Wonder.nup", wonderID))
	if r.code != ExitError || d.Error == nil || d.Error.Code != errs.CodeGameNotPrepared {
		t.Errorf("code %d, envelope %+v; want game_not_prepared", r.code, d)
	}
}

// wantFormatUnsupported fails unless p is format_unsupported with exactly params.
func wantFormatUnsupported(t *testing.T, what string, p *errs.Error, params errs.Params) {
	t.Helper()
	if p == nil {
		t.Errorf("%s: no error, want format_unsupported with %v", what, params)
	} else if p.Code != errs.CodeFormatUnsupported || !maps.Equal(p.Params, params) {
		t.Errorf("%s: got %s with %v, want format_unsupported with %v", what, p.Code, p.Params, params)
	}
}

func TestGamesUseRefusesAnEmulatorThatDoesNotReadTheFormat(t *testing.T) {
	f := newFormatFixture(t, platform.ARM64)
	_, d := f.run("games", "use", f.nup("Wonder.nup", wonderID), "eden")
	wantFormatUnsupported(t, "games use", d.Error,
		errs.Params{"emulator": "eden", "system": "switch", "format": "nup", "arch": "aarch64"})
}

// A choice for a whole system that would run only some of its files is refused: Banana Native reads none of the
// packages and cards Eden, the Switch's default, reads.
func TestSystemsUseRefusesAnEmulatorThatDoesNotReadWhatTheDefaultReads(t *testing.T) {
	f := newFormatFixture(t, platform.ARM64)
	_, d := f.run("systems", "use", "switch", "banana-native")
	wantFormatUnsupported(t, "systems use", d.Error,
		errs.Params{"emulator": "banana-native", "system": "switch", "format": "nsp", "arch": "aarch64"})
}

// Another build of the default reads what it reads; the NUP files it does not read stay with Banana Native.
func TestSystemsUseTakesAnEmulatorThatReadsWhatTheDefaultReads(t *testing.T) {
	f := newFormatFixture(t, platform.ARM64)
	if _, d := f.run("systems", "use", "switch", "eden-nightly"); !d.OK {
		t.Fatalf("got %+v", d)
	}
	if g := f.show(f.nup("Wonder.nup", wonderID)); g.Emulator != "banana-native" || g.EmulatorChoice != choices.SourceDefault {
		t.Errorf("a NUP file: show says %s (%s), want banana-native (default)", g.Emulator, g.EmulatorChoice)
	}
}

func TestSystemsUseTakesBananaNativeForTheSwitch2(t *testing.T) {
	f := newFormatFixture(t, platform.ARM64)
	if _, d := f.run("systems", "use", "switch2", "banana-native"); !d.OK {
		t.Errorf("got %+v", d)
	}
}

// systemEmulators are the emulators cmd (doctor, systems list) names for the Switch and the Switch 2.
func (f formatFixture) systemEmulators(cmd ...string) map[systems.ID]string {
	f.t.Helper()
	var out struct {
		Systems []struct {
			System   systems.ID `json:"system"`
			Emulator string     `json:"emulator"`
		} `json:"systems"`
	}
	_, d := f.run(cmd...)
	if err := json.Unmarshal(d.Data, &out); err != nil {
		f.t.Fatalf("%v: %v (%+v)", cmd, err, d)
	}
	got := map[systems.ID]string{}
	for _, s := range out.Systems {
		if s.System == systems.SwitchID || s.System == systems.Switch2ID {
			got[s.System] = s.Emulator
		}
	}
	return got
}

// One emulator per system: the one its games run with when no file says otherwise, and the one a system's choice
// replaces. That the Switch's NUP files go to Banana Native is each file's to say (games show).
var systemEmulatorsOnARM64 = map[systems.ID]string{systems.SwitchID: "eden", systems.Switch2ID: "banana-native"}

func TestSystemsListNamesEachSystemsEmulator(t *testing.T) {
	f := newFormatFixture(t, platform.ARM64)
	if got := f.systemEmulators("systems", "list"); !maps.Equal(got, systemEmulatorsOnARM64) {
		t.Errorf("got %v, want %v", got, systemEmulatorsOnARM64)
	}
}

func TestDoctorNamesEachSystemsEmulator(t *testing.T) {
	f := newFormatFixture(t, platform.ARM64)
	if got := f.systemEmulators("doctor"); !maps.Equal(got, systemEmulatorsOnARM64) {
		t.Errorf("got %v, want %v", got, systemEmulatorsOnARM64)
	}
}

// A NUP game always says its version: 0 for a base never updated.
func TestGamesShowGivesTheVersionANUPFileHolds(t *testing.T) {
	f := newFormatFixture(t, platform.ARM64)
	path := filepath.Join(f.roms, "Bananza.nup")
	write(t, path, string(systemstest.NUP(systemstest.NUPPackage{TitleID: bananzaID},
		systemstest.NUPPackage{TitleID: bananzaID, Version: 458752, Kind: 1})))
	if g := f.show(path); g.Version == nil || *g.Version != 458752 {
		t.Errorf("got version %v, want 458752", g.Version)
	}
}

func TestGamesShowGivesVersionZeroOfANUPBaseAlone(t *testing.T) {
	f := newFormatFixture(t, platform.ARM64)
	if g := f.show(f.nup("Wonder.nup", wonderID)); g.Version == nil || *g.Version != 0 {
		t.Errorf("got version %v, want 0", g.Version)
	}
}

func TestGamesUseTakesAnEmulatorThatReadsTheFormat(t *testing.T) {
	f := newFormatFixture(t, platform.ARM64)
	game := f.nup("Wonder.nup", wonderID)
	if _, d := f.run("games", "use", game, "banana-native"); !d.OK {
		t.Fatalf("got %+v", d)
	}
	if g := f.show(game); g.Emulator != "banana-native" || g.EmulatorChoice != choices.SourceGame {
		t.Errorf("show says %s (%s), want banana-native (game)", g.Emulator, g.EmulatorChoice)
	}
}

// noReader is a game's file in a format no emulator reads on the device: games show, games list --long and run say
// the same of it, format_unsupported with params.
func noReader(t *testing.T, f formatFixture, game string, params errs.Params) {
	t.Helper()
	t.Run("games show", func(t *testing.T) {
		g := f.show(game)
		if len(g.Problems) != 1 || g.Emulator != "" {
			t.Fatalf("emulator %q, problems %+v; want none and one problem", g.Emulator, g.Problems)
		}
		wantFormatUnsupported(t, "games show", g.Problems[0], params)
	})
	t.Run("games list", func(t *testing.T) {
		problems := f.listed()
		if len(problems) != 1 {
			t.Fatalf("problems %+v, want one", problems)
		}
		wantFormatUnsupported(t, "games list", problems[0], params)
	})
	t.Run("run", func(t *testing.T) {
		r, d := f.run("run", game)
		if r.code != ExitError {
			t.Errorf("code %d", r.code)
		}
		wantFormatUnsupported(t, "run", d.Error, params)
	})
}

// Banana Native is built for aarch64 alone: elsewhere a NUP file has no emulator, though its system has.
func TestAFormatNoEmulatorReadsOnTheDeviceIsToldSo(t *testing.T) {
	f := newFormatFixture(t, platform.AMD64)
	noReader(t, f, f.nup("Wonder.nup", wonderID), errs.Params{"system": "switch", "format": "nup", "arch": "x86_64"})
}

// The same of a system with no emulator at all there: the file's format is the game's own problem, whatever doctor
// says of its system.
func TestAFormatNoEmulatorReadsIsToldOfASystemWithoutAnEmulatorToo(t *testing.T) {
	f := newFormatFixture(t, platform.AMD64)
	noReader(t, f, f.nup("Bananza.nup", bananzaID), errs.Params{"system": "switch2", "format": "nup", "arch": "x86_64"})
}

// Forgetting a game's choice leaves it to its system's emulator: where none runs it, that is said, not hidden.
func TestGamesUseDefaultSaysWhenNothingRunsTheGame(t *testing.T) {
	f := newFormatFixture(t, platform.AMD64)
	r, d := f.run("games", "use", f.nup("Wonder.nup", wonderID), "--default")
	if r.code != ExitError {
		t.Errorf("code %d, want an error: %s", r.code, r.stdout)
	}
	wantFormatUnsupported(t, "games use --default", d.Error,
		errs.Params{"system": "switch", "format": "nup", "arch": "x86_64"})
}
