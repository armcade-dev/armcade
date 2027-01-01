package emulators

import (
	"errors"
	"maps"
	"os"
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
func TestPeanutsNativeSetsItsOwnOptions(t *testing.T) {
	home := Home{Config: t.TempDir()}
	dir := filepath.Join(home.Config, "peanutsnative")
	set := map[string]string{config.AsyncShaders: "off", peanutsFixFlashing: "on"}
	for _, c := range []struct {
		at   Place
		file string
	}{{Place{}, "settings.env"}, {Place{Game: "switch:" + dreadID}, dreadID + ".env"}} {
		if err := (PeanutsNative{}).ApplySettings(home, c.at, set); err != nil {
			t.Fatal(err)
		}
		if data, _ := os.ReadFile(filepath.Join(dir, c.file)); string(data) != "DM_VK_PSO_ASYNC=0\nDM_VK_TU_FLUSHALL=1\n" {
			t.Errorf("%s:\n%s", c.file, data)
		}
		if got, _ := (PeanutsNative{}).ReadSettings(home, c.at); !maps.Equal(got, set) {
			t.Errorf("%s read back as %v, want %v", c.file, got, set)
		}
	}
	// Banana Native's launcher does not read the one and was not tried with the other
	for _, s := range (BananaNative{}).Settings() {
		if _, ok := set[s.Key]; ok {
			t.Errorf("Banana Native offers %s", s.Key)
		}
	}
}

func TestPeanutsNativeGameDefaultsAreValuesItOffers(t *testing.T) {
	for game, defaults := range peanutsGames {
		if _, err := peanutsNative.file(t.TempDir(), game, ""); err != nil {
			t.Error(err)
		}
		for key, value := range defaults {
			i := slices.IndexFunc(peanutsNative.options(), func(o bananaOption) bool { return o.setting == key })
			if i < 0 || peanutsNative.options()[i].values[value] == "" {
				t.Errorf("%s: %s=%s is not offered", game, key, value)
			}
		}
	}
}

// With one console every setting is the emulator's, and a game's: one without a level is never shown.
func TestPeanutsNativeSettingsHaveLevels(t *testing.T) {
	want := []config.Scope{config.ScopeEmulator, config.ScopeGame}
	for _, s := range (PeanutsNative{}).Settings() {
		if !slices.Equal(s.Scopes, want) {
			t.Errorf("%s: scopes %v, want %v", s.Key, s.Scopes, want)
		}
	}
}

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

// packaged makes the fixture's game a package, as dumps are named, with prod.keys where Eden has them.
func (f bananaFixture) packaged() bananaFixture {
	f.game.Path = filepath.Join(filepath.Dir(f.game.Path), "Metroid Dread.nsp")
	f.game.Format, f.game.Version = systems.FormatNSP, nil
	f.write(f.game.Path, "12345", 0o600)
	f.write(filepath.Join(f.home.Data, "eden", "keys", "prod.keys"), "", 0o600)
	return f
}

// extra is an update or DLC file beside the fixture's game.
func (f bananaFixture) extra(name string, kind systems.Kind, format systems.Format, identity string, version int) systems.File {
	x := systems.File{Path: filepath.Join(filepath.Dir(f.game.Path), name), Kind: kind, Format: format, Identity: identity}
	if version >= 0 {
		x.Version = &version
	}
	f.write(x.Path, "123", 0o600)
	return x
}

func TestPeanutsNativePreparesAPackageWithItsUpdateDLCAndKeys(t *testing.T) {
	f := peanutsFixture(t).packaged()
	const dlcID = "switch:010093801237D001"
	update := f.extra("update.nsp", systems.KindUpdate, systems.FormatNSP, "", 327680)
	unknown := f.extra("unknown.nsz", systems.KindUpdate, systems.FormatNSZ, "", -1)
	dlc := f.extra("dlc.nsp", systems.KindDLC, systems.FormatNSP, dlcID, 0)
	r := f.request()
	r.Environ = append(r.Environ, "PN_PACKS=/elsewhere", "NX_KEYS=/elsewhere")
	r.Extras = func() ([]systems.File, error) {
		return []systems.File{
			f.extra("newer.nsp", systems.KindUpdate, systems.FormatNSP, "", 393216), // the AppImage would take it
			update, unknown, dlc,
			f.extra("copy.nsp", systems.KindDLC, systems.FormatNSP, dlcID, 0),
			f.extra("dlc.nup", systems.KindDLC, systems.FormatNUP, "switch:010093801237D002", 0),
		}, nil
	}
	p, err := PeanutsNative{}.Preparation(r)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{f.exe, "--prepare", f.game.Path, update.Path, unknown.Path, dlc.Path}
	if !slices.Equal(p.Args, want) {
		t.Errorf("args %q, want %q", p.Args, want)
	}
	for _, kv := range []string{"NX_KEYS=" + filepath.Join(f.home.Data, "eden", "keys", "prod.keys"),
		"PN_NUP_DIR=" + filepath.Join(f.home.User, "Games", "PeanutsNative"),
		"PN_PACKS=" + filepath.Join(f.home.User, "Games", "PeanutsNative", "packs")} {
		key, _, _ := strings.Cut(kv, "=")
		if got := slices.DeleteFunc(slices.Clone(p.Env), func(e string) bool { return !strings.HasPrefix(e, key+"=") }); !slices.Equal(got, []string{kv}) {
			t.Errorf("env %q, want %q alone", got, kv)
		}
	}
	if p.Logged != PrepareStepImport || p.Room != 8<<30+5+3+2*3+3 {
		t.Errorf("first step %q, room %d", p.Logged, p.Room)
	}
}

func TestPeanutsNativeAsksForTheKeysOnlyToPrepareAPackage(t *testing.T) {
	f := peanutsFixture(t)
	if got := f.peanutsProblems(); len(got) != 1 || got[0].Code != errs.CodeGameNotPrepared {
		t.Errorf("a NUP file: got %v, want game_not_prepared alone", got)
	}
	f = f.packaged()
	if err := os.Remove(filepath.Join(f.home.Data, "eden", "keys", "prod.keys")); err != nil {
		t.Fatal(err)
	}
	got := f.peanutsProblems()
	if len(got) != 2 || got[0].Code != errs.CodeSystemFilesMissing || got[1].Code != errs.CodeGameNotPrepared {
		t.Errorf("a package: got %v, want system_files_missing and game_not_prepared", got)
	}
	if _, err := (PeanutsNative{}).Preparation(f.request()); errs.CodeOf(err) != errs.CodeSystemFilesMissing {
		t.Errorf("preparation: got %v, want system_files_missing", err)
	}
	given := filepath.Join(t.TempDir(), "my.keys")
	f.write(given, "", 0o600)
	if err := (PeanutsNative{}).InstallSystemFile(f.home, SwitchProdKeys, given); err != nil {
		t.Fatal(err)
	}
	if got := f.peanutsProblems(); len(got) != 1 || got[0].Code != errs.CodeGameNotPrepared {
		t.Errorf("keys given: got %v, want game_not_prepared alone", got)
	}
}

// A package is played with the NUP file made of it, which the AppImage finds by its own note.
func TestPeanutsNativePlaysAPackageByItsImportedFile(t *testing.T) {
	f := peanutsFixture(t).packaged()
	f.dreadPack("327680")
	made := filepath.Join(f.home.User, "Games", "PeanutsNative", "Metroid Dread ["+dreadID+"][v327680].nup")
	f.write(filepath.Join(f.home.Config, "peanutsnative", dreadID+".nup"), made+"\n", 0o600)
	if got := f.peanutsProblems(); len(got) != 1 || got[0].Code != errs.CodeGameNotPrepared {
		t.Errorf("the NUP file deleted: got %v, want game_not_prepared", got)
	}
	f.write(made, "", 0o600)
	if got := f.peanutsProblems(); len(got) != 0 {
		t.Errorf("got %v, want none", got)
	}
	cmd := PeanutsNative{}.Command(LaunchRequest{Executable: f.exe, Game: f.game.Path, Format: f.game.Format,
		Identity: f.game.Identity, Home: f.home})
	if want := []string{f.exe, filepath.Join(filepath.Dir(made), "packs", dreadID)}; !slices.Equal(cmd.Args, want) {
		t.Errorf("args %q, want %q", cmd.Args, want)
	}

	if slices.Contains(PeanutsNative{}.GeneratedFiles(f.home, f.game), made) {
		t.Error("a NUP file not known to be made from a package is among the generated")
	}
	f.write(filepath.Join(f.home.Data, "peanutsnative", "packer", dreadID+".inputs"), "x", 0o600)
	if !slices.Contains(PeanutsNative{}.GeneratedFiles(f.home, f.game), made) {
		t.Error("the NUP file made from the package is not among the generated")
	}
	nup := f.game
	nup.Format = systems.FormatNUP
	if slices.Contains(PeanutsNative{}.GeneratedFiles(f.home, nup), made) {
		t.Error("a NUP game would be deleted as generated from itself")
	}
}

// The AppImage reads a package's version before importing it, and says it in its log.
func TestPeanutsNativeTellsTheVersionAPackageLacks(t *testing.T) {
	f := peanutsFixture(t).packaged()
	p, err := PeanutsNative{}.Preparation(f.request())
	if err != nil {
		t.Fatal(err)
	}
	f.write(p.Log, "probing the inputs\nprofile "+dreadID+" has no build for update v0 (the profile supports: v327680 "+
		"(2.1.0)); pass --any-version to pack it anyway\n", 0o600)
	got := p.Result(PrepareOutcome{Exit: errors.New("exit status 1"), Logged: true})
	if got == nil || got.Code != errs.CodeGameVersionUnsupported || got.Params["version"] != 0 {
		t.Fatalf("got %v, want game_version_unsupported of version 0", got)
	}
	if v, ok := got.Params["versions"].([]string); !ok || !slices.Equal(v, []string{"2.1.0"}) {
		t.Errorf("versions %v, want 2.1.0", got.Params["versions"])
	}
}

func TestPeanutsNativeLogOfAnImport(t *testing.T) {
	log := bananaLog{importing: true}
	for _, tt := range []struct {
		line string
		want PrepareProgress
		ok   bool
	}{
		{"  [   0.0s] probe                              0 / 0 MiB", PrepareProgress{}, false},
		{"  [   0.9s] update/327680/romfs             1000 / 4000 MiB  ", PrepareProgress{PrepareStepImport, 0.25}, true},
		{"  main: rewriting /g/Dread.nup:update/327680/exefs/main", PrepareProgress{Step: PrepareStepCode}, true},
		{"  sdk: rewriting /g/Dread.nup:update/327680/exefs/sdk", PrepareProgress{}, false},
		{"progress 505 1010 translate", PrepareProgress{PrepareStepShaders, 0.5}, true},
	} {
		if got, ok := log.line(tt.line); got != tt.want || ok != tt.ok {
			t.Errorf("%q: got %v, %v; want %v, %v", tt.line, got, ok, tt.want, tt.ok)
		}
	}
}

func TestBananaNativeTakesNUPFilesAloneAndNoKeys(t *testing.T) {
	if got := (BananaNative{}).Formats(); !slices.Equal(got, []systems.Format{systems.FormatNUP}) {
		t.Errorf("formats %v", got)
	}
	if _, ok := Emulator(BananaNative{}).(SystemFilesUser); ok {
		t.Error("it asks for system files")
	}
}
