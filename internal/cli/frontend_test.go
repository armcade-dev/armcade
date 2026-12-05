package cli

import (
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
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/emulators/emulatorstest"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/systems"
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
	env.HTTP, env.Buildbot = b.srv.Client(), b.srv.URL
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
	path, err := env.cores(emulators.RetroArch{}).Path("swanstation")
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

func TestEmulatorsCoresOffersTheRecommendedOnesFirst(t *testing.T) {
	b := newBuildbot(t)
	env := b.env(t)
	if r := runEnv(t, env, nil, "emulators", "install", "retroarch", "--core", "2048"); r.code != ExitOK {
		t.Fatalf("code %d, stderr %q", r.code, r.stderr)
	}
	cores := func(env *Env, args ...string) []coreOffer {
		t.Helper()
		r := runEnv(t, env, nil, append([]string{"--json", "emulators", "cores", "retroarch-nightly"}, args...)...)
		var out coresOutput
		if err := json.Unmarshal(decode(t, r.stdout).Data, &out); err != nil || r.code != ExitOK || out.Emulator != "retroarch" {
			t.Fatalf("code %d, stdout %q", r.code, r.stdout)
		}
		return out.Cores
	}
	want := []coreOffer{
		{ID: "swanstation", Name: "SwanStation", Recommended: true, Systems: []systems.ID{"psx"}, Latest: "2026-12-04"},
		{ID: "pcsx_rearmed", Name: "PCSX-ReARMed", Recommended: true, Systems: []systems.ID{"psx"}, Latest: "2026-12-01"},
		{ID: "2048", Name: "2048", Latest: "2026-12-02", Installed: "2026-12-02"},
	}
	if got := cores(env, "--system", "psx"); !reflect.DeepEqual(got, want) {
		t.Errorf("psx: got %+v\nwant %+v", got, want)
	}
	all := cores(env)
	ids := make([]string, 0, len(all))
	for _, c := range all {
		ids = append(ids, c.ID)
	}
	if want := []string{"swanstation", "pcsx_rearmed", "2048"}; !slices.Equal(ids, want) {
		t.Errorf("every system: got %v, want %v: the recommended ones the buildbot builds, then the others", ids, want)
	}
	info := filepath.Join(env.Dirs.UserData, "retroarch", "info", "2048_libretro.info")
	if err := os.WriteFile(info, []byte("display_name = \"x\"\ncorename = \"2048 Puzzle\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	env.HTTP = &http.Client{Transport: offline{}}
	recommended := emulators.RecommendedCores(emulators.RetroArch{}, "psx")
	offline := make([]coreOffer, 0, len(recommended)+1) // every recommended one: which the buildbot builds is unknown
	for _, c := range recommended {
		offline = append(offline, coreOffer{ID: c.ID, Name: c.Name, Recommended: true, Systems: c.Systems})
	}
	offline = append(offline, coreOffer{ID: "2048", Name: "2048 Puzzle", Installed: "2026-12-02"}) // named by its .info
	if got := cores(env, "--system", "psx"); !reflect.DeepEqual(got, offline) {
		t.Errorf("offline: got %+v\nwant %+v", got, offline)
	}
	r := runEnv(t, env, nil, "--json", "emulators", "cores", "eden")
	if got := decode(t, r.stdout); got.Error == nil || got.Error.Code != errs.CodeUsage {
		t.Errorf("eden: got %q, want usage", r.stdout)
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
