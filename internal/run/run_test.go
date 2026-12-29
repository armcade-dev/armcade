package run

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/choices"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/emulators/emulatorstest"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

var now = time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)

type execCall struct {
	argv0      string
	argv, envv []string
}

type fixture struct {
	runner Runner
	chosen choices.Store
	calls  *[]execCall
	game   string
}

// eden is the one emulator of the fixtures, built for this machine and Switch's default.
var eden = emulators.Build{ID: "eden", Name: "Eden", Emulator: emulators.Eden{}, Entry: catalog.Entry{
	Adapter: "eden", Install: catalog.Install{Type: catalog.InstallTypeAppImage, Origins: []catalog.Origin{{
		Type: "forgejo", Files: map[platform.Arch]*regexp.Regexp{platform.Current(): regexp.MustCompile("x")}}}},
}}

// newFixture returns a runner over temp dirs with a Switch game on disk; installEden also installs Eden.
func newFixture(t *testing.T, installEden bool, execErr error) fixture {
	t.Helper()
	root := t.TempDir()
	dirs := paths.Dirs{Config: filepath.Join(root, "config"), Data: filepath.Join(root, "data")}
	clock := func() time.Time { return now }
	store := emulators.Store{Dirs: dirs, Arch: platform.Current()}
	if installEden {
		self, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.InstallFile(eden, self, "v1"); err != nil {
			t.Fatal(err)
		}
	}
	game := filepath.Join(root, "ROMs", "Luigi's Mansion 3 (Europe).nsp")
	write(t, game, systemstest.SwitchGame("0100DCA0064A6000"))

	builds := emulators.NewBuilds(catalog.Catalog{
		Emulators: map[string]catalog.Entry{"eden": eden.Entry},
		Defaults:  map[string]map[platform.Arch]string{"switch": {platform.Current(): "eden"}},
	}, emulators.Finder{})
	chosen := choices.Store{Games: dirs.Games(), Systems: dirs.Systems(), Builds: builds, Arch: store.Arch,
		Installed: map[string]bool{"eden": installEden}}
	calls := &[]execCall{}
	return fixture{
		chosen: chosen,
		runner: Runner{
			Systems: systems.All(), Pick: chosen.Pick, PickSystem: chosen.SystemPick,
			Check: noProblems, CheckGame: noGameProblems, Emulators: emulators.NewInstallations(store), Arch: store.Arch,
			Now: clock, Logs: dirs.Logs(), HomeOf: func(emulators.Build) emulators.Home { return emulators.Home{} },
			Environ: []string{"HOME=/home/armada", "LD_PRELOAD=/steam/overlay.so", "LD_LIBRARY_PATH=/steam/rt",
				"VK_LOADER_DRIVERS_DISABLE=old"},
			Exec: func(argv0 string, argv, envv []string) error {
				*calls = append(*calls, execCall{argv0, argv, envv})
				return execErr
			},
		},
		calls: calls,
		game:  game,
	}
}

func noProblems(emulators.Build, string, systems.ID) ([]*errs.Error, error) { return nil, nil }

func noGameProblems(emulators.Build, string, systems.File) ([]*errs.Error, error) { return nil, nil }

// problemsOf returns a Runner.CheckGame that finds problems for every game.
func problemsOf(problems ...*errs.Error) func(emulators.Build, string, systems.File) ([]*errs.Error, error) {
	return func(emulators.Build, string, systems.File) ([]*errs.Error, error) { return problems, nil }
}

func write(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRunExecsEdenWithACleanEnvironment(t *testing.T) {
	f := newFixture(t, true, nil)
	var prepared []string
	f.runner.Prepare = func(b emulators.Build) error {
		if len(*f.calls) > 0 {
			t.Error("prepared after exec")
		}
		prepared = append(prepared, b.ID)
		return nil
	}
	if err := f.runner.Run(f.game); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(prepared, []string{"eden"}) {
		t.Errorf("prepared %v, want eden before exec", prepared)
	}
	if len(*f.calls) != 1 {
		t.Fatalf("exec called %d times", len(*f.calls))
	}
	call := (*f.calls)[0]
	exe := f.runner.Emulators.Store.Executable("eden", "v1")
	if call.argv0 != exe || !slices.Equal(call.argv, []string{exe, "-f", "-g", f.game}) {
		t.Errorf("argv0 %q, argv %q", call.argv0, call.argv)
	}
	wantEnv := []string{"HOME=/home/armada", "VK_LOADER_DRIVERS_DISABLE=*lvp*", "DISABLE_AUTO_UPDATES=1"}
	if !slices.Equal(call.envv, wantEnv) {
		t.Errorf("env %q, want %q", call.envv, wantEnv)
	}

	last, found, err := f.runner.Last()
	if err != nil || !found || last.Status != StatusStarted || last.Emulator != "eden" || last.Path != f.game || !last.At.Equal(now) {
		t.Errorf("last run %+v, found=%v, err=%v", last, found, err)
	}
}

func TestRunFailuresAreRecorded(t *testing.T) {
	tests := []struct {
		name        string
		installEden bool
		execErr     error
		path        func(f fixture) string
		code        errs.Code
	}{
		{"missing file", true, nil, func(f fixture) string { return filepath.Join(filepath.Dir(f.game), "gone.nsp") },
			errs.CodeGameMissing},
		{"emulator not installed", false, nil, func(f fixture) string { return f.game }, errs.CodeEmulatorMissing},
		{"missing file, unknown extension", true, nil, func(f fixture) string { return f.game + ".gone" }, errs.CodeGameMissing},
		{"exec fails", true, syscall.ENOEXEC, func(f fixture) string { return f.game }, errs.CodeExecFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t, tt.installEden, tt.execErr)
			err := f.runner.Run(tt.path(f))
			if errs.CodeOf(err) != tt.code {
				t.Fatalf("got %v, want %s", err, tt.code)
			}
			last, found, err := f.runner.Last()
			if err != nil || !found {
				t.Fatalf("last run: found=%v, err=%v", found, err)
			}
			if last.Status != StatusFailed || last.Error == nil || last.Error.Code != tt.code {
				t.Errorf("last run %+v, want failure %s", last, tt.code)
			}
		})
	}
}

func TestRunRefusesUpdatesAndDLC(t *testing.T) {
	f := newFixture(t, true, nil)
	update := filepath.Join(filepath.Dir(f.game), "update.nsp")
	write(t, update, systemstest.SwitchGame("0100DCA0064A6800"))
	if err := f.runner.Run(update); errs.CodeOf(err) != errs.CodeNotAGame || len(*f.calls) != 0 {
		t.Errorf("got %v and %d exec calls", err, len(*f.calls))
	}
}

func TestRunRecordsTheAbsolutePathOfARelativeOne(t *testing.T) {
	f := newFixture(t, true, nil)
	t.Chdir(filepath.Dir(f.game))
	if err := f.runner.Run("missing.nsp"); errs.CodeOf(err) != errs.CodeGameMissing {
		t.Fatalf("got %v", err)
	}
	last, _, _ := f.runner.Last()
	if want := filepath.Join(filepath.Dir(f.game), "missing.nsp"); last.Path != want {
		t.Errorf("recorded %q, want %q", last.Path, want)
	}
}

func TestRunRecordsTheRealPathOfALinkedGame(t *testing.T) {
	f := newFixture(t, true, nil)
	link := filepath.Join(t.TempDir(), "SD")
	if err := os.Symlink(filepath.Dir(f.game), link); err != nil {
		t.Fatal(err)
	}
	_ = f.runner.Run(filepath.Join(link, filepath.Base(f.game)))
	if last, _, _ := f.runner.Last(); last.Path != f.game {
		t.Errorf("recorded %q, want %q", last.Path, f.game)
	}
}

func TestRunStartsEvenIfTheResultCannotBeRecorded(t *testing.T) {
	f := newFixture(t, true, nil)
	f.runner.Logs = "/proc/armcade-cannot-write-here"
	if err := f.runner.Run(f.game); err != nil || len(*f.calls) != 1 {
		t.Errorf("got %v and %d exec calls; want the game started", err, len(*f.calls))
	}
}

func TestExecFailureCarriesTheErrno(t *testing.T) {
	f := newFixture(t, true, syscall.ENOEXEC)
	err := f.runner.Run(f.game)
	if e, ok := errors.AsType[*errs.Error](err); !ok || e.Params["errno"] != int(syscall.ENOEXEC) {
		t.Errorf("got %v, want errno %d", err, int(syscall.ENOEXEC))
	}
}

// fake proves the runner uses the emulator it is given, not a global choice.
var fake = emulators.Build{ID: "fake", Name: "Fake", Emulator: emulators.Eden{}}

func TestRunUsesTheInjectedEmulator(t *testing.T) {
	f := newFixture(t, false, nil)
	self, _ := os.Executable()
	if _, err := f.runner.Emulators.Store.InstallFile(fake, self, "v1"); err != nil {
		t.Fatal(err)
	}
	f.runner.Pick = func(systems.File) (choices.Pick, bool, error) {
		return choices.Pick{Build: fake}, true, nil
	}
	if err := f.runner.Run(f.game); err != nil {
		t.Fatal(err)
	}
	if last, _, _ := f.runner.Last(); last.Emulator != "fake" {
		t.Errorf("ran with %q, want fake", last.Emulator)
	}
}

func TestRunStopsAtTheFirstProblem(t *testing.T) {
	f := newFixture(t, true, nil)
	missing := errs.New(errs.CodeSystemFilesMissing, errs.Params{"emulator": "eden"}, "Eden needs system files")
	f.runner.CheckGame = problemsOf(missing)
	if err := f.runner.Run(f.game); errs.CodeOf(err) != errs.CodeSystemFilesMissing || len(*f.calls) != 0 {
		t.Errorf("got %v and %d exec calls; want %s and no exec", err, len(*f.calls), errs.CodeSystemFilesMissing)
	}
}

func TestRunInstallsAMissingEmulator(t *testing.T) {
	f := newFixture(t, false, nil)
	missing := errs.New(errs.CodeEmulatorMissing, errs.Params{"emulator": "eden"}, "Eden is not installed")
	f.runner.CheckGame = func(b emulators.Build, _ string, _ systems.File) ([]*errs.Error, error) {
		if _, err := f.runner.Emulators.CurrentExecutable(b); err != nil {
			return []*errs.Error{missing}, nil
		}
		return nil, nil
	}
	f.runner.Install = func(b emulators.Build) error {
		self, _ := os.Executable()
		_, err := f.runner.Emulators.Store.InstallFile(b, self, "v1")
		return err
	}
	if err := f.runner.Run(f.game); err != nil || len(*f.calls) != 1 {
		t.Errorf("got %v and %d exec calls; want the game started", err, len(*f.calls))
	}
}

// What only the installed build tells of a game (whether it runs it) is asked once the run installed it.
func TestRunChecksTheGameAgainOnceItsEmulatorIsInstalled(t *testing.T) {
	f := newFixture(t, false, nil)
	missing := errs.New(errs.CodeEmulatorMissing, errs.Params{"emulator": "eden"}, "Eden is not installed")
	unsupported := errs.New(errs.CodeGameUnsupported, errs.Params{"emulator": "eden"}, "this Eden runs no such game")
	installs := 0
	f.runner.Install = func(b emulators.Build) error {
		installs++
		self, _ := os.Executable()
		_, err := f.runner.Emulators.Store.InstallFile(b, self, "v1")
		return err
	}
	f.runner.CheckGame = func(emulators.Build, string, systems.File) ([]*errs.Error, error) {
		if installs == 0 {
			return []*errs.Error{missing}, nil
		}
		return []*errs.Error{unsupported}, nil
	}
	if err := f.runner.Run(f.game); errs.CodeOf(err) != errs.CodeGameUnsupported || installs != 1 || len(*f.calls) != 0 {
		t.Errorf("got %v after %d installs and %d exec calls; want %s after one and no exec", err, installs,
			len(*f.calls), errs.CodeGameUnsupported)
	}
}

// noPick is a Runner.Pick that finds no emulator for any game.
func noPick(systems.File) (choices.Pick, bool, error) { return choices.Pick{}, false, nil }

// A game in a format no emulator reads on the device is told so.
func TestRunReportsAFormatNoEmulatorReads(t *testing.T) {
	f := newFixture(t, true, nil)
	f.runner.Pick = noPick
	if err := f.runner.Run(f.game); errs.CodeOf(err) != errs.CodeFormatUnsupported || len(*f.calls) != 0 {
		t.Errorf("got %v and %d exec calls; want %s and no exec", err, len(*f.calls), errs.CodeFormatUnsupported)
	}
}

// A game of a system that gives no format, which no emulator runs on the device, is told so.
func TestRunReportsASystemNoEmulatorRuns(t *testing.T) {
	f := newFixture(t, true, nil)
	f.runner.Pick = noPick
	game := filepath.Join(filepath.Dir(f.game), "Melee.iso")
	write(t, game, systemstest.Disc("GALE01", false))
	if err := f.runner.Run(game); errs.CodeOf(err) != errs.CodeEmulatorUnsupported || len(*f.calls) != 0 {
		t.Errorf("got %v and %d exec calls; want %s and no exec", err, len(*f.calls), errs.CodeEmulatorUnsupported)
	}
}

func TestRunInstallsNothingForAGameThatCannotRun(t *testing.T) {
	f := newFixture(t, false, nil)
	f.runner.CheckGame = problemsOf(
		errs.New(errs.CodeEmulatorMissing, errs.Params{"emulator": "eden"}, "Eden is not installed"),
		errs.New(errs.CodeSystemFilesMissing, errs.Params{"emulator": "eden"}, "Eden needs system files"))
	installs := 0
	f.runner.Install = func(emulators.Build) error { installs++; return nil }
	if err := f.runner.Run(f.game); errs.CodeOf(err) != errs.CodeSystemFilesMissing || installs != 0 {
		t.Errorf("got %v after %d installs; want %s and none", err, installs, errs.CodeSystemFilesMissing)
	}
}
func TestRunInstallsNoCoreForAGameItsFilesStop(t *testing.T) {
	f := newFixture(t, false, nil)
	f.runner.CheckGame = problemsOf(
		errs.New(errs.CodeCoreMissing, errs.Params{"emulator": "eden", "core": "c"}, "core c is not installed"),
		errs.New(errs.CodeSystemFilesMissing, errs.Params{"emulator": "eden", "core": "c"}, "core c needs files"))
	installs := 0
	f.runner.InstallCore = func(emulators.Build, string) error { installs++; return nil }
	if err := f.runner.Run(f.game); errs.CodeOf(err) != errs.CodeSystemFilesMissing || installs != 0 {
		t.Errorf("got %v after %d installs; want %s and none", err, installs, errs.CodeSystemFilesMissing)
	}
}

func TestRunBIOSBootsItWithTheSystemsEmulator(t *testing.T) {
	f := newFixture(t, false, nil)
	armsx2 := emulators.Build{ID: "armsx2", Name: "ARMSX2", Emulator: emulators.ARMSX2{}, Entry: eden.Entry}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.runner.Emulators.Store.InstallFile(armsx2, self, "2.9.7"); err != nil {
		t.Fatal(err)
	}
	f.runner.PickSystem = func(system systems.ID) (choices.Pick, bool, error) {
		return choices.Pick{Build: armsx2}, system == systems.PS2ID, nil
	}
	var checked []systems.ID
	f.runner.Check = func(_ emulators.Build, _ string, system systems.ID) ([]*errs.Error, error) {
		checked = append(checked, system)
		return nil, nil
	}
	if err := f.runner.RunBIOS(systems.PS2ID); err != nil {
		t.Fatal(err)
	}
	if len(checked) == 0 || slices.ContainsFunc(checked, func(s systems.ID) bool { return s != systems.PS2ID }) {
		t.Errorf("checked what stops %v, want ps2", checked)
	}
	exe := f.runner.Emulators.Store.Executable("armsx2", "2.9.7")
	want := []string{exe, "-nogui", "-batch", "-fullscreen", "-bios"}
	if len(*f.calls) != 1 || !slices.Equal((*f.calls)[0].argv, want) {
		t.Fatalf("exec %+v, want %q", *f.calls, want)
	}
	if last, _, _ := f.runner.Last(); last.Path != "bios:ps2" || last.Status != StatusStarted {
		t.Errorf("last run %+v", last)
	}
}

func TestRunBIOSRefusesAnEmulatorThatCannotBootOne(t *testing.T) {
	f := newFixture(t, true, nil)
	err := f.runner.RunBIOS(systems.SwitchID)
	if errs.CodeOf(err) != errs.CodeEmulatorUnsupported || len(*f.calls) != 0 {
		t.Fatalf("got %v and %d execs, want emulator_unsupported", err, len(*f.calls))
	}
	if last, _, _ := f.runner.Last(); last.Path != "bios:switch" || last.Status != StatusFailed {
		t.Errorf("last run %+v", last)
	}
}

// An emulator opens on its own interface: no game, none of a game's flags, and nothing a game needs in the way.
func TestRunEmulatorOpensItsInterfaceWhateverAGameLacks(t *testing.T) {
	f := newFixture(t, true, nil)
	missing := errs.New(errs.CodeSystemFilesMissing, errs.Params{"emulator": "eden"}, "Eden needs system files")
	f.runner.Check = func(emulators.Build, string, systems.ID) ([]*errs.Error, error) {
		return []*errs.Error{missing}, nil
	}
	f.runner.CheckGame = problemsOf(missing)
	var prepared []string
	f.runner.Prepare = func(b emulators.Build) error { prepared = append(prepared, b.ID); return nil }

	if err := f.runner.RunEmulator(eden); err != nil {
		t.Fatal(err)
	}
	exe := f.runner.Emulators.Store.Executable("eden", "v1")
	if len(*f.calls) != 1 || !slices.Equal((*f.calls)[0].argv, []string{exe}) {
		t.Fatalf("exec %+v, want %s alone", *f.calls, exe)
	}
	wantEnv := []string{"HOME=/home/armada", "VK_LOADER_DRIVERS_DISABLE=*lvp*", "DISABLE_AUTO_UPDATES=1"}
	if got := (*f.calls)[0].envv; !slices.Equal(got, wantEnv) {
		t.Errorf("env %q, want %q", got, wantEnv)
	}
	if !slices.Equal(prepared, []string{"eden"}) {
		t.Errorf("prepared %v, want eden", prepared)
	}
	if last, _, _ := f.runner.Last(); last.Path != "emulator:eden" || last.Emulator != "eden" || last.Status != StatusStarted {
		t.Errorf("last run %+v", last)
	}
}

func TestRunEmulatorScalesItsInterfaceForTheScreen(t *testing.T) {
	f := newFixture(t, true, nil)
	f.runner.UIScale = 1.5
	if err := f.runner.RunEmulator(eden); err != nil {
		t.Fatal(err)
	}
	if len(*f.calls) != 1 || !slices.Contains((*f.calls)[0].envv, "QT_SCALE_FACTOR=1.5") {
		t.Errorf("exec %+v, want QT_SCALE_FACTOR=1.5 in its environment", *f.calls)
	}
}

// The library's folders go into the game list of the emulator opened, those that exist: a system with no games yet
// has none.
func TestRunEmulatorListsTheLibrarysFolders(t *testing.T) {
	f := newFixture(t, true, nil)
	home := emulators.Home{Config: t.TempDir()}
	f.runner.HomeOf = func(emulators.Build) emulators.Home { return home }
	games := filepath.Dir(f.game)
	f.runner.GameDirs = []string{games, filepath.Join(games, "missing")}
	if err := f.runner.RunEmulator(eden); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(home.Config, "eden", "qt-config.ini"))
	if got := string(data); !strings.Contains(got, `="`+games+`"`) || strings.Contains(got, "missing") {
		t.Errorf("qt-config.ini:\n%s\nwant %s listed alone", got, games)
	}
	if len(*f.calls) != 1 {
		t.Errorf("%d execs, want Eden opened", len(*f.calls))
	}
}

// The game list is an extra: a config that cannot be written does not keep the emulator from opening.
func TestRunEmulatorOpensWhenItsGameListCannotBeWritten(t *testing.T) {
	f := newFixture(t, true, nil)
	file := filepath.Join(t.TempDir(), "not-a-folder")
	write(t, file, nil)
	f.runner.HomeOf = func(emulators.Build) emulators.Home { return emulators.Home{Config: file} }
	f.runner.GameDirs = []string{filepath.Dir(f.game)}
	if err := f.runner.RunEmulator(eden); err != nil || len(*f.calls) != 1 {
		t.Errorf("got %v and %d execs, want Eden opened", err, len(*f.calls))
	}
}

func TestRunEmulatorInstallsAMissingOne(t *testing.T) {
	f := newFixture(t, false, nil)
	f.runner.Install = func(b emulators.Build) error {
		self, _ := os.Executable()
		_, err := f.runner.Emulators.Store.InstallFile(b, self, "v1")
		return err
	}
	if err := f.runner.RunEmulator(eden); err != nil || len(*f.calls) != 1 {
		t.Errorf("got %v and %d exec calls; want Eden installed and opened", err, len(*f.calls))
	}
}

func TestRunEmulatorRecordsWhyItDidNotOpen(t *testing.T) {
	f := newFixture(t, false, nil)
	err := f.runner.RunEmulator(eden)
	if errs.CodeOf(err) != errs.CodeEmulatorMissing || len(*f.calls) != 0 {
		t.Fatalf("got %v and %d execs, want emulator_missing", err, len(*f.calls))
	}
	if last, _, _ := f.runner.Last(); last.Path != "emulator:eden" || last.Status != StatusFailed {
		t.Errorf("last run %+v", last)
	}
}

// An emulator with no interface a controller drives is not opened, nor installed for it; the refusal is recorded.
func TestRunEmulatorRefusesOneAControllerCannotDrive(t *testing.T) {
	f := newFixture(t, false, nil)
	installs := 0
	f.runner.Install = func(emulators.Build) error { installs++; return nil }
	banana := emulators.Build{ID: "banana-native", Name: "Banana Native", Emulator: emulators.BananaNative{},
		Entry: eden.Entry}
	err := f.runner.RunEmulator(banana)
	if errs.CodeOf(err) != errs.CodeOpenUnsupported || len(*f.calls) != 0 || installs != 0 {
		t.Fatalf("got %v, %d execs and %d installs, want open_unsupported and neither", err, len(*f.calls), installs)
	}
	if last, _, _ := f.runner.Last(); last.Path != "emulator:banana-native" || last.Status != StatusFailed ||
		last.Error == nil || last.Error.Code != errs.CodeOpenUnsupported {
		t.Errorf("last run %+v", last)
	}
}

func TestRunExtractsAVersionInstalledAsAnAppImage(t *testing.T) {
	f := newFixture(t, false, nil)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	self, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(f.runner.Emulators.Store.Dirs.Emulators(), "eden")
	name := "eden-v1-" + string(f.runner.Emulators.Store.Arch)
	write(t, filepath.Join(dir, name+".AppImage"), self) // as an older armcade installed it
	if err := os.Chmod(filepath.Join(dir, name+".AppImage"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(name+".AppImage", filepath.Join(dir, "current-"+string(f.runner.Emulators.Store.Arch))); err != nil {
		t.Fatal(err)
	}
	if err := f.runner.Run(f.game); err != nil || len(*f.calls) != 1 {
		t.Fatalf("got %v and %d exec calls", err, len(*f.calls))
	}
	if want := filepath.Join(dir, name, "AppRun"); (*f.calls)[0].argv0 != want {
		t.Errorf("ran %q, want %q", (*f.calls)[0].argv0, want)
	}
	if _, err := os.Stat(filepath.Join(dir, name+".AppImage")); err == nil {
		t.Error("the AppImage is kept once extracted")
	}
}

func TestRunReportsAMissingEmulatorWithoutInstaller(t *testing.T) {
	f := newFixture(t, false, nil)
	missing := errs.New(errs.CodeEmulatorMissing, errs.Params{"emulator": "eden"}, "Eden is not installed")
	f.runner.CheckGame = problemsOf(missing)
	if err := f.runner.Run(f.game); errs.CodeOf(err) != errs.CodeEmulatorMissing {
		t.Errorf("got %v, want %s", err, errs.CodeEmulatorMissing)
	}
}

var mountedEntry = catalog.Entry{Install: catalog.Install{Type: catalog.InstallTypeAppImage, Run: catalog.RunTypeMounted}}

// A mounted build is not exec'd: armcade stays to see its AppImage unmounted (see supervise).
func TestStartSupervisesAMountedBuild(t *testing.T) {
	var execd, supervised []string
	r := Runner{
		Now: func() time.Time { return now }, Logs: t.TempDir(),
		Exec:      func(argv0 string, _, _ []string) error { execd = append(execd, argv0); return nil },
		Supervise: func(argv0 string, _, _ []string) error { supervised = append(supervised, argv0); return nil },
	}
	mounted := emulators.Build{ID: "duckstation", Entry: mountedEntry}
	for _, b := range []emulators.Build{mounted, eden} {
		if err := r.start(Plan{Build: b, Emulator: b.ID, Args: []string{b.ID}}, "/game"); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(supervised, []string{"duckstation"}) || !slices.Equal(execd, []string{"eden"}) {
		t.Errorf("supervised %v, exec'd %v", supervised, execd)
	}
}

// A system emulator runs from where the system installed it: nothing is installed, extracted or tidied up.
func TestRunStartsASystemEmulatorFromItsPath(t *testing.T) {
	f := newFixture(t, false, nil)
	exe := filepath.Join(t.TempDir(), "dolphin-emu")
	write(t, exe, []byte("#!/bin/sh\n"))
	dolphin := emulators.Build{ID: "dolphin-system", Name: "Dolphin (system)", Emulator: emulators.Dolphin{}, Path: exe,
		Entry: catalog.Entry{Adapter: "dolphin", Install: catalog.Install{Type: catalog.InstallTypeSystem}}}
	game := filepath.Join(t.TempDir(), "Luigi's Mansion (Europe).iso")
	write(t, game, systemstest.Disc("GLMP01", false))
	f.runner.Pick = func(systems.File) (choices.Pick, bool, error) { return choices.Pick{Build: dolphin}, true, nil }
	f.runner.Install = func(emulators.Build) error { t.Error("installed a system emulator"); return nil }

	if err := f.runner.Run(game); err != nil {
		t.Fatal(err)
	}
	if len(*f.calls) != 1 || (*f.calls)[0].argv0 != exe || !slices.Contains((*f.calls)[0].argv, game) {
		t.Fatalf("exec %+v, want %s with the game", *f.calls, exe)
	}
	if last, _, _ := f.runner.Last(); last.Emulator != "dolphin-system" || last.Status != StatusStarted {
		t.Errorf("last run %+v", last)
	}
}

// retroarch is a RetroArch build, built for this machine.
var retroarch = emulators.Build{ID: "retroarch", Name: "RetroArch", Emulator: emulators.RetroArch{}, Entry: catalog.Entry{
	Adapter: "retroarch", Install: catalog.Install{Type: catalog.InstallTypeAppImage, Origins: eden.Entry.Install.Origins},
}}

func TestRunInstallsAndLoadsTheGamesCore(t *testing.T) {
	f := newFixture(t, false, nil)
	nightly := retroarch
	nightly.ID = "retroarch-nightly" // not the adapter's: a problem tells them apart
	store := f.runner.Emulators.Store
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.InstallFile(nightly, self, "v1"); err != nil {
		t.Fatal(err)
	}
	game := filepath.Join(filepath.Dir(f.game), "Crash.iso")
	write(t, game, systemstest.PSXDisc("SCUS_944.26"))
	f.chosen.Builds = emulators.NewBuilds(catalog.Catalog{Emulators: map[string]catalog.Entry{nightly.ID: nightly.Entry},
		Defaults: map[string]map[platform.Arch]string{"psx": {platform.Current(): nightly.ID}}}, emulators.Finder{})
	if err := f.chosen.UseForSystem("psx", choices.Choice{Emulator: nightly.ID, Core: "pcsx_rearmed"}); err != nil {
		t.Fatal(err)
	}
	f.runner.Pick = f.chosen.Pick
	home := emulators.Home{Config: "/cfg", Data: t.TempDir()}
	f.runner.HomeOf = func(b emulators.Build) emulators.Home { // the core is where the build that runs keeps it
		if b.ID == nightly.ID {
			return home
		}
		return emulators.Home{}
	}
	cores := emulators.CoresOf(emulators.RetroArch{}, home, store.Arch)
	var installed []string
	f.runner.InstallCore = func(b emulators.Build, core string) error {
		installed = append(installed, b.ID+"/"+core)
		if _, ok, err := cores.Find(core); err != nil || ok {
			return err
		}
		zip := systemstest.Zip(map[string]string{emulators.CoreFile(core): string(emulatorstest.ELF(store.Arch))})
		_, err := cores.Install(core, bytes.NewReader(zip), "2026-12-04")
		return err
	}
	if err := f.runner.Run(game); err != nil || len(*f.calls) != 1 {
		t.Fatalf("got %v and %d exec calls; want the game started", err, len(*f.calls))
	}
	core, _, err := cores.Path("pcsx_rearmed")
	if err != nil || !slices.Equal(installed, []string{"retroarch-nightly/pcsx_rearmed"}) {
		t.Fatalf("installed %v: %v", installed, err)
	}
	argv := (*f.calls)[0].argv
	if !slices.Equal(argv[len(argv)-3:], []string{"-L", core, game}) || !slices.Contains(argv, "/cfg/retroarch/armcade/base.cfg") {
		t.Errorf("argv %q", argv)
	}

	f.runner.InstallCore = nil
	if err := os.RemoveAll(cores.Dir); err != nil {
		t.Fatal(err)
	}
	missing, ok := errors.AsType[*errs.Error](f.runner.Run(game))
	if want := (errs.Params{"emulator": "retroarch", "build": "retroarch-nightly", "core": "pcsx_rearmed"}); !ok ||
		missing.Code != errs.CodeCoreMissing || !maps.Equal(missing.Params, want) {
		t.Errorf("without an installer: got %+v, want core_missing with %v", missing, want)
	}
}

// A folder game starts from the file it was recognised by, as named on disk: Xenia opens an Xbox 360 disc's files
// by their default.xex, whatever its case.
func TestRunGivesTheEmulatorAFolderGamesMarker(t *testing.T) {
	f := newFixture(t, false, nil)
	xenia := emulators.Build{ID: "xenia-edge", Name: "Xenia Edge", Emulator: emulators.XeniaEdge{}, Entry: catalog.Entry{
		Adapter: "xenia-edge", Install: eden.Entry.Install}}
	if _, err := f.runner.Emulators.Store.InstallFile(xenia, os.Args[0], "v1"); err != nil {
		t.Fatal(err)
	}
	builds := emulators.NewBuilds(catalog.Catalog{
		Emulators: map[string]catalog.Entry{"xenia-edge": xenia.Entry},
		Defaults:  map[string]map[platform.Arch]string{"xbox360": {platform.Current(): "xenia-edge"}},
	}, emulators.Finder{})
	f.chosen.Builds = builds
	f.runner.Pick = f.chosen.Pick
	f.runner.PickSystem = f.chosen.SystemPick
	dir := filepath.Join(t.TempDir(), "Halo 3")
	xex := filepath.Join(dir, "DEFAULT.XEX")
	write(t, xex, systemstest.XEX(0x4D5307E6))
	if err := f.runner.Run(dir); err != nil {
		t.Fatal(err)
	}
	if len(*f.calls) != 1 || !slices.Contains((*f.calls)[0].argv, xex) {
		t.Errorf("exec %+v, want %s among its arguments", *f.calls, xex)
	}
}

// A Flatpak runs through flatpak run, with the game's folder (a folder game's own) read-only; its interface and BIOS
// menu expose nothing.
func TestRunWrapsAFlatpakBuild(t *testing.T) {
	f := newFixture(t, false, nil)
	const appID = "org.DolphinEmu.dolphin-emu"
	arch := string(platform.Current())
	root := t.TempDir()
	app := filepath.Join(root, "app", appID)
	if err := os.MkdirAll(filepath.Join(app, arch, "stable", "abc123", "files"), 0o755); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{
		filepath.Join(app, "current"):                filepath.Join(arch, "stable"),
		filepath.Join(app, arch, "stable", "active"): "abc123",
	} {
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
	builds := emulators.NewBuilds(catalog.Catalog{Emulators: map[string]catalog.Entry{"dolphin-flatpak": {
		Adapter: "dolphin", Name: "Dolphin (Flatpak)", Install: catalog.Install{Type: catalog.InstallTypeFlatpak, AppID: appID}}}},
		emulators.Finder{LookPath: func(string) (string, error) { return "/usr/bin/flatpak", nil },
			Flatpaks: []emulators.FlatpakRoot{{Dir: root}}, Arch: platform.Current()})
	dolphin, ok := builds.Find("dolphin-flatpak")
	if !ok {
		t.Fatal("Flatpak not found")
	}
	gameDir, err := filepath.EvalSymlinks(t.TempDir()) // the game is recorded by its real path
	if err != nil {
		t.Fatal(err)
	}
	game := filepath.Join(gameDir, "Luigi's Mansion (Europe).iso")
	write(t, game, systemstest.Disc("GLMP01", false))
	f.runner.Pick = func(systems.File) (choices.Pick, bool, error) { return choices.Pick{Build: dolphin}, true, nil }
	f.runner.PickSystem = func(systems.ID) (choices.Pick, bool, error) { return choices.Pick{Build: dolphin}, true, nil }

	if err := f.runner.Run(game); err != nil {
		t.Fatal(err)
	}
	want := []string{"/usr/bin/flatpak", "run", "--user", "--arch=" + arch, "--branch=stable",
		"--filesystem=" + gameDir + ":ro", appID, "-b"}
	if len(*f.calls) != 1 || (*f.calls)[0].argv0 != "/usr/bin/flatpak" ||
		!slices.Equal((*f.calls)[0].argv[:len(want)], want) || !slices.Contains((*f.calls)[0].argv, game) {
		t.Fatalf("exec %+v, want %q ... %s", *f.calls, want, game)
	}

	plan, err := f.runner.PlanEmulator(dolphin, nil)
	if err != nil {
		t.Fatal(err)
	}
	open := []string{"/usr/bin/flatpak", "run", "--user", "--arch=" + arch, "--branch=stable", appID}
	if !slices.Equal(plan.Args[:len(open)], open) {
		t.Errorf("open: %q, want it to start %q, nothing exposed", plan.Args, open)
	}

	// Opened with the library's folders, the sandbox reads those its game list shows.
	f.runner.HomeOf = func(emulators.Build) emulators.Home { return emulators.Home{Config: t.TempDir()} }
	f.runner.GameDirs = []string{gameDir}
	if err := f.runner.RunEmulator(dolphin); err != nil {
		t.Fatal(err)
	}
	listed := []string{"/usr/bin/flatpak", "run", "--user", "--arch=" + arch, "--branch=stable",
		"--filesystem=" + gameDir + ":ro", appID}
	if got := (*f.calls)[len(*f.calls)-1].argv; !slices.Equal(got[:len(listed)], listed) {
		t.Errorf("open with game folders: %q, want it to start %q", got, listed)
	}
}

// An emulator with no game list (melonDS) is given none of the library's folders: nothing to list, nothing exposed.
func TestGameDirsOnlyForAnEmulatorWithAGameList(t *testing.T) {
	r := Runner{GameDirs: []string{t.TempDir()}}
	if got := r.gameDirsOf(emulators.Build{Emulator: emulators.MelonDS{}}); got != nil {
		t.Errorf("melonDS: %q, want none", got)
	}
	if got := r.gameDirsOf(emulators.Build{Emulator: emulators.Dolphin{}}); !slices.Equal(got, r.GameDirs) {
		t.Errorf("dolphin: %q, want %q", got, r.GameDirs)
	}
}

// carrier records what it is asked to carry a save between.
type carrier struct {
	emulators.Eden
	carried *[][2]string
}

func (c carrier) CarrySave(_ emulators.Home, game, other string) error {
	*c.carried = append(*c.carried, [2]string{game, other})
	return nil
}

func TestRunCarriesTheSaveBetweenASetAndItsFirstDisc(t *testing.T) {
	f := newFixture(t, false, nil)
	self, _ := os.Executable()
	var carried [][2]string
	build := emulators.Build{ID: "fake", Name: "Fake", Emulator: carrier{carried: &carried}}
	if _, err := f.runner.Emulators.Store.InstallFile(build, self, "v1"); err != nil {
		t.Fatal(err)
	}
	f.runner.Pick = func(systems.File) (choices.Pick, bool, error) { return choices.Pick{Build: build}, true, nil }
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	first, set := filepath.Join(dir, "Chrono Cross (USA) (Disc 1).iso"), filepath.Join(dir, "Chrono Cross (USA).m3u")
	write(t, first, systemstest.PSXDisc("SLUS_010.41"))
	write(t, filepath.Join(dir, "Chrono Cross (USA) (Disc 2).iso"), systemstest.PSXDisc("SLUS_010.80"))
	for _, path := range []string{set, first, f.game} { // the last is a game of one file: nothing to carry
		if err := f.runner.Run(path); err != nil {
			t.Fatal(err)
		}
	}
	if want := [][2]string{{set, first}, {first, set}}; !slices.Equal(carried, want) {
		t.Errorf("carried %v, want %v", carried, want)
	}
}

func TestACoreWithoutPlaylistsIsHandedTheFirstDisc(t *testing.T) {
	set := systems.File{Path: "/roms/Sonic CD.m3u", Discs: []systems.File{{Path: "/roms/Sonic CD (Disc 1).chd"}}}
	for core, want := range map[string]string{"clownmdemu": set.Discs[0].Path, "yabasanshiro": set.Discs[0].Path,
		"genesis_plus_gx": set.Path, "mednafen_saturn": set.Path, "": set.Path} {
		if got := emulators.LaunchedFile(emulators.RetroArch{}, core, set); got != want {
			t.Errorf("%q: %s, want %s", core, got, want)
		}
	}
	if got := emulators.LaunchedFile(fake.Emulator, "clownmdemu", set); got != set.Path {
		t.Errorf("an emulator that is no frontend has cores: %s", got)
	}
	if got := emulators.LaunchedFile(emulators.RetroArch{}, "clownmdemu", systems.File{Path: "/roms/Sonic.md"}); got != "/roms/Sonic.md" {
		t.Errorf("a game of one file: %s", got)
	}
}

// A NUP file starts Banana Native on the game's pack, named after the title ID of its identity.
func TestRunStartsBananaNativeOnTheGamesPack(t *testing.T) {
	f := newFixture(t, false, nil)
	banana := emulators.Build{ID: "banana-native", Name: "Banana Native", Emulator: emulators.BananaNative{},
		Entry: catalog.Entry{Adapter: "banana-native", Install: eden.Entry.Install}}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	store := f.runner.Emulators.Store
	if _, err := store.InstallFile(banana, self, "r1"); err != nil {
		t.Fatal(err)
	}
	f.chosen.Builds = emulators.NewBuilds(catalog.Catalog{
		Emulators: map[string]catalog.Entry{"eden": eden.Entry, "banana-native": banana.Entry},
		Defaults:  map[string]map[platform.Arch]string{"switch": {platform.Current(): "eden"}},
	}, emulators.Finder{})
	f.runner.Pick = f.chosen.Pick
	f.runner.HomeOf = func(emulators.Build) emulators.Home { return emulators.Home{User: "/home/armada"} }
	game := filepath.Join(filepath.Dir(f.game), "Super Mario Bros. Wonder [010015100B514000][v0].nup")
	write(t, game, systemstest.NUP(systemstest.NUPPackage{TitleID: 0x010015100B514000}))

	if err := f.runner.Run(game); err != nil {
		t.Fatal(err)
	}
	exe := store.Executable("banana-native", "r1")
	want := []string{exe, "/home/armada/Games/BananaNative/packs/010015100B514000", game}
	if len(*f.calls) != 1 || !slices.Equal((*f.calls)[0].argv, want) {
		t.Fatalf("exec %+v, want %q", *f.calls, want)
	}
}
