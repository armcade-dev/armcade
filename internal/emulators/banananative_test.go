package emulators

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

// A game's file format picks among the emulators of its system: Eden reads no NUP file, Banana Native nothing else.
func TestTheDefaultReadsTheGamesFormat(t *testing.T) {
	c, err := catalog.Embedded{}.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	builds := NewBuilds(c, Finder{})
	tests := []struct {
		system    systems.ID
		format    systems.Format
		arch      platform.Arch
		installed map[string]bool
		want      string // "" for none
	}{
		{systems.SwitchID, systems.FormatNSP, platform.ARM64, nil, "eden"},
		{systems.SwitchID, systems.FormatXCZ, platform.AMD64, nil, "eden"},
		{systems.SwitchID, systems.FormatNUP, platform.ARM64, nil, "banana-native"},
		{systems.Switch2ID, systems.FormatNUP, platform.ARM64, nil, "banana-native"},
		{systems.SwitchID, systems.FormatNUP, platform.AMD64, nil, ""}, // Banana Native is aarch64 alone
		// An installed build that does not read the format stays out of its way.
		{systems.SwitchID, systems.FormatNUP, platform.ARM64, map[string]bool{"eden-nightly": true}, "banana-native"},
		{systems.SwitchID, systems.FormatNSP, platform.ARM64, map[string]bool{"banana-native": true}, "eden"},
		// A file of a system that gives no format is read by whatever runs the system.
		{systems.GameCubeID, "", platform.ARM64, nil, "dolphin"},
	}
	for _, tt := range tests {
		b, ok := builds.DefaultFor(systems.File{System: tt.system, Format: tt.format}, tt.arch, tt.installed)
		if b.ID != tt.want || ok != (tt.want != "") {
			t.Errorf("%s in %s on %s, installed %v: got %q, %v; want %q", tt.system, tt.format, tt.arch, tt.installed,
				b.ID, ok, tt.want)
		}
	}
}

// stranded is the format build would leave to another emulator as the choice of the whole system, on aarch64 with
// the embedded catalog; "" for none.
func stranded(t *testing.T, build string, system systems.ID) systems.Format {
	t.Helper()
	c, err := catalog.Embedded{}.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	builds := NewBuilds(c, Finder{})
	b, ok := builds.Find(build)
	if !ok {
		t.Fatalf("no build %s", build)
	}
	f, _ := builds.Stranded(b, system, platform.ARM64, nil)
	return f
}

// Banana Native reads none of the packages and cards Eden, the Switch's default, reads.
func TestAnEmulatorThatDoesNotReadWhatTheDefaultReadsStrandsAFormat(t *testing.T) {
	if got := stranded(t, "banana-native", systems.SwitchID); got != systems.FormatNSP {
		t.Errorf("got %q, want nsp", got)
	}
}

// A NUP file is not Eden's to read: another build of Eden leaves it where it was.
func TestAnEmulatorThatReadsWhatTheDefaultReadsStrandsNone(t *testing.T) {
	if got := stranded(t, "eden-nightly", systems.SwitchID); got != "" {
		t.Errorf("got %q, want none", got)
	}
}

func TestTheDefaultItselfStrandsNone(t *testing.T) {
	if got := stranded(t, "banana-native", systems.Switch2ID); got != "" {
		t.Errorf("got %q, want none", got)
	}
}

func TestBananaNativeCommand(t *testing.T) {
	r := LaunchRequest{Executable: "/emus/banana-native/v1/AppRun", Game: "/roms/Wonder [010015100B514000].nup",
		Identity: "switch:010015100B514000", Home: Home{User: "/home/armada"}}
	cmd := BananaNative{}.Command(r)
	wantArgs := []string{r.Executable, "/home/armada/Games/BananaNative/packs/010015100B514000", r.Game}
	wantEnv := []string{"APPDIR=/emus/banana-native/v1", "APPIMAGE=" + r.Executable}
	if !slices.Equal(cmd.Args, wantArgs) || !slices.Equal(cmd.Env, wantEnv) {
		t.Errorf("got %q, env %q; want %q, env %q", cmd.Args, cmd.Env, wantArgs, wantEnv)
	}
}

// bananaFixture is a home and an installed build's AppRun, with what each test puts in them.
type bananaFixture struct {
	t    *testing.T
	home Home
	exe  string
	game systems.File
}

const wonderID = "010015100B514000"

func newBananaFixture(t *testing.T) bananaFixture {
	t.Helper()
	root := t.TempDir()
	return bananaFixture{t: t, home: Home{User: filepath.Join(root, "home")}, exe: filepath.Join(root, "app", "AppRun"),
		game: systems.File{Path: "/roms/Wonder.nup", System: systems.SwitchID, Format: systems.FormatNUP,
			Identity: "switch:" + wonderID}}
}

func (f bananaFixture) write(path, content string, mode os.FileMode) {
	f.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		f.t.Fatal(err)
	}
}

// pack writes the pack of the fixture's game with packTSV as its pack.tsv.
func (f bananaFixture) pack(packTSV string) {
	f.write(filepath.Join(f.home.User, "Games", "BananaNative", "packs", wonderID, "pack.tsv"), packTSV, 0o600)
}

// prepare writes the game's pack as the AppImage does; host gives the build a host for title, mode its file mode.
func (f bananaFixture) prepare() {
	f.pack("format\t1\ntitle_id\t" + wonderID + "\nname\tSuper Mario Bros. Wonder\nversion\t0\n")
}

func (f bananaFixture) host(title string, mode os.FileMode) {
	f.write(filepath.Join(filepath.Dir(f.exe), "usr", "bin", "nxhost_"+title), "", mode)
}

// codes are the codes of the game's problems, with the build installed or not.
func (f bananaFixture) codes(installed bool) []errs.Code {
	f.t.Helper()
	exe := ""
	if installed {
		exe = f.exe
	}
	problems, err := BananaNative{}.GameProblems(f.t.Context(), f.game, f.home, exe)
	if err != nil {
		f.t.Fatal(err)
	}
	out := make([]errs.Code, len(problems))
	for i, p := range problems {
		out[i] = p.Code
	}
	return out
}

func TestBananaNativeReportsAGameNotPrepared(t *testing.T) {
	f := newBananaFixture(t)
	f.host(wonderID, 0o700)
	if got := f.codes(true); !slices.Equal(got, []errs.Code{errs.CodeGameNotPrepared}) {
		t.Errorf("got %v, want game_not_prepared", got)
	}
}

func TestBananaNativeReportsAGameTheBuildHasNoHostFor(t *testing.T) {
	f := newBananaFixture(t)
	f.prepare()
	if got := f.codes(true); !slices.Equal(got, []errs.Code{errs.CodeGameUnsupported}) {
		t.Errorf("got %v, want game_unsupported", got)
	}
}

// The AppImage runs a host only when it may be executed.
func TestBananaNativeReportsAHostThatIsNotExecutable(t *testing.T) {
	f := newBananaFixture(t)
	f.prepare()
	f.host(wonderID, 0o600)
	if got := f.codes(true); !slices.Equal(got, []errs.Code{errs.CodeGameUnsupported}) {
		t.Errorf("got %v, want game_unsupported", got)
	}
}

// Whether a build runs the game is known only once it is installed: until then only the pack is asked for.
func TestBananaNativeDoesNotJudgeABuildNotInstalled(t *testing.T) {
	f := newBananaFixture(t)
	f.prepare()
	if got := f.codes(false); len(got) != 0 {
		t.Errorf("got %v, want none", got)
	}
}

func TestBananaNativeRunsAGamePreparedThatItHasAHostFor(t *testing.T) {
	f := newBananaFixture(t)
	f.prepare()
	f.host(wonderID, 0o700)
	if got := f.codes(true); len(got) != 0 {
		t.Errorf("got %v, want none", got)
	}
}

// The AppImage picks the host by the title the pack names, not by the folder the pack is in.
func TestBananaNativeReportsAPackOfAnotherTitle(t *testing.T) {
	f := newBananaFixture(t)
	f.pack("title_id\t0100152000022000\n")
	f.host(wonderID, 0o700)
	if got := f.codes(true); !slices.Equal(got, []errs.Code{errs.CodeGameNotPrepared}) {
		t.Errorf("got %v, want game_not_prepared", got)
	}
}

func TestBananaNativeReportsAPackThatNamesNoTitle(t *testing.T) {
	f := newBananaFixture(t)
	f.pack("format\t1\nname\tSuper Mario Bros. Wonder\n")
	f.host(wonderID, 0o700)
	if got := f.codes(true); !slices.Equal(got, []errs.Code{errs.CodeGameNotPrepared}) {
		t.Errorf("got %v, want game_not_prepared", got)
	}
}

// source writes what the build says of itself: the version of the shaders it plays.
func (f bananaFixture) source(chain string) {
	f.write(filepath.Join(filepath.Dir(f.exe), "usr", "share", "banananative", "source"),
		"commit 3b3805f\nversion r0.4.0-preview\nchain "+chain+"\nabi 33cfc5a2bc13\n", 0o600)
}

const wonderPack = "format\t1\ntitle_id\t" + wonderID + "\nversion\t0\nshaders\tshaders/v-20511c5d0b50/dmsh_vk.lib\n"

// An updated game file needs its pack made again: the pack holds the code of the version it was made from.
func TestBananaNativeReportsAPackOfAnotherVersionOfTheGame(t *testing.T) {
	f := newBananaFixture(t)
	f.pack(wonderPack)
	f.host(wonderID, 0o700)
	updated := 65536
	f.game.Version = &updated
	if got := f.codes(false); !slices.Equal(got, []errs.Code{errs.CodeGameNotPrepared}) {
		t.Errorf("got %v, want game_not_prepared", got)
	}
	same := 0
	f.game.Version = &same
	if got := f.codes(true); len(got) != 0 {
		t.Errorf("the version the pack was made from: got %v, want none", got)
	}
}

// The packer writes the newest update's version, 0 for a base whatever version it carries (Kirby and the Forgotten
// Land: Switch 2 Edition, a base of version 65536): only an update in the file makes a pack of version 0 out of date.
func TestBananaNativeComparesThePackWithTheUpdatesOfTheFile(t *testing.T) {
	const id = 0x0400AB0012345000
	const base, update, addon = 0, 1, 2
	type pkg = systemstest.NUPPackage
	tests := []struct {
		name     string
		packages []pkg
		version  int // the game's, as systems reads it from the file
		want     []errs.Code
	}{
		{"a base that carries a version", []pkg{{TitleID: id, Version: 65536, Kind: base}}, 65536, nil},
		{"and an add-on", []pkg{{TitleID: id, Version: 65536, Kind: base},
			{TitleID: id + 0x1001, Version: 131072, Kind: addon}}, 65536, nil},
		// The packer takes every update of the file, whatever its title.
		{"an update of another title", []pkg{{TitleID: id, Version: 65536, Kind: base},
			{TitleID: id + 0x10000, Version: 65536, Kind: update}}, 65536, []errs.Code{errs.CodeGameNotPrepared}},
		{"a base and an update", []pkg{{TitleID: id, Kind: base}, {TitleID: id, Version: 65536, Kind: update}}, 65536,
			[]errs.Code{errs.CodeGameNotPrepared}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newBananaFixture(t)
			f.pack(wonderPack)
			f.host(wonderID, 0o700)
			f.game.Path = filepath.Join(t.TempDir(), "game.nup")
			if err := os.WriteFile(f.game.Path, systemstest.NUP(tt.packages...), 0o600); err != nil {
				t.Fatal(err)
			}
			f.game.Version = &tt.version
			if got := f.codes(true); !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

// The packer also takes the updates in the files beside the game's: such a pack is of a newer version than the
// file, and preparing again would make the same one.
func TestBananaNativeRunsAPackOfANewerVersionThanTheFile(t *testing.T) {
	f := newBananaFixture(t)
	f.pack(strings.Replace(wonderPack, "version\t0", "version\t65536", 1))
	f.host(wonderID, 0o700)
	base := 0
	f.game.Version = &base
	if got := f.codes(true); len(got) != 0 {
		t.Errorf("got %v, want none", got)
	}
}

// An updated build plays the shaders of its own version only.
func TestBananaNativeReportsAPackOfShadersTheBuildDoesNotPlay(t *testing.T) {
	f := newBananaFixture(t)
	f.pack(wonderPack)
	f.host(wonderID, 0o700)
	f.source("20511c5d0b50")
	if got := f.codes(true); len(got) != 0 {
		t.Errorf("the build's own shaders: got %v, want none", got)
	}
	f.source("0123456789ab")
	if got := f.codes(true); !slices.Equal(got, []errs.Code{errs.CodeGameNotPrepared}) {
		t.Errorf("got %v, want game_not_prepared", got)
	}
	if got := f.codes(false); len(got) != 0 {
		t.Errorf("no build installed to compare with: got %v, want none", got)
	}
}

// A pack that cannot be read is no pack: its game's problem, and no error that would end a listing of many.
func TestBananaNativeReportsAPackOutOfReachAsNotPrepared(t *testing.T) {
	f := newBananaFixture(t)
	f.host(wonderID, 0o700)
	f.write(filepath.Join(f.home.User, "Games", "BananaNative", "packs", wonderID), "a file where the pack goes", 0o600)
	if got := f.codes(true); !slices.Equal(got, []errs.Code{errs.CodeGameNotPrepared}) {
		t.Errorf("got %v, want game_not_prepared", got)
	}
}

// The host is asked for under the title as the pack writes it, which is the name the AppImage runs.
func TestBananaNativeAsksForTheHostOfTheTitleThePackNames(t *testing.T) {
	f := newBananaFixture(t)
	lower := strings.ToLower(wonderID)
	f.pack("title_id\t" + lower + "\n")
	f.host(lower, 0o700)
	if got := f.codes(true); len(got) != 0 {
		t.Errorf("got %v, want none", got)
	}
}
