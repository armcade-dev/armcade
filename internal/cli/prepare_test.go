package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

// bananaDevice is a device Banana Native is built for, whatever the test's arch, so the build can be installed from
// the test binary.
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
	banana := c.Emulators["banana-native"]
	banana.Install.Origins = []catalog.Origin{{Type: catalog.OriginTypeForgejo, URL: "https://git.example", Repo: "x/y",
		Files: map[platform.Arch]*regexp.Regexp{env.Arch: regexp.MustCompile("x")}}}
	c.Emulators["banana-native"] = banana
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
	self, err := os.Executable()
	if err != nil {
		d.t.Fatal(err)
	}
	if r, out := d.run("emulators", "install", "banana-native", "--from", self, "--version", "v1"); !out.OK {
		d.t.Fatalf("install: %s", r.stdout)
	}
	builds, err := d.env.builds(d.t.Context())
	if err != nil {
		d.t.Fatal(err)
	}
	b, _ := builds.Find("banana-native")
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

const (
	wonderName = "Super Mario Bros. Wonder [010015100B514000][v0].nup"
	wonderHost = "010015100B514000"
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
		want := e.ID != "banana-native"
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
	if got := shown(game); !slices.Equal(got, []string{"banana-native"}) {
		t.Errorf("a NUP file: got %v, want banana-native alone", got)
	}
	if got := shown(nsp); len(got) == 0 || slices.Contains(got, "banana-native") || !slices.Contains(got, "eden") {
		t.Errorf("a package: got %v, want Eden's builds and no banana-native", got)
	}
}
