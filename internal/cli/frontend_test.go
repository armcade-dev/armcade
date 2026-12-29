package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/choices"
	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/emulators/emulatorstest"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

// buildbot is a fake upstream of RetroArch: its AppImage on a forge and the libretro buildbot, recording what is
// downloaded.
type buildbot struct {
	srv   *httptest.Server
	mux   *http.ServeMux
	mu    sync.Mutex
	got   []string
	index string            // the buildbot's .index-extended
	cores map[string][]byte // its zips, by name
	// releases are hakuX-lr's, newest first, as GitHub lists them; its files are in cores too. listed counts the
	// times they were asked for, and down makes GitHub refuse.
	releases []string
	listed   int
	down     bool
}

func newBuildbot(t *testing.T) *buildbot {
	t.Helper()
	self, err := os.Executable() // an ELF for this machine's architecture
	if err != nil {
		t.Fatal(err)
	}
	b := &buildbot{mux: http.NewServeMux()}
	b.srv = httptest.NewServer(b.mux)
	t.Cleanup(b.srv.Close)
	b.mux.HandleFunc("GET /api/v1/repos/libretro/retroarch/releases/latest", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"tag_name": "v1", "assets": [{"name": "RetroArch.AppImage", "browser_download_url": %q}]}`,
			b.srv.URL+"/RetroArch.AppImage")
	})
	b.serve("/RetroArch.AppImage", func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, self) })
	for _, name := range []string{"assets", "info", "shaders_slang"} {
		zip := systemstest.Zip(map[string]string{name + "/file": name})
		b.serve("/assets/frontend/"+name+".zip", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(zip) })
	}
	arch := platform.Current()
	dir := "/nightly/linux/" + string(arch) + "/latest/"
	b.index = "2026-12-01 00000000 pcsx_rearmed_libretro.so.zip\n2026-12-04 00000000 swanstation_libretro.so.zip\n" +
		"2026-12-02 00000000 2048_libretro.so.zip\n"
	b.cores = map[string][]byte{}
	for _, core := range []string{"pcsx_rearmed", "swanstation", "2048"} {
		b.cores[core+"_libretro.so.zip"] = systemstest.Zip(map[string]string{
			emulators.CoreFile(core): string(emulatorstest.ELF(arch))})
	}
	b.mux.HandleFunc("GET "+dir+".index-extended", func(w http.ResponseWriter, _ *http.Request) {
		b.mu.Lock()
		defer b.mu.Unlock()
		_, _ = io.WriteString(w, b.index)
	})
	b.serve(dir+"{zip}", func(w http.ResponseWriter, r *http.Request) {
		b.mu.Lock()
		zip, ok := b.cores[r.PathValue("zip")]
		b.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(zip)
	})
	return b
}

// set changes what the buildbot publishes: its index, and the zip of a core.
func (b *buildbot) set(index, zip string, data []byte) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.index = index
	if zip != "" {
		b.cores[zip] = data
	}
}

// serve answers GET path with h, recording the download.
func (b *buildbot) serve(path string, h http.HandlerFunc) {
	b.mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
		b.mu.Lock()
		b.got = append(b.got, r.URL.Path)
		b.mu.Unlock()
		h(w, r)
	})
}

func (b *buildbot) downloads() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.got)
}

// env returns an environment whose catalog has two RetroArch builds from b, "retroarch" and "retroarch-nightly",
// and "eden", a build of another emulator.
func (b *buildbot) env(t *testing.T) *Env {
	t.Helper()
	env := testEnv(testDirs(t))
	env.HTTP, env.Buildbot, env.Releases = b.srv.Client(), b.srv.URL, b.srv.URL
	appImage := catalog.Install{Type: catalog.InstallTypeAppImage, Origins: []catalog.Origin{{Type: "forgejo",
		URL: b.srv.URL, Repo: "libretro/retroarch",
		Files: map[platform.Arch]*regexp.Regexp{env.Arch: regexp.MustCompile(`^RetroArch\.AppImage$`)}}}}
	env.Catalog = fixedCatalog{SchemaVersion: 1, Emulators: map[string]catalog.Entry{
		"retroarch":         {Adapter: "retroarch", Name: "RetroArch", Install: appImage},
		"retroarch-nightly": {Adapter: "retroarch", Name: "RetroArch (nightly)", Install: appImage},
		"eden":              {Adapter: "eden", Name: "Eden", Install: appImage},
	}}
	return env
}

// progressItems returns the items a job's --json output reports progress on, in order.
func progressItems(t *testing.T, stdout string) []string {
	t.Helper()
	items := []string{}
	for line := range strings.Lines(stdout) {
		var p progressLine
		if err := json.Unmarshal([]byte(line), &p); err != nil {
			t.Fatalf("not JSON: %q", line)
		}
		if p.Type == "progress" && !slices.Contains(items, p.Item) {
			items = append(items, p.Item)
		}
	}
	return items
}

// RetroArch's resources come with the first install of any of its builds, again when missing, never otherwise.
func TestEmulatorsInstallFetchesRetroArchsMissingResources(t *testing.T) {
	b := newBuildbot(t)
	env := b.env(t)
	all := []string{"retroarch/assets", "retroarch/info", "retroarch/shaders"}
	for _, step := range []struct {
		build string
		want  []string
	}{
		{"retroarch", append([]string{"retroarch"}, all...)},
		{"retroarch", []string{}},
		{"retroarch-nightly", []string{"retroarch-nightly"}}, // the program's resources: there already
		{"eden", []string{"eden"}},
	} {
		r := runEnv(t, env, nil, "--json", "emulators", "install", step.build)
		if got := progressItems(t, r.stdout); r.code != ExitOK || !slices.Equal(got, step.want) {
			t.Fatalf("install %s: code %d, progress of %v, want %v", step.build, r.code, got, step.want)
		}
	}
	assets := filepath.Join(env.Dirs.UserData, "retroarch", "assets")
	if data, _ := os.ReadFile(filepath.Join(assets, "assets", "file")); string(data) != "assets" {
		t.Errorf("want RetroArch's assets unpacked, got %q", data)
	}
	if err := os.RemoveAll(assets); err != nil {
		t.Fatal(err)
	}
	r := runEnv(t, env, nil, "--json", "emulators", "install", "retroarch")
	if got := progressItems(t, r.stdout); r.code != ExitOK || !slices.Equal(got, []string{"retroarch/assets"}) {
		t.Errorf("install after deleting them: code %d, progress of %v", r.code, got)
	}
	if got := b.downloads(); strings.Count(strings.Join(got, " "), "/assets.zip") != 2 || len(got) != 7 {
		t.Errorf("downloaded %v", got)
	}
}

func installed(t *testing.T, r result) installOutput {
	t.Helper()
	var out installOutput
	if err := json.Unmarshal(decode(t, lastLine(r.stdout)).Data, &out); err != nil || r.code != ExitOK {
		t.Fatalf("code %d, stdout %q", r.code, r.stdout)
	}
	return out
}

// Cores are RetroArch's, whichever build installs, updates or loads them.
func TestEmulatorsInstallACoreAndUpdateIt(t *testing.T) {
	b := newBuildbot(t)
	env := b.env(t)
	r := runEnv(t, env, nil, "--json", "emulators", "install", "retroarch", "--core", "swanstation", "--core", "2048")
	want := []string{"retroarch", "retroarch/assets", "retroarch/info", "retroarch/shaders", "retroarch/swanstation",
		"retroarch/2048"}
	if got := progressItems(t, r.stdout); !slices.Equal(got, want) {
		t.Errorf("progress of %v, want %v", got, want)
	}
	if out := installed(t, r); len(out.Cores) != 2 || out.Cores[0].ID != "swanstation" || out.Cores[0].Version != "2026-12-04" {
		t.Errorf("installed %+v", out)
	}
	r = runEnv(t, env, nil, "--json", "emulators", "install", "retroarch-nightly", "--core", "swanstation")
	if got := progressItems(t, r.stdout); !slices.Equal(got, []string{"retroarch-nightly"}) {
		t.Errorf("another build with the same core: progress of %v, want only the build", got)
	}

	b.set("2026-12-05 00000000 swanstation_libretro.so.zip\n", "", nil) // a new swanstation; 2048 no longer built
	for i, wantUpdated := range []bool{false, true} {
		args := []string{"--json", "emulators", "update"}
		if !wantUpdated {
			args = append(args, "--check")
		}
		r = runEnv(t, env, nil, args...)
		var out updateOutput
		if err := json.Unmarshal(decode(t, lastLine(r.stdout)).Data, &out); err != nil || len(out.Frontends) != 1 {
			t.Fatalf("update %d: code %d, stdout %q", i, r.code, r.stdout)
		}
		want := coresUpdate{Emulator: "retroarch", Cores: []coreUpdate{{Core: "2048", Current: "2026-12-02"},
			{Core: "swanstation", Current: "2026-12-04", Latest: "2026-12-05", Updated: wantUpdated}}}
		if got := out.Frontends[0]; !reflect.DeepEqual(got, want) {
			t.Errorf("update %d: %+v, want %+v", i, got, want)
		}
	}
	path, _, err := env.cores(emulators.RetroArch{}).Path("swanstation")
	if err != nil || !strings.Contains(path, "swanstation-2026-12-05-") {
		t.Errorf("swanstation after the update: %s, %v", path, err)
	}

	if r = runEnv(t, env, nil, "emulators", "remove", "retroarch"); r.code != ExitOK {
		t.Fatalf("remove: code %d, stderr %q", r.code, r.stderr)
	}
	if got, _ := env.cores(emulators.RetroArch{}).List(); len(got) != 2 {
		t.Errorf("cores after removing a build: %v, want kept for the others", got)
	}
}

func TestEmulatorsInstallRefusesACoreItCannotInstall(t *testing.T) {
	b := newBuildbot(t)
	env := b.env(t)
	damaged := slices.Clone(b.cores["pcsx_rearmed_libretro.so.zip"])
	damaged[len(damaged)/3] ^= 0xff
	b.set(b.index, "pcsx_rearmed_libretro.so.zip", damaged)
	for name, tt := range map[string]struct {
		args []string
		code errs.Code
	}{
		"a core the buildbot lacks":     {[]string{"retroarch", "--core", "nestopia"}, errs.CodeNotFound},
		"a damaged zip":                 {[]string{"retroarch", "--core", "pcsx_rearmed"}, errs.CodeInvalidFile},
		"a core of an emulator without": {[]string{"eden", "--core", "swanstation"}, errs.CodeUsage},
		"a name that is no file":        {[]string{"retroarch", "--core", "../x"}, errs.CodeUsage},
	} {
		r := runEnv(t, env, nil, append([]string{"--json", "emulators", "install"}, tt.args...)...)
		if got := decode(t, lastLine(r.stdout)); got.Error == nil || got.Error.Code != tt.code {
			t.Errorf("%s: got %q, want %s", name, r.stdout, tt.code)
		}
	}
}

// release publishes version of hakuX-lr in its own project's releases, newer than any there: its archive for the
// device, holding the core and its .info, and the checksum sum gives of it, or none when sum gives "".
func (b *buildbot) release(version string, sum func(archive []byte) string) {
	arch := platform.Current()
	name := "hakux-lr-" + version + "-" + string(arch) + ".tar.gz"
	archive := emulatorstest.TarGz(
		emulatorstest.TarFile{Name: "lib/libretro/hakux-lr_libretro.so", Data: emulatorstest.ELF(arch)},
		emulatorstest.TarFile{Name: "lib/libretro/hakux-lr_libretro.info", Data: []byte("corename = hakuX-lr " + version)})
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.releases == nil {
		b.mux.HandleFunc("GET /repos/portare-ch/hakuX-lr/releases", func(w http.ResponseWriter, _ *http.Request) {
			b.mu.Lock()
			defer b.mu.Unlock()
			b.listed++
			if b.down {
				http.Error(w, "rate limited", http.StatusForbidden)
				return
			}
			_, _ = io.WriteString(w, "["+strings.Join(b.releases, ",")+"]")
		})
		b.serve("/hakux/{file}", func(w http.ResponseWriter, r *http.Request) {
			b.mu.Lock()
			defer b.mu.Unlock()
			file, ok := b.cores[r.PathValue("file")]
			if !ok {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write(file)
		})
	}
	asset := func(name string) string {
		return fmt.Sprintf(`{"name": %q, "browser_download_url": %q}`, name, b.srv.URL+"/hakux/"+name)
	}
	assets := asset(name)
	b.cores[name] = archive
	if hex := sum(archive); hex != "" {
		b.cores[name+".sha256"] = []byte(hex + "  " + name + "\n")
		assets += "," + asset(name+".sha256")
	}
	b.releases = append([]string{fmt.Sprintf(`{"tag_name": "linux-v%s", "assets": [%s]}`, version, assets)},
		append([]string{`{"tag_name": "nightly-2026-12-03", "prerelease": true, "assets": []}`}, b.releases...)...)
}

func sha256Of(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// update runs emulators update and returns RetroArch's cores, by ID.
func (b *buildbot) update(t *testing.T, env *Env) map[string]coreUpdate {
	t.Helper()
	r := runEnv(t, env, nil, "--json", "emulators", "update")
	var out updateOutput
	if err := json.Unmarshal(decode(t, lastLine(r.stdout)).Data, &out); err != nil || len(out.Frontends) != 1 ||
		out.Frontends[0].Error != nil {
		t.Fatalf("update: %s", r.stdout)
	}
	cores := map[string]coreUpdate{}
	for _, c := range out.Frontends[0].Cores {
		cores[c.Core] = c
	}
	return cores
}

func TestACoreOfItsOwnProjectInstallsFromItsReleasesCheckedAndUpdates(t *testing.T) {
	b := newBuildbot(t)
	env := b.env(t)
	b.release("0.39.1", sha256Of)
	r := runEnv(t, env, nil, "--json", "emulators", "install", "retroarch", "--core", "hakux-lr")
	if out := installed(t, r); len(out.Cores) != 1 || out.Cores[0].ID != "hakux-lr" || out.Cores[0].Version != "0.39.1" {
		t.Fatalf("installed %+v: %s", out, r.stdout)
	}
	if slices.ContainsFunc(b.downloads(), func(path string) bool { return strings.Contains(path, "/nightly/") }) {
		t.Errorf("downloads %v: nothing of the buildbot's cores is needed", b.downloads())
	}
	kept := func(when string) {
		t.Helper()
		if path, _, err := env.cores(emulators.RetroArch{}).Path("hakux-lr"); err != nil || !strings.Contains(path, "hakux-lr-0.39.1-") {
			t.Errorf("%s: %s, %v; want 0.39.1 kept", when, path, err)
		}
	}

	b.release("0.40.0", func([]byte) string { return sha256Of([]byte("another file")) })
	if got := b.update(t, env)["hakux-lr"]; got.Updated || got.Latest != "0.40.0" || got.Error == nil ||
		got.Error.Code != errs.CodeInvalidFile || got.Error.Params["file"] == nil {
		t.Errorf("an archive that does not match its checksum: %+v, want %s of its file", got, errs.CodeInvalidFile)
	}
	kept("after an archive that does not match its checksum")

	b.release("0.40.1", sha256Of)
	b.mu.Lock()
	delete(b.cores, "hakux-lr-0.40.1-"+string(env.Arch)+".tar.gz.sha256")
	b.mu.Unlock()
	if got := b.update(t, env)["hakux-lr"]; got.Updated || got.Error == nil || got.Error.Code != errs.CodeDownloadFailed {
		t.Errorf("a checksum that cannot be read: %+v, want %s", got, errs.CodeDownloadFailed)
	}
	kept("after a checksum that cannot be read")

	b.release("0.40.2", sha256Of)
	b.mu.Lock()
	b.listed = 0
	b.mu.Unlock()
	want := coreUpdate{Core: "hakux-lr", Current: "0.39.1", Latest: "0.40.2", Updated: true}
	if got := b.update(t, env)["hakux-lr"]; !reflect.DeepEqual(got, want) {
		t.Errorf("update: %+v, want %+v", got, want)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.listed != 1 {
		t.Errorf("its releases were listed %d times, want once", b.listed)
	}
}

// A release still without its checksum, or without a build for the device, is not the core missing: armcade knows
// it, its project has no build of it.
func TestACoreItsProjectHasNoBuildOfIsBuildUnavailable(t *testing.T) {
	b := newBuildbot(t)
	env := b.env(t)
	b.release("0.39.1", func([]byte) string { return "" })
	r := runEnv(t, env, nil, "--json", "emulators", "install", "retroarch", "--core", "hakux-lr")
	got := decode(t, lastLine(r.stdout))
	if got.Error == nil || got.Error.Code != errs.CodeBuildUnavailable || got.Error.Params["emulator"] != "retroarch" ||
		got.Error.Params["core"] != "hakux-lr" || got.Error.Params["version"] != "0.39.1" {
		t.Errorf("got %s, want %s of retroarch's hakux-lr 0.39.1", r.stdout, errs.CodeBuildUnavailable)
	}
}

// One core's upstream failing is that core's error: the others are checked and updated all the same.
func TestUpdateGoesOnPastACoreWhoseOriginFails(t *testing.T) {
	b := newBuildbot(t)
	env := b.env(t)
	b.release("0.39.1", sha256Of)
	r := runEnv(t, env, nil, "--json", "emulators", "install", "retroarch", "--core", "2048", "--core", "hakux-lr",
		"--core", "swanstation")
	if out := installed(t, r); len(out.Cores) != 3 {
		t.Fatalf("installed %s", r.stdout)
	}
	b.set("2026-12-05 00000000 swanstation_libretro.so.zip\n2026-12-05 00000000 2048_libretro.so.zip\n", "", nil)
	b.mu.Lock()
	b.down = true
	b.mu.Unlock()
	got := b.update(t, env)
	for _, core := range []string{"2048", "swanstation"} {
		if c := got[core]; !c.Updated || c.Latest != "2026-12-05" || c.Error != nil {
			t.Errorf("%s: %+v, want updated", core, c)
		}
	}
	if c := got["hakux-lr"]; c.Updated || c.Current != "0.39.1" || c.Error == nil || c.Error.Code != errs.CodeDownloadFailed {
		t.Errorf("hakux-lr: %+v, want its own %s", c, errs.CodeDownloadFailed)
	}
}

// lastLine returns the last line of a job's output: its envelope, after the progress lines.
func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}

func TestChooseTheCoreOfASystemAndOfAGame(t *testing.T) {
	env := newBuildbot(t).env(t)
	game := filepath.Join(t.TempDir(), "Crash Bandicoot.iso")
	if err := os.WriteFile(game, systemstest.PSXDisc("SCUS_944.26"), 0o600); err != nil {
		t.Fatal(err)
	}
	show := func() gameShowOutput {
		t.Helper()
		r := runEnv(t, env, nil, "--json", "games", "show", game)
		var out gameShowOutput
		if err := json.Unmarshal(decode(t, r.stdout).Data, &out); err != nil {
			t.Fatalf("code %d, stdout %q", r.code, r.stdout)
		}
		return out
	}
	ok := func(args ...string) {
		t.Helper()
		if r := runEnv(t, env, nil, args...); r.code != ExitOK {
			t.Fatalf("%v: code %d, stderr %q", args, r.code, r.stderr)
		}
	}
	ok("systems", "use", "psx", "retroarch", "--core", "pcsx_rearmed")
	got := show()
	codes := make([]errs.Code, 0, len(got.Problems))
	for _, p := range got.Problems {
		codes = append(codes, p.Code)
	}
	if got.Emulator != "retroarch" || got.Core != "pcsx_rearmed" || got.CoreChoice != choices.SourceSystem ||
		!slices.Equal(codes, []errs.Code{errs.CodeEmulatorMissing, errs.CodeCoreMissing}) {
		t.Errorf("the system's core: got %s %s (%s), problems %v", got.Emulator, got.Core, got.CoreChoice, codes)
	}
	ok("games", "use", game, "retroarch", "--core", "2048")
	if got := show(); got.Core != "2048" || got.CoreChoice != choices.SourceGame {
		t.Errorf("the game's own core: got %s (%s)", got.Core, got.CoreChoice)
	}
	ok("games", "use", game, "retroarch-nightly")
	if got := show(); got.Emulator != "retroarch-nightly" || got.Core != "pcsx_rearmed" ||
		got.CoreChoice != choices.SourceSystem {
		t.Errorf("another build of the system's frontend, its core: got %s %s (%s)", got.Emulator, got.Core,
			got.CoreChoice)
	}
	ok("systems", "use", "psx", "retroarch")
	// A setting of the game's own is found by its file and core, and told in the list and on its page.
	own := func() bool {
		return strings.Contains(runEnv(t, env, nil, "--json", "games", "list", "--long", filepath.Dir(game)).stdout, `"own":true`)
	}
	ok("games", "use", game, "--default")
	if own() {
		t.Error("a game with nothing of its own says it has")
	}
	ok("config", "set", "--emulator", "retroarch", "--game", game, "render_scale", "4")
	if !own() || !slices.Contains(show().Settings, config.Value{Key: "render_scale", Value: "4", From: config.ScopeGame}) {
		t.Errorf("the game's own scale: own %t, settings %+v", own(), show().Settings)
	}
	r := runEnv(t, env, nil, "--json", "systems", "list")
	if !strings.Contains(r.stdout, `{"system":"psx","emulator":"retroarch","choice":"system","core":"swanstation","core_choice":"default"}`) {
		t.Errorf("systems list: %s", r.stdout)
	}
	r = runEnv(t, env, nil, "--json", "games", "use", game, "retroarch", "--core", "../x")
	if got := decode(t, r.stdout); got.Error == nil || got.Error.Code != errs.CodeUsage {
		t.Errorf("a core that is no file: got %q, want usage", r.stdout)
	}
	r = runEnv(t, env, nil, "--json", "games", "use", game, "eden", "--core", "swanstation")
	if got := decode(t, r.stdout); got.Error == nil {
		t.Errorf("a core for an emulator loading none: got %q", r.stdout)
	}
}

// Where a program has two builds, a problem names the build the problem is about: emulator may be the
// program, which both are.
func TestProblemsNameTheBuildChosen(t *testing.T) {
	env := newBuildbot(t).env(t)
	game := filepath.Join(t.TempDir(), "Crash Bandicoot.iso")
	if err := os.WriteFile(game, systemstest.PSXDisc("SCUS_944.26"), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := runEnv(t, env, nil, "systems", "use", "psx", "retroarch-nightly", "--core", "swanstation"); r.code != ExitOK {
		t.Fatalf("systems use: code %d, stderr %q", r.code, r.stderr)
	}
	var out gameShowOutput
	r := runEnv(t, env, nil, "--json", "games", "show", game)
	if err := json.Unmarshal(decode(t, r.stdout).Data, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Problems) != 3 {
		t.Errorf("games show: %+v, want the emulator, its core and the core's BIOS missing", out.Problems)
	}
	for _, p := range out.Problems {
		if p.Params["build"] != "retroarch-nightly" {
			t.Errorf("games show: %s of build %v, want retroarch-nightly", p.Code, p.Params["build"])
		}
	}

	shader := func(emulator, verb string, value ...string) []string {
		return append([]string{"config", verb, "--emulator", emulator, "--core", "bsnes", "video_shader"}, value...)
	}
	for _, tt := range []struct {
		args            []string
		code            errs.Code
		emulator, build any
	}{
		{[]string{"run", game}, errs.CodeSystemFilesMissing, "retroarch", "retroarch-nightly"},
		{[]string{"emulators", "update", "retroarch-nightly"}, errs.CodeEmulatorMissing, "retroarch-nightly", "retroarch-nightly"},
		{[]string{"emulators", "remove", "retroarch-nightly"}, errs.CodeEmulatorMissing, "retroarch-nightly", "retroarch-nightly"},
		{shader("retroarch-nightly", "set", "off"), errs.CodeCoreMissing, "retroarch", "retroarch-nightly"},
		{shader("retroarch-nightly", "unset"), errs.CodeCoreMissing, "retroarch", "retroarch-nightly"},
		{shader("retroarch", "set", "off"), errs.CodeCoreMissing, "retroarch", nil}, // none installed: the program alone
	} {
		r := runEnv(t, env, nil, append([]string{"--json"}, tt.args...)...)
		d := decode(t, lastLine(r.stdout))
		if d.Error == nil || d.Error.Code != tt.code || d.Error.Params["emulator"] != tt.emulator ||
			d.Error.Params["build"] != tt.build {
			t.Errorf("%v: got %+v, want %s of emulator %v, build %v", tt.args, d.Error, tt.code, tt.emulator, tt.build)
		}
	}
}
