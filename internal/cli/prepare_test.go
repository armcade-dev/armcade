package cli

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/emulators/emulatorstest"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/proc"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

// bananaDevice is a device Banana Native and its fork are built for, whatever the test's arch, so a build can be installed from
// the test binary; its launcher is then a script of the test's.
type bananaDevice struct {
	t   *testing.T
	env *Env
}

func newBananaDevice(t *testing.T, dirs paths.Dirs) bananaDevice {
	t.Helper()
	env := testEnv(dirs)
	c, err := env.Catalog.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"banana-native", "peanuts-native"} {
		build := c.Emulators[id]
		build.Install.Origins = []catalog.Origin{{Type: catalog.OriginTypeForgejo, URL: "https://git.example", Repo: "x/y",
			Files: map[platform.Arch]*regexp.Regexp{env.Arch: regexp.MustCompile("x")}}}
		c.Emulators[id] = build
	}
	c.Defaults[string(systems.Switch2ID)] = map[platform.Arch]string{env.Arch: "banana-native"}
	env.Catalog = fixedCatalog(c)
	return bananaDevice{t, env}
}

func (d bananaDevice) run(args ...string) (result, decoded) {
	d.t.Helper()
	r := runEnv(d.t, d.env, nil, append([]string{"--json"}, args...)...)
	lines := strings.Split(strings.TrimSuffix(r.stdout, "\n"), "\n")
	return r, decode(d.t, lines[len(lines)-1]) // a job's progress comes first
}

// install installs Banana Native with hosts for the title IDs, and returns its folder.
func (d bananaDevice) install(hosts ...string) string {
	d.t.Helper()
	return d.installBuild("banana-native", hosts...)
}

// installBuild installs build with hosts for the title IDs, and returns its folder.
func (d bananaDevice) installBuild(build string, hosts ...string) string {
	d.t.Helper()
	self, err := os.Executable()
	if err != nil {
		d.t.Fatal(err)
	}
	if r, out := d.run("emulators", "install", build, "--from", self, "--version", "v1"); !out.OK {
		d.t.Fatalf("install: %s", r.stdout)
	}
	builds, err := d.env.builds(d.t.Context())
	if err != nil {
		d.t.Fatal(err)
	}
	b, _ := builds.Find(build)
	exe, err := d.env.installations().CurrentExecutable(b)
	if err != nil {
		d.t.Fatal(err)
	}
	for _, id := range hosts {
		write(d.t, filepath.Join(filepath.Dir(exe), "usr", "bin", "nxhost_"+id), "")
		if err := os.Chmod(filepath.Join(filepath.Dir(exe), "usr", "bin", "nxhost_"+id), 0o700); err != nil {
			d.t.Fatal(err)
		}
	}
	return filepath.Dir(exe)
}

// launcher makes body what the installed build's --prepare does (emulatorstest.BananaLauncher).
func (d bananaDevice) launcher(app, body string) {
	d.t.Helper()
	if runtime.GOOS != "linux" {
		d.t.Skip("the launcher is a Linux AppImage's")
	}
	if err := os.WriteFile(filepath.Join(app, "AppRun"), []byte(emulatorstest.BananaLauncher(body)), 0o700); err != nil {
		d.t.Fatal(err)
	}
}

// lock holds the lock of a prepare for Banana Native until the test ends, as another armcade preparing would.
func (d bananaDevice) lock() {
	d.t.Helper()
	lock, err := lockPrepare(d.env.prepareLock(emulators.Build{Emulator: emulators.BananaNative{}}))
	if err != nil {
		d.t.Fatal(err)
	}
	d.t.Cleanup(lock.Unlock)
}

const (
	wonderName   = "Super Mario Bros. Wonder [010015100B514000][v0].nup"
	wonderHost   = "010015100B514000"
	preparedBody = "printf 'progress 0 1000 code\\nprogress 1000 1000 code\\nprogress 1 2 translate\\nprogress 2 2 translate\\n' > \"$LOGF\"\n" +
		emulatorstest.BananaPacked
)

// wonderDevice is a device with Banana Native installed, with a host for Wonder, and Wonder's file.
func wonderDevice(t *testing.T) (d bananaDevice, app, game string) {
	t.Helper()
	dirs := testDirs(t)
	dirs.Home = filepath.Join(t.TempDir(), "home")
	d = newBananaDevice(t, dirs)
	game = filepath.Join(t.TempDir(), wonderName)
	write(t, game, string(systemstest.NUP(systemstest.NUPPackage{TitleID: wonderID})))
	return d, d.install(wonderHost), game
}

func TestGamesPrepareMakesTheGameReady(t *testing.T) {
	d, app, game := wonderDevice(t)
	d.launcher(app, preparedBody)
	r, out := d.run("games", "prepare", game)
	if r.code != ExitOK || !out.OK {
		t.Fatalf("prepare: %s", r.stdout)
	}
	var data prepareOutput
	if err := json.Unmarshal(out.Data, &data); err != nil {
		t.Fatal(err)
	}
	pack := filepath.Join(d.env.Dirs.Home, "Games", "BananaNative", "packs", wonderHost)
	if want := (prepareOutput{game, "banana-native", pack}); data != want {
		t.Errorf("got %+v, want %+v", data, want)
	}
	_, shown := d.run("games", "show", game)
	var g gameShowOutput
	if err := json.Unmarshal(shown.Data, &g); err != nil {
		t.Fatal(err)
	}
	if len(g.Problems) != 0 {
		t.Errorf("games show still gives %v", codesOf(g.Problems))
	}
}

// A package is prepared from its file, its update and Eden's keys, and is then ready; what was made of it goes with it.
func TestGamesPreparePackageWithPeanutsNative(t *testing.T) {
	const dread = "010093801237C000"
	dirs := testDirs(t)
	dirs.Home = filepath.Join(t.TempDir(), "home")
	d := newBananaDevice(t, dirs)
	app := d.installBuild("peanuts-native", dread)
	if runtime.GOOS != "linux" {
		t.Skip("the launcher is a Linux AppImage's")
	}
	if err := os.WriteFile(filepath.Join(app, "AppRun"), []byte(emulatorstest.PeanutsLauncher), 0o700); err != nil {
		t.Fatal(err)
	}
	roms := t.TempDir()
	game, update := filepath.Join(roms, "Metroid Dread.nsp"), filepath.Join(roms, "Metroid Dread 2.1.0.nsp")
	write(t, game, string(systemstest.NSPOf(systemstest.ContentMeta(dread))))
	write(t, update, string(systemstest.NSPOf(systemstest.ContentMetaOf("010093801237C800", 327680))))
	if r, out := d.run("games", "use", game, "peanuts-native"); !out.OK {
		t.Fatalf("games use: %s", r.stdout)
	}
	if r, out := d.run("games", "prepare", game); out.OK || out.Error.Code != errs.CodeSystemFilesMissing {
		t.Fatalf("no keys: %s, want system_files_missing", r.stdout)
	}
	write(t, filepath.Join(dirs.UserData, "eden", "keys", "prod.keys"), "")
	nup := filepath.Join(roms, wonderName) // Banana Native's, which takes no update from elsewhere
	write(t, nup, string(systemstest.NUP(systemstest.NUPPackage{TitleID: wonderID})))
	items, _ := streamed(t, runEnv(t, d.env, nil, "--json", "games", "list", "--long", "--kind", "game", roms).stdout)
	from := map[string]string{}
	for _, it := range items {
		var path string
		_ = json.Unmarshal(it["path"], &path)
		from[path] = string(it["extras_from"])
	}
	if len(items) != 2 || from[game] != `["eden"]` || from[nup] != "" {
		t.Errorf("extras_from %v, want Eden's for the package and none for the NUP file", from)
	}

	r, out := d.run("games", "prepare", game)
	if !out.OK {
		t.Fatalf("prepare: %s", r.stdout)
	}
	if !strings.Contains(r.stdout, `"step":"import","item":"`+game+`","progress":0.5`) {
		t.Errorf("no progress of the import in %s", r.stdout)
	}
	given, err := os.ReadFile(filepath.Join(dirs.UserData, "peanutsnative", "packer", dread+".inputs"))
	if want := game + "\n" + update + "\n"; err != nil || string(given) != want {
		t.Errorf("prepared from %q, %v; want %q", given, err, want)
	}
	_, shown := d.run("games", "show", game)
	var g gameShowOutput
	if err := json.Unmarshal(shown.Data, &g); err != nil {
		t.Fatal(err)
	}
	made := filepath.Join(dirs.Home, "Games", "PeanutsNative", "Dread ["+dread+"][v327680].nup")
	if len(g.Problems) != 0 || g.Generated == nil ||
		!slices.ContainsFunc(g.Generated.Files, func(f generatedFile) bool { return f.Path == made }) {
		t.Errorf("problems %v, generated %+v; want none and %s", codesOf(g.Problems), g.Generated, made)
	}
}

func TestGamesPrepareReportsEachStepAsProgress(t *testing.T) {
	d, app, game := wonderDevice(t)
	d.launcher(app, preparedBody)
	r, _ := d.run("games", "prepare", game)
	var got []progressLine
	for line := range strings.Lines(r.stdout) {
		var p progressLine
		if err := json.Unmarshal([]byte(line), &p); err == nil && p.Type == "progress" {
			got = append(got, p)
		}
	}
	want := []progressLine{{"progress", "code", game, 0}, {"progress", "code", game, 1},
		{"progress", "shaders", game, 0.5}, {"progress", "shaders", game, 1}}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestGamesPrepareRefusesAGameItsEmulatorRunsAsItIs(t *testing.T) {
	d := newBananaDevice(t, testDirs(t))
	game := filepath.Join(gameDir(t), "Mario Kart 8 Deluxe (Europe).nsp")
	r, out := d.run("games", "prepare", game)
	if r.code != ExitError || out.Error == nil || out.Error.Code != errs.CodePrepareUnsupported ||
		out.Error.Params["emulator"] != "eden" || out.Error.Params["path"] != game {
		t.Errorf("got %s, want prepare_unsupported of eden", r.stdout)
	}
}

func TestGamesPrepareRefusesWhileAnotherPrepares(t *testing.T) {
	d, app, game := wonderDevice(t)
	d.launcher(app, preparedBody)
	d.lock()
	r, out := d.run("games", "prepare", game)
	if out.Error == nil || out.Error.Code != errs.CodePrepareBusy || out.Error.Params["emulator"] != "banana-native" {
		t.Fatalf("got %s, want prepare_busy", r.stdout)
	}
	if _, err := os.Stat(filepath.Join(d.env.Dirs.Home, "started")); err == nil {
		t.Error("the launcher ran")
	}
}

// An armcade killed while preparing leaves its launcher going in the group, and in the lock's file what it was
// making: the next prepare, of any game, ends the first and removes the second before its own.
func TestGamesPrepareEndsWhatAKilledArmcadeLeft(t *testing.T) {
	d, app, game := wonderDevice(t)
	d.launcher(app, preparedBody)
	const group = "armcade-prepare-banana-native"
	never := filepath.Join(t.TempDir(), "never")
	if err := syscall.Mkfifo(never, 0o600); err != nil {
		t.Fatal(err)
	}
	orphan := exec.Command("sh", "-c", `read _ < "$0"`, never)
	if err := d.env.Executor.Start(proc.Group{Name: group}, orphan); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.env.Executor.Stop(group) })
	other := filepath.Join(d.env.Dirs.Home, "Games", "BananaNative", "packs", "0100000000010000")
	stage := halfMade(t, other)
	lock, err := lockPrepare(d.env.prepareLock(emulators.Build{Emulator: emulators.BananaNative{}}))
	if err != nil {
		t.Fatal(err)
	}
	if err := lock.note(preparedInto(other)); err != nil {
		t.Fatal(err)
	}
	lock.Unlock() // as the kernel does for a process that ends

	if r, out := d.run("games", "prepare", game); !out.OK {
		t.Fatalf("prepare: %s", r.stdout)
	}
	if active, err := d.env.Executor.Active(group); err != nil || active {
		t.Fatalf("the group still runs: %v, %v", active, err)
	}
	_ = orphan.Wait()
	if _, err := os.Stat(stage); err == nil {
		t.Errorf("%s is still there", stage)
	}
	lock, err = lockPrepare(d.env.prepareLock(emulators.Build{Emulator: emulators.BananaNative{}}))
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Unlock()
	if left := lock.leftover(); left != (emulators.PrepareFiles{}) {
		t.Errorf("a prepare that ended left %+v noted", left)
	}
}

// Both would not fit in memory: a game of the emulator does not start while one is prepared for it.
func TestRunRefusesAGameWhileOneIsPrepared(t *testing.T) {
	d, app, game := wonderDevice(t)
	d.launcher(app, preparedBody)
	if _, out := d.run("games", "prepare", game); !out.OK {
		t.Fatalf("prepare: %+v", out.Error)
	}
	d.lock()
	r, out := d.run("run", game)
	if r.code != ExitError || out.Error == nil || out.Error.Code != errs.CodePrepareBusy ||
		out.Error.Params["emulator"] != "banana-native" {
		t.Errorf("got %s, want prepare_busy", r.stdout)
	}
}

// An armcade killed while preparing holds no lock, but what it started goes on: a game started then would run
// beside it, so run ends it first.
func TestRunEndsWhatAKilledArmcadeLeftPreparing(t *testing.T) {
	d, _, game := wonderDevice(t)
	const group = "armcade-prepare-banana-native"
	never := filepath.Join(t.TempDir(), "never")
	if err := syscall.Mkfifo(never, 0o600); err != nil {
		t.Fatal(err)
	}
	orphan := exec.Command("sh", "-c", `read _ < "$0"`, never)
	if err := d.env.Executor.Start(proc.Group{Name: group}, orphan); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.env.Executor.Stop(group) })
	other := filepath.Join(d.env.Dirs.Home, "Games", "BananaNative", "packs", "0100000000010000")
	stage := halfMade(t, other)
	lock, err := lockPrepare(d.env.prepareLock(emulators.Build{Emulator: emulators.BananaNative{}}))
	if err != nil {
		t.Fatal(err)
	}
	if err := lock.note(preparedInto(other)); err != nil {
		t.Fatal(err)
	}
	lock.Unlock() // as the kernel does for a process that ends

	// The game was never prepared, which keeps run from starting it in place of this test.
	if r, out := d.run("run", game); out.Error == nil || out.Error.Code != errs.CodeGameNotPrepared {
		t.Fatalf("got %s, want game_not_prepared: nothing prepares", r.stdout)
	}
	if active, err := d.env.Executor.Active(group); err != nil || active {
		t.Fatalf("the group still runs: %v, %v", active, err)
	}
	_ = orphan.Wait()
	if _, err := os.Stat(stage); err == nil {
		t.Errorf("%s is still there", stage)
	}
}

// What could not be stopped stays noted, for the next prepare or launch to end: clearing it would forget it.
func TestAPrepareThatCouldNotBeStoppedStaysNoted(t *testing.T) {
	d, app, game := wonderDevice(t)
	d.launcher(app, preparedBody)
	stop := d.env.Executor.Stop
	d.env.Executor.Stop = func(string) error { return errors.New("it does not stop") }
	t.Cleanup(func() { _ = stop("armcade-prepare-banana-native") })
	if r, out := d.run("games", "prepare", game); out.Error == nil || out.Error.Code != errs.CodeExecFailed {
		t.Fatalf("got %s, want exec_failed", r.stdout)
	}
	noted := func() emulators.PrepareFiles {
		lock, err := lockPrepare(d.env.prepareLock(emulators.Build{Emulator: emulators.BananaNative{}}))
		if err != nil {
			t.Fatal(err)
		}
		defer lock.Unlock()
		return lock.leftover()
	}
	if noted().Final == "" {
		t.Error("nothing is noted of a prepare that may still run")
	}
	// Nor is a game started beside it, or another prepared, while it cannot be stopped.
	d.env.Executor.Active = func(string) (bool, error) { return true, nil }
	for _, args := range [][]string{{"run", game}, {"games", "prepare", game}} {
		if r, out := d.run(args...); out.Error == nil || out.Error.Code != errs.CodeExecFailed ||
			out.Error.Params["emulator"] != "banana-native" {
			t.Errorf("%v: got %s, want exec_failed", args, r.stdout)
		}
	}
	if noted().Final == "" {
		t.Error("the note is gone though nothing was stopped")
	}
}

// Without a way to tell what runs in groups, nothing is prepared beside what a dead armcade may have left.
func TestGamesPrepareRefusesWhereGroupsCannotBeAskedAbout(t *testing.T) {
	d, app, game := wonderDevice(t)
	d.launcher(app, preparedBody)
	d.env.Executor.Active = func(string) (bool, error) { return false, proc.ErrUnavailable }
	r, out := d.run("games", "prepare", game)
	if r.code != ExitError || out.Error == nil || out.Error.Code != errs.CodeExecFailed ||
		out.Error.Params["emulator"] != "banana-native" {
		t.Errorf("got %s, want exec_failed", r.stdout)
	}
	if _, err := os.Stat(filepath.Join(d.env.Dirs.Home, "started")); err == nil {
		t.Error("the launcher ran")
	}
}

func TestAPrepareOfOneEmulatorStopsNoGameOfAnother(t *testing.T) {
	d, _, _ := wonderDevice(t)
	d.lock()
	game := filepath.Join(gameDir(t), "Mario Kart 8 Deluxe (Europe).nsp")
	if _, out := d.run("run", game); out.Error == nil || out.Error.Code == errs.CodePrepareBusy {
		t.Errorf("got %+v, want what stops Eden, not prepare_busy", out.Error)
	}
}

func TestRunSaysWhichEmulatorHasNoHostForTheGame(t *testing.T) {
	dirs := testDirs(t)
	dirs.Home = filepath.Join(t.TempDir(), "home")
	d := newBananaDevice(t, dirs)
	d.install() // no host
	game := filepath.Join(t.TempDir(), wonderName)
	write(t, game, string(systemstest.NUP(systemstest.NUPPackage{TitleID: wonderID})))
	write(t, filepath.Join(dirs.Home, "Games", "BananaNative", "packs", wonderHost, "pack.tsv"), "title_id\t"+wonderHost+"\n")
	r, out := d.run("run", game)
	want := errs.Params{"emulator": "banana-native", "path": game, "title_id": wonderHost}
	if out.Error == nil || out.Error.Code != errs.CodeGameUnsupported || len(out.Error.Params) != len(want) {
		t.Fatalf("got %s, want game_unsupported with %v", r.stdout, want)
	}
	for k, v := range want {
		if out.Error.Params[k] != v {
			t.Errorf("param %s: got %v, want %v", k, out.Error.Params[k], v)
		}
	}
}

// The plugin offers "open" only for an emulator a controller can drive, and opening another one starts nothing.
func TestEmulatorsListSaysWhichEmulatorsOpen(t *testing.T) {
	d := newBananaDevice(t, testDirs(t))
	_, out := d.run("emulators", "list")
	var list struct {
		Emulators []struct {
			ID       string `json:"id"`
			Openable *bool  `json:"openable"`
		} `json:"emulators"`
	}
	if err := json.Unmarshal(out.Data, &list); err != nil {
		t.Fatal(err)
	}
	seen := false
	for _, e := range list.Emulators {
		want := e.ID != "banana-native" && e.ID != "peanuts-native"
		seen = seen || !want
		if e.Openable == nil || *e.Openable != want {
			t.Errorf("%s: openable %v, want %v", e.ID, e.Openable, want)
		}
	}
	if !seen {
		t.Fatal("banana-native is not listed")
	}
	if r, out := d.run("emulators", "open", "banana-native"); out.OK || out.Error.Code != errs.CodeOpenUnsupported ||
		out.Error.Params["emulator"] != "banana-native" {
		t.Errorf("open: %s, want open_unsupported of banana-native", r.stdout)
	}
}

// A listing says what runs each game, as games show does: a NUP file on the Switch is not Eden's.
func TestGamesListSaysWhatRunsEachGame(t *testing.T) {
	d, _, game := wonderDevice(t)
	nsp := filepath.Join(filepath.Dir(game), "Mario Kart 8 Deluxe (Europe).nsp")
	write(t, nsp, string(systemstest.SwitchGame("0100152000022000")))
	if _, out := d.run("games", "use", nsp, "eden-nightly"); !out.OK {
		t.Fatalf("games use: %+v", out.Error)
	}
	r := runEnv(t, d.env, nil, "--json", "games", "list", "--long", filepath.Dir(game))
	items, _ := streamed(t, r.stdout)
	got := map[string]string{}
	for _, it := range items {
		var path string
		_ = json.Unmarshal(it["path"], &path)
		got[path] = string(it["emulator"]) + " " + string(it["emulator_choice"])
	}
	want := map[string]string{game: `"banana-native" "default"`, nsp: `"eden-nightly" "game"`}
	for path, w := range want {
		if got[path] != w {
			t.Errorf("%s: got %s, want %s", filepath.Base(path), got[path], w)
		}
	}
}

// games show offers only the builds that run the game's system on the device and read its file.
func TestGamesShowGivesTheEmulatorsThatCanRunTheGame(t *testing.T) {
	d, _, game := wonderDevice(t)
	nsp := filepath.Join(filepath.Dir(game), "Mario Kart 8 Deluxe (Europe).nsp")
	write(t, nsp, string(systemstest.SwitchGame("0100152000022000")))
	shown := func(path string) []string {
		var g gameShowOutput
		_, out := d.run("games", "show", path)
		if err := json.Unmarshal(out.Data, &g); err != nil {
			t.Fatal(err)
		}
		return g.Emulators
	}
	if got := shown(game); !slices.Equal(got, []string{"banana-native", "peanuts-native"}) {
		t.Errorf("a NUP file: got %v, want banana-native and peanuts-native alone", got)
	}
	if got := shown(nsp); len(got) == 0 || slices.Contains(got, "banana-native") || !slices.Contains(got, "eden") ||
		!slices.Contains(got, "peanuts-native") {
		t.Errorf("a package: got %v, want Eden's builds and peanuts-native, and no banana-native", got)
	}
}

// startHost runs a host of the build in app until the test ends: a game of it running.
func startHost(t *testing.T, app string) {
	t.Helper()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip(err)
	}
	shell, err := os.ReadFile(sh)
	if err != nil {
		t.Fatal(err)
	}
	host := filepath.Join(app, "usr", "bin", "nxhost_0100000000010000")
	if err := os.WriteFile(host, shell, 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(host, "-c", "read _")
	stdin, err := cmd.StdinPipe() // what it waits on
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = stdin.Close()
		_ = cmd.Wait()
	})
}

// preparedInto are the files of a prepare of the game whose pack is pack.
func preparedInto(pack string) emulators.PrepareFiles {
	return emulators.PrepareFiles{Final: pack,
		Stages: filepath.Join(filepath.Dir(pack), "."+filepath.Base(pack)+"-prepare-")}
}

// halfMade makes the stage a killed prepare of the game whose pack is pack leaves, with a pack half made in it.
func halfMade(t *testing.T, pack string) string {
	t.Helper()
	stage := preparedInto(pack).Stages + "x1y2z3"
	write(t, filepath.Join(stage, "lock"), "")
	write(t, filepath.Join(stage, "pack", "shaders.bin"), "half")
	return stage
}

// noted leaves the lock's file as an armcade that died preparing another game would: its files noted, and one of
// them half made. It returns that file and the lock's path.
func (d bananaDevice) noted(t *testing.T) (half, lockPath string) {
	t.Helper()
	other := filepath.Join(d.env.Dirs.Home, "Games", "BananaNative", "packs", "0100000000010000")
	half = filepath.Join(halfMade(t, other), "pack", "shaders.bin")
	lockPath = d.env.prepareLock(emulators.Build{Emulator: emulators.BananaNative{}})
	lock, err := lockPrepare(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Unlock()
	if err := lock.note(preparedInto(other)); err != nil {
		t.Fatal(err)
	}
	return half, lockPath
}

// The files a dead armcade noted may since be those of a packer started outside armcade: neither a prepare nor a
// launch removes them, and both are refused beside it.
func TestWhatADeadPrepareNotedIsLeftToAPackerStartedOutsideArmcade(t *testing.T) {
	d, app, game := wonderDevice(t)
	d.launcher(app, preparedBody)
	half, lockPath := d.noted(t)
	d.env.Executor.Commands = func(match func([]string) bool) bool {
		return match([]string{"python3", "/x/scripts/pack_android.py"})
	}
	for _, args := range [][]string{{"games", "prepare", game}, {"run", game}} {
		if r, out := d.run(args...); out.Error == nil || out.Error.Code != errs.CodePrepareBusy {
			t.Errorf("%v: got %s, want prepare_busy", args, r.stdout)
		}
		if _, err := os.Stat(half); err != nil {
			t.Fatalf("%v: the other packer's output is gone: %v", args, err)
		}
	}
	if note, _ := os.ReadFile(lockPath); prepareFiles(note) == (emulators.PrepareFiles{}) {
		t.Error("the note is gone, with its files still there")
	}
}

// Where groups cannot be asked about, a launch goes on: nothing is tidied, and the note stays for the next.
func TestRunGoesOnWhereGroupsCannotBeAskedAbout(t *testing.T) {
	d, _, game := wonderDevice(t)
	half, lockPath := d.noted(t)
	d.env.Executor.Active = func(string) (bool, error) { return false, proc.ErrUnavailable }
	if r, out := d.run("run", game); out.Error == nil || out.Error.Code != errs.CodeGameNotPrepared {
		t.Errorf("got %s, want what stops the game itself (game_not_prepared)", r.stdout)
	}
	if _, err := os.Stat(half); err != nil {
		t.Errorf("what may still be written is gone: %v", err)
	}
	if note, _ := os.ReadFile(lockPath); prepareFiles(note) == (emulators.PrepareFiles{}) {
		t.Error("the note is gone")
	}
}

// Peanuts Native, chosen for the Switch, leaves a game to another emulator only when it knows it does not run it: not
// for the version the file holds, which another update changes, nor before it is installed, when it cannot tell.
func TestAChosenEmulatorIsPassedOverOnlyForAGameItDoesNotRun(t *testing.T) {
	for _, c := range []struct {
		name             string
		peanuts          []string // its hosts; nil: not installed
		emulator, passed string
		problem          errs.Code
	}{
		{"another version", []string{wonderHost}, "peanuts-native", "", errs.CodeGameVersionUnsupported},
		{"not installed", nil, "peanuts-native", "", errs.CodeGameNotPrepared},
		{"another game", []string{"0100152000022000"}, "banana-native", "peanuts-native", errs.CodeGameNotPrepared},
	} {
		t.Run(c.name, func(t *testing.T) {
			dirs := testDirs(t)
			dirs.Home = filepath.Join(t.TempDir(), "home")
			d := newBananaDevice(t, dirs)
			d.install(wonderHost)
			if c.peanuts != nil {
				app := d.installBuild("peanuts-native", c.peanuts...)
				write(t, filepath.Join(app, "usr", "share", "peanutsnative", "games.tsv"), wonderHost+"\t65536\t1.0.1\tWonder\n")
			}
			if r, out := d.run("systems", "use", "switch", "peanuts-native"); !out.OK {
				t.Fatal(r.stdout)
			}
			folder := t.TempDir()
			game := filepath.Join(folder, wonderName)
			write(t, game, string(systemstest.NUP(systemstest.NUPPackage{TitleID: wonderID})))
			type runner struct {
				Emulator      string        `json:"emulator"`
				UnsupportedBy string        `json:"unsupported_by"`
				Problems      []*errs.Error `json:"problems"`
			}
			var shown struct {
				Data runner `json:"data"`
			}
			var listed runner
			show := runEnv(t, d.env, nil, "--json", "games", "show", game)
			list := runEnv(t, d.env, nil, "--json", "games", "list", folder, "--long")
			if err := json.Unmarshal([]byte(show.stdout), &shown); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(strings.SplitN(list.stdout, "\n", 2)[0]), &listed); err != nil {
				t.Fatal(err)
			}
			for command, got := range map[string]runner{"show": shown.Data, "list": listed} {
				if got.Emulator != c.emulator || got.UnsupportedBy != c.passed ||
					!slices.ContainsFunc(got.Problems, func(p *errs.Error) bool { return p.Code == c.problem }) {
					t.Errorf("%s: got %+v, want %s with %s, passing over %q", command, got, c.emulator, c.problem, c.passed)
				}
			}
			if _, out := d.run("run", game); out.Error == nil || out.Error.Params["emulator"] != c.emulator {
				t.Errorf("run: got %+v, want what stops %s", out.Error, c.emulator)
			}
		})
	}
}
