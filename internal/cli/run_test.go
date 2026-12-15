package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/choices"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/run"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
	"github.com/spf13/cobra"
)

func TestRunMissingGameThenLast(t *testing.T) {
	dirs := testDirs(t)
	game := filepath.Join(t.TempDir(), "Mario Kart 8 Deluxe.nsp")

	r := runIn(t, dirs, "--json", "run", game)
	if d := decode(t, r.stdout); r.code != ExitError || d.Error == nil || d.Error.Code != errs.CodeGameMissing {
		t.Fatalf("run: code %d, envelope %+v", r.code, d)
	}

	r = runIn(t, dirs, "--json", "run", "--last")
	var last run.Result
	if err := json.Unmarshal(decode(t, r.stdout).Data, &last); err != nil {
		t.Fatal(err)
	}
	if r.code != ExitOK || last.Status != run.StatusFailed || last.Error == nil || last.Error.Code != errs.CodeGameMissing {
		t.Errorf("last: code %d, result %+v", r.code, last)
	}
}

func TestRunLastWithoutRuns(t *testing.T) {
	r := armcade(t, "--json", "run", "--last")
	if d := decode(t, r.stdout); r.code != ExitError || d.Error == nil || d.Error.Code != errs.CodeNotFound {
		t.Errorf("got code %d, envelope %+v", r.code, d)
	}
}

func TestRunArgs(t *testing.T) {
	for _, args := range [][]string{{"run"}, {"run", "--last", "/x.nsp"}, {"run", "/a.nsp", "/b.nsp"}} {
		if r := armcade(t, args...); r.code != ExitUsage {
			t.Errorf("%v: got code %d, want %d", args, r.code, ExitUsage)
		}
	}
}

func TestRunLastToleratesAFailureWithoutError(t *testing.T) {
	dirs := testDirs(t)
	if err := os.MkdirAll(dirs.Logs(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirs.Logs(), "last-run.json"), []byte(`{"path":"/x.nsp","ok":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := runIn(t, dirs, "run", "--last"); r.code != ExitOK || !strings.Contains(r.stdout, "unknown error") {
		t.Errorf("got code %d, stdout %q", r.code, r.stdout)
	}
}

// gameCubeGame writes a GameCube disc, which Dolphin runs.
func gameCubeGame(t *testing.T) string {
	t.Helper()
	game := filepath.Join(t.TempDir(), "Luigi's Mansion (Europe).iso")
	write(t, game, string(systemstest.Disc("GLMP01", false)))
	return game
}

// shownEmulator is the emulator games show says runs game, and why.
func shownEmulator(t *testing.T, env *Env, game string) (string, choices.Source) {
	t.Helper()
	var g gameShowOutput
	if err := json.Unmarshal(decode(t, runEnv(t, env, nil, "--json", "games", "show", game).stdout).Data, &g); err != nil {
		t.Fatal(err)
	}
	return g.Emulator, g.EmulatorChoice
}

func TestRunWithAnExternalBuildDownloadsNothing(t *testing.T) {
	env := systemDolphinEnv(t) // offline: a download fails
	cmd := &cobra.Command{}
	cmd.SetContext(t.Context())
	runner, err := newRunner(cmd, env)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := runner.Plan(gameCubeGame(t))
	if err != nil || plan.Emulator != "dolphin-system" {
		t.Fatalf("got %+v, %v; want dolphin-system", plan, err)
	}
	statuses := emulatorsList(t, runEnv(t, env, nil, "--json", "emulators", "list"))
	downloaded := func(s emulators.Status) bool { return s.Installed && s.Install != catalog.InstallTypeSystem }
	if i := slices.IndexFunc(statuses, downloaded); i >= 0 {
		t.Errorf("installed %s", statuses[i].ID)
	}
}

func TestInstallingArmcadesBuildTakesOver(t *testing.T) {
	env := systemDolphinEnv(t)
	game := gameCubeGame(t)
	if got, _ := shownEmulator(t, env, game); got != "dolphin-system" {
		t.Fatalf("before: %q, want dolphin-system", got)
	}
	self, err := os.Executable() // an ELF for this machine's architecture
	if err != nil {
		t.Fatal(err)
	}
	if r := runEnv(t, env, nil, "emulators", "install", "dolphin", "--from", self, "--version", "2512"); r.code != ExitOK {
		t.Fatalf("install: code %d, stderr %q", r.code, r.stderr)
	}
	if got, source := shownEmulator(t, env, game); got != "dolphin" || source != choices.SourceDefault {
		t.Errorf("after: %q (%s), want dolphin (default)", got, source)
	}
}

func TestChoiceOfAGoneBuildIsSkipped(t *testing.T) {
	env := systemDolphinEnv(t)
	if r := runEnv(t, env, nil, "systems", "use", "gc", "dolphin-system"); r.code != ExitOK {
		t.Fatalf("systems use: code %d, stderr %q", r.code, r.stderr)
	}
	env.LookPath = nil // uninstalled
	if got, source := shownEmulator(t, env, gameCubeGame(t)); got != "dolphin" || source != choices.SourceDefault {
		t.Errorf("got %q (%s), want dolphin (default)", got, source)
	}
}

// A build installed outside armcade is set up before its first run in its own config, where it reads it: a Flatpak
// removed with its data and installed again is set up again.
func TestRunPreparesTheBuildThatRuns(t *testing.T) {
	env := systemDolphinEnv(t)
	flatpak := withFlatpak(t, env, "dolphin-flatpak", "dolphin", "org.DolphinEmu.dolphin-emu")
	game := gameCubeGame(t)
	if r := runEnv(t, env, nil, "games", "use", game, "dolphin-flatpak"); r.code != ExitOK {
		t.Fatalf("games use: %q", r.stderr)
	}
	controller := func(emulator string) string {
		t.Helper()
		return configValue(t, runEnv(t, env, nil, "--json", "config", "get", "--emulator", emulator, "controller")).Value
	}
	for i := range 2 {
		cmd := &cobra.Command{}
		cmd.SetContext(t.Context())
		runner, err := newRunner(cmd, env)
		if err != nil {
			t.Fatal(err)
		}
		var started []string
		runner.Exec = func(_ string, argv, _ []string) error { started = argv; return nil }
		if err := runner.Run(game); err != nil || len(started) == 0 {
			t.Fatalf("run %d: %v, started %v", i, err, started)
		}
		if got := controller("dolphin-flatpak"); got != "steam" || !exists(filepath.Join(flatpak.Config, ".armcade-adopted")) {
			t.Errorf("run %d: the Flatpak's controller %q, want steam and its config marked adopted", i, got)
		}
		if got := controller("dolphin"); got != "" { // the system's Dolphin, armcade's config: it did not run
			t.Errorf("run %d: the system Dolphin's controller %q, want it untouched", i, got)
		}
		if err := os.RemoveAll(filepath.Dir(flatpak.Config)); err != nil { // the Flatpak removed with its data
			t.Fatal(err)
		}
	}
}
