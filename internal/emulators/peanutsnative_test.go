package emulators

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/systems"
)

const dreadID = "010093801237C000"

// peanutsFixture is a bananaFixture with Metroid Dread 2.1.0, and a Peanuts Native installed that runs that version.
func peanutsFixture(t *testing.T) bananaFixture {
	t.Helper()
	f := newBananaFixture(t)
	f.home.Data = filepath.Join(f.home.User, ".local", "share")
	f.home.Config = filepath.Join(f.home.User, ".config")
	version := 327680
	f.game = systems.File{Path: filepath.Join(t.TempDir(), "Dread ["+dreadID+"][v327680].nup"), System: systems.SwitchID,
		Format: systems.FormatNUP, Identity: "switch:" + dreadID, Version: &version}
	f.host(dreadID, 0o700)
	f.versions(dreadID + "\t327680\t2.1.0\tMetroid Dread")
	return f
}

// versions writes the build's list of games with row.
func (f bananaFixture) versions(row string) {
	f.write(filepath.Join(filepath.Dir(f.exe), "usr", "share", "peanutsnative", "games.tsv"),
		"# title_id\tversions\tdisplay_versions\tname\n"+row+"\n", 0o600)
}

// dreadPack writes the pack of the fixture's game, of version.
func (f bananaFixture) dreadPack(version string) {
	f.write(filepath.Join(f.home.User, "Games", "PeanutsNative", "packs", dreadID, "pack.tsv"),
		"title_id\t"+dreadID+"\nversion\t"+version+"\n", 0o600)
}

func (f bananaFixture) peanutsProblems() []*errs.Error {
	f.t.Helper()
	problems, err := PeanutsNative{}.GameProblems(f.t.Context(), f.game, f.home, f.exe)
	if err != nil {
		f.t.Fatal(err)
	}
	return problems
}

func TestPeanutsNativeRunsAGameFromItsOwnPacks(t *testing.T) {
	f := peanutsFixture(t)
	if got := f.peanutsProblems(); len(got) != 1 || got[0].Code != errs.CodeGameNotPrepared {
		t.Errorf("no pack: got %v, want game_not_prepared", got)
	}
	f.dreadPack("327680")
	if got := f.peanutsProblems(); len(got) != 0 {
		t.Errorf("prepared: got %v, want none", got)
	}
	cmd := PeanutsNative{}.Command(LaunchRequest{Executable: f.exe, Game: f.game.Path, Identity: f.game.Identity, Home: f.home})
	want := []string{f.exe, filepath.Join(f.home.User, "Games", "PeanutsNative", "packs", dreadID), f.game.Path}
	if !slices.Equal(cmd.Args, want) {
		t.Errorf("args %q, want %q", cmd.Args, want)
	}
}

// Most games run in one version alone: another is said before minutes of preparing, and instead of asking for it.
func TestPeanutsNativeReportsAVersionItDoesNotRun(t *testing.T) {
	f := peanutsFixture(t)
	base := 0
	f.game.Version = &base
	got := f.peanutsProblems()
	if len(got) != 1 || got[0].Code != errs.CodeGameVersionUnsupported {
		t.Fatalf("got %v, want game_version_unsupported alone", got)
	}
	if v, ok := got[0].Params["versions"].([]string); !ok || !slices.Equal(v, []string{"2.1.0"}) || got[0].Params["version"] != 0 {
		t.Errorf("params %v", got[0].Params)
	}
	if _, err := (PeanutsNative{}).Preparation(f.request()); errs.CodeOf(err) != errs.CodeGameVersionUnsupported {
		t.Errorf("preparation: got %v, want game_version_unsupported", err)
	}
}

func TestPeanutsNativeVersionsOfAGame(t *testing.T) {
	for row, want := range map[string][]gameVersion{
		dreadID + "\t0,327680\t1.0.0,2.1.0\tMetroid Dread\tlater column": {{0, "1.0.0"}, {327680, "2.1.0"}},
		dreadID + "\t0,65536\t1.0.0,?\tMetroid Dread":                    {{0, "1.0.0"}, {65536, "v65536"}},
		dreadID + "\t65536":                                {{65536, "v65536"}},
		dreadID + "\tnewest\t1.0.0\tMetroid Dread":         nil, // a list of another shape: not judged
		"0100152000022000\t1507328\t3.0.5\tMario Kart 8 D": nil,
	} {
		f := peanutsFixture(t)
		f.versions(row)
		if got := peanutsNative.gameVersions(f.exe, dreadID); !slices.Equal(got, want) {
			t.Errorf("%q: got %v, want %v", row, got, want)
		}
	}
}

// All that preparing needs is in the AppImage: no step downloads tools.
func TestPeanutsNativeDescribesItsPreparation(t *testing.T) {
	f := peanutsFixture(t)
	p, err := PeanutsNative{}.Preparation(f.request())
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{f.exe, "--prepare", f.game.Path}; !slices.Equal(p.Args, want) {
		t.Errorf("args %q, want %q", p.Args, want)
	}
	if p.Log != filepath.Join(f.home.Data, "peanutsnative", "packer", "prepare-"+dreadID+".log") || p.Unlogged != "" {
		t.Errorf("log %s, step before it %q", p.Log, p.Unlogged)
	}
	if p.Name != "Peanuts Native" || !strings.Contains(p.Final, "/Games/PeanutsNative/packs/") {
		t.Errorf("name %q, pack %s", p.Name, p.Final)
	}
}

func TestPeanutsNativeTellsItsPackerFromBananaNatives(t *testing.T) {
	const own = "/tmp/.mount_x/usr/share/peanutsnative/packer/src/scripts/"
	for arg, want := range map[string]bool{
		own + "peanuts_build.py": true,
		own + "pack_android.py":  true,
		"/home/u/.local/share/banananative/packer/src/scripts/pack_android.py": false,
	} {
		if got := (PeanutsNative{}).Rival([]string{"python3", arg}); got != want {
			t.Errorf("%s: %v, want %v", arg, got, want)
		}
	}
}

// Its launcher reads no file of the console: console_mode is the emulator's.
func TestPeanutsNativeKeepsItsSettingsInOneFile(t *testing.T) {
	f := peanutsFixture(t)
	at := Place{System: systems.SwitchID}
	if err := (PeanutsNative{}).ApplySettings(f.home, at, map[string]string{config.ConsoleMode: "docked"}); err != nil {
		t.Fatal(err)
	}
	got, err := PeanutsNative{}.ReadSettings(f.home, Place{})
	if err != nil || got[config.ConsoleMode] != "docked" {
		t.Errorf("got %v, %v; want docked", got, err)
	}
	if left, _ := filepath.Glob(filepath.Join(f.home.Config, "peanutsnative", "*")); len(left) != 1 || filepath.Base(left[0]) != "settings.env" {
		t.Errorf("files %q, want settings.env alone", left)
	}
}

// Both read .nup files: they stay Banana Native's until the user chooses, also with Peanuts Native installed.
func TestNUPFilesStayBananaNativesByDefault(t *testing.T) {
	c, err := catalog.Embedded{}.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	builds := NewBuilds(c, Finder{})
	for _, installed := range []map[string]bool{nil, {"banana-native": true, "peanuts-native": true}} {
		game := systems.File{System: systems.SwitchID, Format: systems.FormatNUP}
		if b, ok := builds.DefaultFor(game, platform.ARM64, installed); !ok || b.ID != "banana-native" {
			t.Errorf("installed %v: got %q, want banana-native", installed, b.ID)
		}
	}
}
