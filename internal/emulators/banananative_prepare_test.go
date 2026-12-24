package emulators

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems"
)

// described is a bananaFixture with a game named as the AppImage wants and a host for it in the build.
func described(t *testing.T) bananaFixture {
	t.Helper()
	f := newBananaFixture(t)
	f.home.Data = filepath.Join(f.home.User, ".local", "share")
	f.home.Config = filepath.Join(f.home.User, ".config")
	f.game.Path = filepath.Join(t.TempDir(), "Wonder ["+wonderID+"][v0].nup")
	f.host(wonderID, 0o700)
	return f
}

func (f bananaFixture) request() PrepareRequest {
	return PrepareRequest{Executable: f.exe, Game: f.game, Home: f.home,
		Environ: []string{"PATH=/usr/bin", "DISPLAY=:0", "WAYLAND_DISPLAY=wayland-0", "HOME=/elsewhere", "APPDIR=/other"}}
}

// preparation is the fixture's game's, which the test wants described.
func (f bananaFixture) preparation() Preparation {
	f.t.Helper()
	p, err := BananaNative{}.Preparation(f.request())
	if err != nil {
		f.t.Fatal(err)
	}
	return p
}

func (f bananaFixture) packDir() string {
	return filepath.Join(f.home.User, "Games", "BananaNative", "packs", wonderID)
}

func (f bananaFixture) packer(name string) string {
	return filepath.Join(f.home.Data, "banananative", "packer", name)
}

func TestBananaNativeDescribesItsPreparation(t *testing.T) {
	f := described(t)
	p := f.preparation()
	if want := []string{f.exe, "--prepare", f.game.Path}; !slices.Equal(p.Args, want) {
		t.Errorf("args %q, want %q", p.Args, want)
	}
	// no display: the launcher would show dialogs; the folders armcade then reads the pack and the log from
	wantEnv := []string{"PATH=/usr/bin", "APPDIR=" + filepath.Dir(f.exe), "APPIMAGE=" + f.exe, "HOME=" + f.home.User,
		"XDG_CONFIG_HOME=" + f.home.Config, "XDG_DATA_HOME=" + f.home.Data}
	if !slices.Equal(p.Env, wantEnv) {
		t.Errorf("env %q, want %q", p.Env, wantEnv)
	}
	pack := f.packDir()
	if want := (PrepareFiles{Final: pack, Stages: filepath.Join(filepath.Dir(pack), "."+wonderID+"-prepare-")}); p.PrepareFiles != want {
		t.Errorf("files %+v, want %+v", p.PrepareFiles, want)
	}
	if p.Log != f.packer("prepare-"+wonderID+".log") || p.Logged != PrepareStepCode || p.Unlogged != PrepareStepTools {
		t.Errorf("log %s, steps %q and %q", p.Log, p.Logged, p.Unlogged)
	}
	if p.Room != 8<<30 || p.Home != f.home.User || p.Name != "Banana Native" {
		t.Errorf("room %d in %s, name %q", p.Room, p.Home, p.Name)
	}
}

// The AppImage refuses beside a game of any build: preparing needs the memory.
func TestBananaNativePreparesBesideNoGameOfItsOwn(t *testing.T) {
	p := described(t).preparation()
	for exe, want := range map[string]bool{
		"/emus/banana-native/v1/usr/bin/nxhost_0100000000010000": true,
		"/tmp/.mount_BananaXYZ/usr/bin/nxhost_" + wonderID:       true,
		"/usr/bin/nxhost_tool":                                   true,
		// the AppImage's hosts are links to one program, which is the file a game is seen to run
		"/emus/banana-native/v1/usr/bin/nxhost":  true,
		"/emus/banana-native/v1/usr/bin/nxhosts": false,
		"/emus/banana-native/v1/AppRun":          false,
		"/usr/bin/sh":                            false,
		"/emus/eden/v1/nxhost_0100000000010000":  false,
	} {
		if got := p.Conflicts(exe); got != want {
			t.Errorf("%s: conflicts %v, want %v", exe, got, want)
		}
	}
}

// The launcher names the pack by the ID in the file's name, so a file without it, or with another's, is refused.
func TestAFileWithoutItsTitleIDInItsNameIsNotPrepared(t *testing.T) {
	for _, name := range []string{"Wonder.nup", "Wonder [0100000000010000].nup", "Wonder [" + wonderID[:15] + "].nup"} {
		f := described(t)
		f.game.Path = filepath.Join(filepath.Dir(f.game.Path), name)
		_, err := BananaNative{}.Preparation(f.request())
		coded, _ := errors.AsType[*errs.Error](err)
		if coded == nil || coded.Code != errs.CodeGameNameInvalid {
			t.Fatalf("%s: got %v, want game_name_invalid", name, err)
		}
		if coded.Params["title_id"] != wonderID || coded.Params["path"] != f.game.Path {
			t.Errorf("%s: params %v, want the title ID its name lacks and its path", name, coded.Params)
		}
	}
}

func TestAGameTheBuildHasNoHostForIsNotPrepared(t *testing.T) {
	f := described(t)
	if err := os.Remove(filepath.Join(filepath.Dir(f.exe), "usr", "bin", "nxhost_"+wonderID)); err != nil {
		t.Fatal(err)
	}
	if _, err := (BananaNative{}).Preparation(f.request()); errs.CodeOf(err) != errs.CodeGameUnsupported {
		t.Errorf("got %v, want game_unsupported", err)
	}
}

func TestAGameThatIsNotToldIsNotPrepared(t *testing.T) {
	f := described(t)
	f.game.Identity = ""
	if _, err := (BananaNative{}).Preparation(f.request()); errs.CodeOf(err) != errs.CodeGameUnidentified {
		t.Errorf("got %v, want game_unidentified", err)
	}
}

// Lines of the released packer's log, in the order it writes them: no progress while the code is rewritten, a first
// pass over the game's files whose count starts over, the pass that reads them all, then the translation.
func TestBananaNativeReadsItsPackersLog(t *testing.T) {
	type told struct {
		at PrepareProgress
		ok bool
	}
	none := told{}
	at := func(step PrepareStep, fraction float64) told { return told{PrepareProgress{step, fraction}, true} }
	tests := []struct {
		name  string
		lines []string
		want  []told
	}{
		{"a packer that counts its code", []string{"stage: reading the game", "progress 0 1000 code",
			"  main: rewriting main", "progress 500 1000 code", "progress 1 4 translate", "progress 4 4 translate"},
			[]told{none, at(PrepareStepCode, 0), none, at(PrepareStepCode, 0.5), at(PrepareStepShaders, 0.25),
				at(PrepareStepShaders, 1)}},
		{"finding the shaders, then translating them", []string{"  main: rewriting main", "  main: done",
			"stage: checking the shader library", "stage: looking for archives among 4 files", "progress: 3/4",
			"stage: reading every file of the game (4)", "progress: 1/4", "progress: 4/4",
			"stage: sorting the shaders found", "progress 0 8 translate", "progress 8 8 translate",
			"stage: checking the shader library (8 shaders)"},
			[]told{none, none, at(PrepareStepExtract, 0), none, none, at(PrepareStepExtract, 0),
				at(PrepareStepExtract, 0.25), at(PrepareStepExtract, 1), none, at(PrepareStepShaders, 0),
				at(PrepareStepShaders, 1), at(PrepareStepExtract, 1)}},
		{"a game with a profile: only the files that hold its shaders are read", []string{
			"stage: checking the shader library", "stage: listing the game's files", "progress: 1000/206202",
			"stage: reading the 1,048 files that hold shaders", "progress: 262/1048", "progress: 524/1048 41%",
			"progress: 1048/1048", "stage: sorting the shaders found", "progress: 1/2"},
			[]told{at(PrepareStepExtract, 0), none, none, at(PrepareStepExtract, 0), at(PrepareStepExtract, 0.25),
				at(PrepareStepExtract, 0.5), at(PrepareStepExtract, 1), none, none}},
		{"a second reading, of every file, starts over", []string{
			"stage: reading the 4 files that hold shaders", "progress: 3/4",
			"stage: reading every file of the game (8)", "progress: 2/8", "progress: 8/8"},
			[]told{at(PrepareStepExtract, 0), at(PrepareStepExtract, 0.75), at(PrepareStepExtract, 0),
				at(PrepareStepExtract, 0.25), at(PrepareStepExtract, 1)}},
		{"shaders kept from an older library are not the ones translated", []string{"progress 9000 9000 keep",
			"progress 0 2603 translate", "progress 2603 2603 translate"},
			[]told{none, at(PrepareStepShaders, 0), at(PrepareStepShaders, 1)}},
		{"what is no count", []string{"progress", "progress: 1/0", "progress a b", "progress 1 0", "progressing 1 2",
			"Traceback (most recent call last):", ""}, []told{none, none, none, none, none, none, none}},
		{"a count past its ends", []string{"progress 9 4 translate", "progress -1 4 translate"},
			[]told{at(PrepareStepShaders, 1), at(PrepareStepShaders, 0)}},
	}
	for _, tt := range tests {
		read := described(t).preparation().Progress()
		for i, line := range tt.lines {
			got, ok := read(line)
			if (told{got, ok}) != tt.want[i] {
				t.Errorf("%s: %q: got %+v, %v; want %+v", tt.name, line, got, ok, tt.want[i])
			}
		}
	}
}

// Each run reads its log from its start: what an earlier one read does not count.
func TestEachRunReadsItsLogAnew(t *testing.T) {
	p := described(t).preparation()
	first := p.Progress()
	first("stage: reading every file of the game (4)")
	if _, ok := p.Progress()("progress: 1/4"); ok {
		t.Error("a new run took a count of the pass the earlier one was in")
	}
}

// result is how the fixture's preparation says a run ended.
func (f bananaFixture) result(o PrepareOutcome) *errs.Error { return f.preparation().Result(o) }

var errExit = errors.New("exit status 1")

func TestAPreparedGameHasNoProblemLeft(t *testing.T) {
	f := described(t)
	f.prepare()
	if err := f.result(PrepareOutcome{Logged: true}); err != nil {
		t.Fatalf("got %+v", err)
	}
	problems, err := BananaNative{}.GameProblems(t.Context(), f.game, f.home, f.exe)
	if err != nil || len(problems) != 0 {
		t.Errorf("got %v, %v; want no problem", problems, err)
	}
	if got := (BananaNative{}).Prepared(f.home, f.game); got != f.packDir() {
		t.Errorf("prepared in %s, want %s", got, f.packDir())
	}
}

func TestALauncherThatLeavesNoPackFailed(t *testing.T) {
	f := described(t)
	if err := f.result(PrepareOutcome{}); err == nil || err.Code != errs.CodePrepareFailed {
		t.Errorf("no pack: got %+v, want prepare_failed", err)
	}
	f.pack("title_id\t0100000000010000\n")
	if err := f.result(PrepareOutcome{}); err == nil || err.Code != errs.CodePrepareFailed {
		t.Errorf("another game's pack: got %+v, want prepare_failed", err)
	}
}

// The launcher's own message leaves the progress out with grep -v '^progress': both kinds of count.
func TestAFailedPrepareSaysWhereItsLogIsAndItsLastLines(t *testing.T) {
	f := described(t)
	log := f.packer("prepare-" + wonderID + ".log")
	f.write(log, "stage: reading every file of the game (4)\nprogress: 1/4\nprogress 1 4 translate\nTraceback\n"+
		"bad module main\nprogress: 2/4\n", 0o600)
	err := f.result(PrepareOutcome{Exit: errExit, Logged: true, Stderr: "Preparing failed.\n"})
	if err == nil || err.Code != errs.CodePrepareFailed {
		t.Fatalf("got %+v, want prepare_failed", err)
	}
	if err.Params["log"] != log || err.Params["path"] != f.game.Path {
		t.Errorf("params %v, want log %s and the game's path", err.Params, log)
	}
	want := "preparing " + f.game.Path + " failed: stage: reading every file of the game (4)\nTraceback\nbad module main"
	if err.Message != want {
		t.Errorf("message %q, want %q", err.Message, want)
	}
}

func TestAFailureCarriesTheLastLinesOfALongLog(t *testing.T) {
	f := described(t)
	f.write(f.packer("prepare-"+wonderID+".log"), "1\n2\n3\n4\n5\n6\n7\n8\n", 0o600)
	err := f.result(PrepareOutcome{Exit: errExit, Logged: true})
	if !strings.HasSuffix(err.Message, "failed: 3\n4\n5\n6\n7\n8") {
		t.Errorf("message %q, want the last six lines", err.Message)
	}
}

// What the launcher refuses before its packer starts has no log: its own words are the detail.
func TestAPrepareTheLauncherRefusesCarriesItsWords(t *testing.T) {
	f := described(t)
	err := f.result(PrepareOutcome{Exit: errExit, Stderr: "spirv-val (SPIRV-Tools) is missing\n"})
	if err == nil || err.Code != errs.CodePrepareFailed {
		t.Fatalf("got %+v, want prepare_failed", err)
	}
	if _, ok := err.Params["log"]; ok || !strings.HasSuffix(err.Message, "failed: spirv-val (SPIRV-Tools) is missing") {
		t.Errorf("got %+v, want the launcher's words and no log", err)
	}
}

// A launcher stopped from outside (the system short of memory) said nothing: how it ended is the detail.
func TestALauncherThatSaidNothingFailedAsItEnded(t *testing.T) {
	err := described(t).result(PrepareOutcome{Exit: errors.New("signal: terminated")})
	if err == nil || err.Code != errs.CodePrepareFailed || !strings.HasSuffix(err.Message, "failed: signal: terminated") {
		t.Errorf("got %+v, want prepare_failed with how it ended", err)
	}
}

func TestAFirstUseDownloadThatFailsIsADownloadFailure(t *testing.T) {
	f := described(t)
	f.write(f.packer("download.err"), "curl: (6) Could not resolve host\n", 0o600)
	err := f.result(PrepareOutcome{Exit: errExit, Printed: true, Stderr: "Could not download this version's source.\n"})
	if err == nil || err.Code != errs.CodeDownloadFailed || err.Params["path"] != f.game.Path {
		t.Errorf("got %+v, want download_failed of the game", err)
	}
}

// The setup downloads its tools itself, and tells a failure in its own log.
func TestAFirstUseSetupThatCannotDownloadIsADownloadFailure(t *testing.T) {
	f := described(t)
	result := f.preparation().Result // before the setup runs
	f.write(f.packer("setup.log"), "[RED] https://example.org/dotnet.tar.gz: download failed\n", 0o600)
	err := result(PrepareOutcome{Exit: errExit, Printed: true, Stderr: "Setting up the pack tools failed.\n"})
	if err == nil || err.Code != errs.CodeDownloadFailed || err.Params["path"] != f.game.Path {
		t.Errorf("got %+v, want download_failed of the game", err)
	}
}

func TestAFirstUseSetupThatFailsSaysWhereItsLogIs(t *testing.T) {
	f := described(t)
	result := f.preparation().Result // before the setup runs
	f.write(f.packer("setup.log"), "pip: no matching distribution\n", 0o600)
	err := result(PrepareOutcome{Exit: errExit, Printed: true, Stderr: "Getting the pack tools failed.\n"})
	if err == nil || err.Code != errs.CodePrepareFailed || err.Params["log"] != f.packer("setup.log") {
		t.Errorf("got %+v, want prepare_failed with the setup's log", err)
	}
}

// A packer started outside armcade (the AppImage's own picker) holds no lock of armcade's: the launcher refuses.
func TestALauncherThatFindsAPackerRunningIsBusy(t *testing.T) {
	err := described(t).result(PrepareOutcome{Exit: errExit, Stderr: "A game is already being prepared.\n"})
	if err == nil || err.Code != errs.CodePrepareBusy {
		t.Errorf("got %+v, want prepare_busy", err)
	}
}

// The launcher writes setup.log late in a setup: one that fails before leaves an earlier run's there, and what
// that says is not this run's failure.
func TestAnEarlierSetupsLogDoesNotNameThisRunsFailure(t *testing.T) {
	root := t.TempDir()
	r := bananaRun{game: "/g.nup", id: "010015100B514000", pack: filepath.Join(root, "pack"),
		packer: filepath.Join(root, "packer")}
	if err := os.MkdirAll(r.packer, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.setupLog(), []byte("https://x/dotnet.tgz: download failed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.setup, _ = os.Stat(r.setupLog())
	failed := PrepareOutcome{Exit: errors.New("exit status 1"), Printed: true, Stderr: "tar: Unexpected EOF in archive\n"}
	if got := r.result(failed); got.Code != errs.CodePrepareFailed || got.Params["log"] != nil {
		t.Errorf("an earlier setup's log: got %s with log %v, want prepare_failed and no log", got.Code, got.Params["log"])
	}
	if err := os.WriteFile(r.setupLog(), []byte("https://x/dotnet-9.tgz: download failed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := r.result(failed); got.Code != errs.CodeDownloadFailed {
		t.Errorf("this run's setup log: got %s, want download_failed", got.Code)
	}
}

// The packer reads every file when the ones a profile names do not hold what it expects: that reading is told
// from its start, not as done.
func TestASecondReadingOfTheGamesFilesStartsOver(t *testing.T) {
	var l bananaLog
	var got []float64
	for _, line := range []string{"stage: reading the 1,234 files that hold shaders", "progress: 1234/1234",
		"stage: comparing the shaders found with the app's list", "stage: reading every file of the game (186,583)",
		"progress: 93000/186583", "progress: 5/186583", "progress: 186583/186583"} {
		if at, ok := l.line(line); ok {
			got = append(got, math.Round(at.Fraction*100)/100)
		}
	}
	if want := []float64{0, 1, 0, 0.5, 0.5, 1}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestBananaNativeTellsItsGamesAndItsPackers(t *testing.T) {
	for exe, want := range map[string]bool{
		"/tmp/.mount_x/usr/bin/nxhost":                true,
		"/tmp/.mount_x/usr/bin/nxhost_0100 (deleted)": true,
		"/tmp/.mount_x/usr/bin/nxhost (deleted)":      true,
		"/tmp/.mount_x/usr/bin/python3":               false,
		"/opt/nxhost":                                 false,
	} {
		if got := bananaGame(exe); got != want {
			t.Errorf("bananaGame(%q) = %v, want %v", exe, got, want)
		}
	}
	rival := BananaNative{}.Rival
	if !rival([]string{"python3", "/x/src/scripts/pack_android.py", "a.nup"}) || rival([]string{"python3", "/x/dm/tools/patch_nso.py"}) {
		t.Error("a packer is told by its script, and nothing else is one")
	}
}

// The adapter itself takes note of the setup's log as it describes the preparation, before anything runs.
func TestAPreparationDescribedAfterAnEarlierSetupDoesNotReadItsLog(t *testing.T) {
	f := described(t)
	f.write(f.packer("setup.log"), "https://example.org/dotnet.tar.gz: download failed\n", 0o600)
	err := f.result(PrepareOutcome{Exit: errExit, Printed: true, Stderr: "tar: Unexpected EOF in archive\n"})
	if err == nil || err.Code != errs.CodePrepareFailed {
		t.Errorf("got %+v, want prepare_failed", err)
	}
}

// A game without a title ID would have the folder of every pack as its own: it has no generated files at all.
func TestBananaNativeGeneratedFilesAreOneGamesOnly(t *testing.T) {
	f := described(t)
	got := BananaNative{}.GeneratedFiles(f.home, f.game)
	pack := filepath.Join(f.home.User, "Games", "BananaNative", "packs", wonderID)
	want := []string{pack, pack + "-work", f.packer("prepare-" + wonderID + ".log")}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	// what a prepare that was killed left is the game's too, not another's
	stage := filepath.Join(filepath.Dir(pack), "."+wonderID+"-prepare-x1y2z3")
	for _, dir := range []string{stage, filepath.Join(filepath.Dir(pack), ".0100000000010000-prepare-x1y2z3")} {
		f.write(filepath.Join(dir, "lock"), "", 0o600)
	}
	if got := (BananaNative{}).GeneratedFiles(f.home, f.game); !slices.Equal(got, slices.Concat(want, []string{stage})) {
		t.Errorf("got %v, want the stage too", got)
	}
	unidentified := f.game
	unidentified.Identity = ""
	other := f.game
	other.Format = systems.FormatNSP
	for _, game := range []systems.File{unidentified, other} {
		if got := (BananaNative{}).GeneratedFiles(f.home, game); got != nil {
			t.Errorf("%+v: got %v, want none", game, got)
		}
	}
}
