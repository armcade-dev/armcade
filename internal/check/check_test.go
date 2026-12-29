package check

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/emulators/emulatorstest"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

const prodKeys = "header_key = 00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff\n"

type fixture struct {
	store    emulators.Store
	userData string
	bios     string // a folder with Switch keys and firmware
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	root := t.TempDir()
	dirs := paths.Dirs{Config: filepath.Join(root, "config"), Data: filepath.Join(root, "data", "armcade"),
		UserData: filepath.Join(root, "data")}
	bios := filepath.Join(root, "BIOS")
	write(t, filepath.Join(bios, "prod.keys"), prodKeys)
	for i := range 30 {
		write(t, filepath.Join(bios, "firmware", fmt.Sprintf("%02d.nca", i)), "x")
	}
	return fixture{
		store:    emulators.Store{Dirs: dirs, Arch: platform.Current()},
		userData: dirs.UserData,
		bios:     bios,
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

// home is where every build keeps its files in the fixtures: f.userData.
func (f fixture) home(emulators.Build) emulators.Home { return emulators.Home{Data: f.userData} }

// eden is the Eden build the fixtures install.
var eden = emulators.Build{ID: "eden", Name: "Eden", Emulator: emulators.Eden{}}

func (f fixture) installEden(t *testing.T) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.InstallFile(eden, self, "v1"); err != nil {
		t.Fatal(err)
	}
}

// installFiles installs the keys and firmware in f.bios into Eden's folders.
func (f fixture) installFiles(t *testing.T) {
	t.Helper()
	for key, path := range map[string]string{"prod_keys": filepath.Join(f.bios, "prod.keys"),
		"firmware": filepath.Join(f.bios, "firmware")} {
		if err := (emulators.Eden{}).InstallSystemFile(emulators.Home{Data: f.userData}, key, path); err != nil {
			t.Fatal(err)
		}
	}
}

func codes(t *testing.T, f fixture) []errs.Code {
	t.Helper()
	problems, err := New(emulators.NewInstallations(f.store), f.home).Emulator(eden)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]errs.Code, 0, len(problems))
	for _, p := range problems {
		out = append(out, p.Code)
	}
	return out
}

func TestEmulatorProblems(t *testing.T) {
	tests := map[string]struct {
		install, files bool
		want           []errs.Code
	}{
		"nothing done":           {false, false, []errs.Code{errs.CodeEmulatorMissing, errs.CodeSystemFilesMissing}},
		"installed, no files":    {true, false, []errs.Code{errs.CodeSystemFilesMissing}},
		"files, not installed":   {false, true, []errs.Code{errs.CodeEmulatorMissing}},
		"installed, files there": {true, true, []errs.Code{}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			if tt.install {
				f.installEden(t)
			}
			if tt.files {
				f.installFiles(t)
			}
			if got := codes(t, f); !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

// Each build reads its system files from its own Home: a Flatpak's are not armcade's.
func TestSystemFilesAreReadFromTheBuildsHome(t *testing.T) {
	f := newFixture(t)
	f.installFiles(t)
	flatpak := emulators.Build{ID: "eden-flatpak", Name: "Eden", Emulator: emulators.Eden{}}
	other := emulators.Home{Data: t.TempDir()}
	c := New(emulators.NewInstallations(f.store), func(b emulators.Build) emulators.Home {
		if b.ID == flatpak.ID {
			return other
		}
		return f.home(b)
	})
	if got, err := c.SystemFiles(eden); err != nil || got["prod_keys"] == "" {
		t.Errorf("armcade's build: %v, %v; want its keys", got, err)
	}
	if got, err := c.SystemFiles(flatpak); err != nil || len(got) != 0 {
		t.Errorf("a build of another Home: %v, %v; want none", got, err)
	}
}

func TestGameOnlyReportsAnEncryptedN3DSDump(t *testing.T) {
	dir := t.TempDir()
	encrypted := filepath.Join(dir, "Encrypted.3ds")
	write(t, encrypted, string(systemstest.NCSD(0x0004000000123400, false)))
	decrypted := filepath.Join(dir, "Decrypted.3ds")
	write(t, decrypted, string(systemstest.NCSD(0x0004000000123400, true)))
	f := newFixture(t)
	only := func(path string) []*errs.Error {
		t.Helper()
		got, err := New(emulators.NewInstallations(f.store), f.home).
			GameOnly(t.Context(), emulators.Build{}, systems.File{Path: path, System: systems.N3DSID})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	got := only(encrypted)
	if len(got) != 1 || got[0].Code != errs.CodeGameEncrypted || got[0].Params["path"] != encrypted {
		t.Errorf("encrypted dump: problems %+v, want one game_encrypted for %s", got, encrypted)
	}
	if got := only(decrypted); got == nil || len(got) != 0 {
		t.Errorf("decrypted dump: problems %#v, want an empty list", got)
	}
}

// banana is a Banana Native build, which needs each game prepared; wonder a game for it, never prepared.
var (
	banana = emulators.Build{ID: "banana-native-test", Name: "Banana Native", Emulator: emulators.BananaNative{}}
	wonder = systems.File{Path: "/roms/Wonder.nup", System: systems.SwitchID, Kind: systems.KindGame,
		Format: systems.FormatNUP, Identity: "switch:010015100B514000"}
)

// gameProblems are the problems Game finds, with the home of the fixture's user.
func gameProblems(t *testing.T, f fixture, b emulators.Build, game systems.File) []*errs.Error {
	t.Helper()
	home := func(emulators.Build) emulators.Home { return emulators.Home{Data: f.userData, User: f.userData} }
	got, err := New(emulators.NewInstallations(f.store), home).Game(t.Context(), b, "", game)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func codesOf(problems []*errs.Error) []errs.Code {
	out := make([]errs.Code, len(problems))
	for i, p := range problems {
		out[i] = p.Code
	}
	return out
}

// What the adapter needs of the game comes after the build's own problems, under the build's ID: the one the user
// picks, not the adapter's.
func TestGameAddsWhatTheAdapterNeedsOfTheGame(t *testing.T) {
	got := gameProblems(t, newFixture(t), banana, wonder)
	if !slices.Equal(codesOf(got), []errs.Code{errs.CodeEmulatorMissing, errs.CodeGameNotPrepared}) {
		t.Fatalf("got %v, want emulator_missing, game_not_prepared", codesOf(got))
	}
	if got[1].Params["emulator"] != banana.ID {
		t.Errorf("game_not_prepared for emulator %v, want %s", got[1].Params["emulator"], banana.ID)
	}
}

// Whether the build has the game's host is asked of the installed build.
func TestGameAsksTheInstalledBuildForTheGame(t *testing.T) {
	f := newFixture(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.InstallFile(banana, self, "r1"); err != nil {
		t.Fatal(err)
	}
	got := codesOf(gameProblems(t, f, banana, wonder))
	if !slices.Equal(got, []errs.Code{errs.CodeGameNotPrepared, errs.CodeGameUnsupported}) {
		t.Errorf("got %v, want game_not_prepared, game_unsupported", got)
	}
}

func TestGameReportsAFormatTheBuildDoesNotRead(t *testing.T) {
	f := newFixture(t)
	f.installEden(t)
	f.installFiles(t)
	got := gameProblems(t, f, eden, wonder)
	want := errs.Params{"emulator": eden.ID, "system": systems.SwitchID, "format": systems.FormatNUP,
		"arch": platform.Current()}
	if len(got) != 1 || got[0].Code != errs.CodeFormatUnsupported || !maps.Equal(got[0].Params, want) {
		t.Errorf("got %+v, want format_unsupported with %v", got, want)
	}
}

// An adapter is not asked about a game it does not read: the format is all there is to say.
func TestGameOnlyOfAFormatTheBuildDoesNotReadIsTheFormatAlone(t *testing.T) {
	f := newFixture(t)
	nsp := systems.File{Path: "/roms/Celeste.nsp", System: systems.SwitchID, Format: systems.FormatNSP}
	got, err := New(emulators.NewInstallations(f.store), f.home).GameOnly(t.Context(), banana, nsp)
	if err != nil || !slices.Equal(codesOf(got), []errs.Code{errs.CodeFormatUnsupported}) {
		t.Errorf("got %v, %v; want format_unsupported alone", codesOf(got), err)
	}
}

func TestGameOfAReadyBuildIsAnEmptyList(t *testing.T) {
	f := newFixture(t)
	f.installEden(t)
	f.installFiles(t)
	nsp := systems.File{Path: "/roms/Celeste.nsp", System: systems.SwitchID, Format: systems.FormatNSP}
	if got := gameProblems(t, f, eden, nsp); got == nil || len(got) != 0 {
		t.Errorf("got %#v, want an empty list", got)
	}
}

func TestNoRunnerOfAFileWithAFormatIsItsFormat(t *testing.T) {
	got := NoRunner(wonder, platform.AMD64)
	want := errs.Params{"system": systems.SwitchID, "format": systems.FormatNUP, "arch": platform.AMD64}
	if got.Code != errs.CodeFormatUnsupported || !maps.Equal(got.Params, want) {
		t.Errorf("got %+v, want format_unsupported with %v", got, want)
	}
}

func TestNoRunnerOfASystemThatGivesNoFormatIsItsSystem(t *testing.T) {
	got := NoRunner(systems.File{Path: "/roms/GT4.iso", System: systems.PS2ID}, platform.AMD64)
	want := errs.Params{"system": systems.PS2ID, "arch": platform.AMD64}
	if got.Code != errs.CodeEmulatorUnsupported || !maps.Equal(got.Params, want) {
		t.Errorf("got %+v, want emulator_unsupported with %v", got, want)
	}
}

// A format no emulator reads is the game's own problem: a listing says it of each game.
func TestUnrunnableOnlyKeepsAFormatNoEmulatorReads(t *testing.T) {
	c := New(emulators.NewInstallations(newFixture(t).store), nil)
	if got := codesOf(c.UnrunnableOnly(wonder)); !slices.Equal(got, []errs.Code{errs.CodeFormatUnsupported}) {
		t.Errorf("got %v, want format_unsupported", got)
	}
}

// A system without any emulator is doctor's to say, once.
func TestUnrunnableOnlyLeavesOutASystemWithoutAnEmulator(t *testing.T) {
	c := New(emulators.NewInstallations(newFixture(t).store), nil)
	if got := c.UnrunnableOnly(systems.File{Path: "/roms/GT4.iso", System: systems.PS2ID}); got == nil || len(got) != 0 {
		t.Errorf("got %#v, want an empty list", got)
	}
}

func TestCoreProblems(t *testing.T) {
	f := newFixture(t)
	home := emulators.Home{Config: filepath.Join(f.userData, "config"), Data: f.userData}
	retroarch := emulators.Build{ID: "retroarch", Name: "RetroArch", Emulator: emulators.RetroArch{}}
	core := func() []errs.Code {
		t.Helper()
		problems, err := New(emulators.NewInstallations(f.store), func(emulators.Build) emulators.Home { return home }).
			Core(retroarch, "swanstation", systems.PSXID)
		if err != nil {
			t.Fatal(err)
		}
		out := make([]errs.Code, 0, len(problems))
		for _, p := range problems {
			out = append(out, p.Code)
		}
		return out
	}
	if got := core(); !slices.Equal(got, []errs.Code{errs.CodeCoreMissing, errs.CodeSystemFilesMissing}) {
		t.Errorf("nothing done: %v", got)
	}
	zip := systemstest.Zip(map[string]string{emulators.CoreFile("swanstation"): string(emulatorstest.ELF(f.store.Arch))})
	cores := emulators.CoresOf(emulators.RetroArch{}, home, f.store.Arch)
	if _, err := cores.Install("swanstation", bytes.NewReader(zip), "2026-12-04"); err != nil {
		t.Fatal(err)
	}
	bios := filepath.Join(f.bios, "scph5501.bin")
	write(t, bios, string(make([]byte, 512<<10)))
	if err := (emulators.RetroArch{}).InstallSystemFile(home, "psx_bios", bios); err != nil {
		t.Fatal(err)
	}
	if got := core(); len(got) != 0 {
		t.Errorf("core and BIOS installed: %v", got)
	}
}

// Every problem names the build the problem is about, also where its emulator param is the adapter, which other builds share.
func TestPickProblemsNameTheirBuild(t *testing.T) {
	f := newFixture(t)
	c := New(emulators.NewInstallations(f.store), f.home)
	for _, tt := range []struct {
		build  emulators.Build
		core   string
		system systems.ID
		want   []errs.Params // but keys, one_of
	}{
		{emulators.Build{ID: "eden-nightly", Name: "Eden nightly", Emulator: emulators.Eden{}}, "", systems.SwitchID, []errs.Params{
			{"emulator": "eden-nightly", "build": "eden-nightly"},
			{"emulator": "eden", "build": "eden-nightly"},
		}},
		{emulators.Build{ID: "retroarch-system", Name: "RetroArch", Emulator: emulators.RetroArch{}}, "swanstation", systems.PSXID, []errs.Params{
			{"emulator": "retroarch-system", "build": "retroarch-system"},
			{"emulator": "retroarch", "build": "retroarch-system", "core": "swanstation"},
			{"emulator": "retroarch", "build": "retroarch-system", "core": "swanstation"},
		}},
	} {
		problems, err := c.Pick(tt.build, tt.core, tt.system)
		if err != nil {
			t.Fatal(err)
		}
		got := make([]errs.Params, len(problems))
		for i, p := range problems {
			got[i] = maps.Clone(p.Params)
			delete(got[i], "keys")
		}
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: got %v (%v), want %v", tt.build.ID, got, codesOf(problems), tt.want)
		}
	}
}

// A core running several systems needs a file for the one at hand alone.
func TestProblemsAreOfTheSystemAtHand(t *testing.T) {
	f := newFixture(t)
	c := New(emulators.NewInstallations(f.store), f.home)
	retroarch := emulators.Build{ID: "retroarch", Name: "RetroArch", Emulator: emulators.RetroArch{}}
	for system, want := range map[systems.ID][]errs.Code{
		systems.MegaDriveID: {errs.CodeEmulatorMissing, errs.CodeCoreMissing},
		systems.SegaCDID:    {errs.CodeEmulatorMissing, errs.CodeCoreMissing, errs.CodeSystemFilesMissing},
	} {
		pick, err := c.Pick(retroarch, "genesis_plus_gx", system)
		if err != nil || !slices.Equal(codesOf(pick), want) {
			t.Errorf("%s: got %v, %v; want %v", system, codesOf(pick), err, want)
		}
		game, err := c.Game(t.Context(), retroarch, "genesis_plus_gx", systems.File{Path: "/roms/Sonic", System: system})
		if err != nil || !slices.Equal(codesOf(game), want) {
			t.Errorf("a %s game: got %v, %v; want %v", system, codesOf(game), err, want)
		}
	}
}
