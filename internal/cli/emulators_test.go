package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/settings"
)

func emulatorsList(t *testing.T, r result) []emulators.Status {
	t.Helper()
	var list emulatorsListOutput
	if err := json.Unmarshal(decode(t, r.stdout).Data, &list); err != nil {
		t.Fatal(err)
	}
	return list.Emulators
}

func TestEmulatorsInstallFromFileThenList(t *testing.T) {
	dirs := testDirs(t)
	self, err := os.Executable() // an ELF for this machine's architecture
	if err != nil {
		t.Fatal(err)
	}

	eden := func(list []emulators.Status) emulators.Status {
		t.Helper()
		i := slices.IndexFunc(list, func(s emulators.Status) bool { return s.ID == "eden" })
		if i < 0 {
			t.Fatalf("no eden in %+v", list)
		}
		return list[i]
	}
	c, err := catalog.Embedded{}.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	available := len(emulators.NewBuilds(c, emulators.Finder{}).Available(platform.Current()))
	before := emulatorsList(t, runIn(t, dirs, "--json", "emulators", "list"))
	if len(before) != available || eden(before).Adapter != "eden" || eden(before).Installed {
		t.Fatalf("before install, want the catalog's %d builds, eden not installed: %+v", available, before)
	}

	if r := runIn(t, dirs, "emulators", "install", "eden", "--from", self, "--version", "v0.2.1"); r.code != ExitOK {
		t.Fatalf("install: code %d, stderr %q", r.code, r.stderr)
	}

	after := eden(emulatorsList(t, runIn(t, dirs, "--json", "emulators", "list")))
	if !after.Installed || after.Current == nil || after.Current.Version != "v0.2.1" {
		t.Errorf("after install: %+v", after)
	}
	if p := after.Problems; len(p) != 1 || p[0].Code != errs.CodeSystemFilesMissing {
		t.Errorf("after install, want only system files missing: %+v", p)
	}
}

func TestAzaharsFirstInstallRendersAt3x(t *testing.T) {
	azahar := emulators.Build{ID: "azahar", Name: "Azahar", Emulator: emulators.Azahar{}}
	renderScale := func(env *Env) string {
		t.Helper()
		v, err := settings.Get(env.home(), config.EmulatorTarget("azahar"), config.RenderScale)
		if err != nil {
			t.Fatal(err)
		}
		return v.Value
	}
	tests := map[string]struct {
		had  bool   // a version was installed before
		set  string // render_scale set through armcade before
		ini  string // qt-config.ini before, as Azahar writes it
		want string // render_scale after
	}{
		"first install":           {false, "", "", "3"},
		"the user's value stays":  {false, "2", "", "2"},
		"second install, nothing": {true, "", "", ""},
		"azahar ran, default 1x": {false, "", "[Renderer]\nresolution_factor\\default=true\nresolution_factor=1\n",
			"3"},
		"azahar ran, chosen 2x": {false, "", "[Renderer]\nresolution_factor\\default=false\nresolution_factor=2\n",
			"2"},
	}
	for name, tt := range tests {
		env := testEnv(testDirs(t))
		if tt.ini != "" {
			write(t, filepath.Join(env.home().Config, "azahar-emu", "qt-config.ini"), tt.ini)
		}
		if tt.set != "" {
			if _, err := settings.Set(env.home(), config.EmulatorTarget("azahar"), config.RenderScale, tt.set); err != nil {
				t.Fatal(err)
			}
		}
		if err := firstInstalled(env, azahar, tt.had); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := renderScale(env); got != tt.want {
			t.Errorf("%s: render_scale %q, want %q", name, got, tt.want)
		}
	}
}

func TestEmulatorsInstallUnknownEmulator(t *testing.T) {
	r := armcade(t, "--json", "emulators", "install", "cemu", "--from", "/x.AppImage")
	if d := decode(t, r.stdout); r.code != ExitError || d.Error.Code != errs.CodeNotFound {
		t.Errorf("got code %d, envelope %+v", r.code, d)
	}
}

func TestEmulatorsInstallOffline(t *testing.T) {
	r := armcade(t, "--json", "emulators", "install", "eden")
	if d := decode(t, r.stdout); r.code != ExitError || d.Error.Code != errs.CodeDownloadFailed {
		t.Errorf("got code %d, envelope %+v", r.code, d)
	}
}

type fixedCatalog catalog.Catalog

func (c fixedCatalog) Load(context.Context) (catalog.Catalog, error) { return catalog.Catalog(c), nil }

// edenForge serves a Forgejo with one Eden release, v0.2.1, whose build for this machine is this test binary.
// It counts the downloads of the build.
func edenForge(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	self, err := os.Executable() // an ELF for this machine's architecture
	if err != nil {
		t.Fatal(err)
	}
	var downloads atomic.Int32
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	mux.HandleFunc("GET /api/v1/repos/eden-emu/eden/releases/latest", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"tag_name": "v0.2.1", "assets": [{"name": "Eden.AppImage", "browser_download_url": %q}]}`,
			srv.URL+"/Eden.AppImage")
	})
	mux.HandleFunc("GET /Eden.AppImage", func(w http.ResponseWriter, r *http.Request) {
		downloads.Add(1)
		http.ServeFile(w, r, self)
	})
	return srv, &downloads
}

func edenEnv(t *testing.T, srv *httptest.Server) *Env {
	t.Helper()
	env := testEnv(testDirs(t))
	env.HTTP = srv.Client()
	env.Catalog = fixedCatalog{SchemaVersion: 1, Emulators: map[string]catalog.Entry{"eden": {
		Adapter: "eden", Name: "Eden",
		Install: catalog.Install{Type: catalog.InstallTypeAppImage, Origins: []catalog.Origin{{
			Type: "forgejo", URL: srv.URL, Repo: "eden-emu/eden",
			Files: map[platform.Arch]*regexp.Regexp{env.Arch: regexp.MustCompile(`^Eden\.AppImage$`)}}}},
	}}}
	return env
}

func TestEmulatorsInstallLatestRelease(t *testing.T) {
	srv, downloads := edenForge(t)
	env := edenEnv(t, srv)
	for i := range 2 {
		r := runEnv(t, env, nil, "--json", "emulators", "install", "eden")
		progress, envelope := job(t, r.stdout)
		var v installOutput
		if err := json.Unmarshal(envelope.Data, &v); err != nil || r.code != ExitOK {
			t.Fatalf("code %d, stdout %q", r.code, r.stdout)
		}
		if v.Emulator != "eden" || v.Version.Version != "v0.2.1" {
			t.Errorf("got %+v", v)
		}
		if downloaded := i == 0; downloaded != (len(progress) == 101) {
			t.Errorf("install %d: %d progress lines, want one per percent only when downloading", i, len(progress))
		}
	}
	if n := downloads.Load(); n != 1 {
		t.Errorf("downloaded %d times, want once: the second install has it already", n)
	}
}

func TestEmulatorsInstallReportsProgressAsText(t *testing.T) {
	srv, _ := edenForge(t)
	r := runEnv(t, edenEnv(t, srv), nil, "emulators", "install", "eden")
	lines := strings.Split(strings.TrimSpace(r.stderr), "\n")
	if r.code != ExitOK || len(lines) != 11 || lines[0] != "downloading Eden v0.2.1: 0%" ||
		lines[10] != "downloading Eden v0.2.1: 100%" {
		t.Errorf("code %d, stderr %q", r.code, r.stderr)
	}
}

// job splits a job's --json output into its progress lines and its final envelope.
func job(t *testing.T, stdout string) ([]progressLine, decoded) {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	progress := make([]progressLine, 0, len(lines)-1)
	for i, l := range lines[:len(lines)-1] {
		var p progressLine
		if err := json.Unmarshal([]byte(l), &p); err != nil || p.Type != "progress" || p.Step != "download" || p.Item != "eden" {
			t.Fatalf("line %d is not a progress line: %q", i, l)
		}
		if i > 0 && p.Progress <= progress[i-1].Progress {
			t.Errorf("progress went from %v to %v", progress[i-1].Progress, p.Progress)
		}
		progress = append(progress, p)
	}
	return progress, decode(t, lines[len(lines)-1])
}

func TestEmulatorsInstallUnknownVersion(t *testing.T) {
	srv, _ := edenForge(t)
	r := runEnv(t, edenEnv(t, srv), nil, "--json", "emulators", "install", "eden", "--version", "v9")
	if d := decode(t, r.stdout); r.code != ExitError || d.Error.Code != errs.CodeNotFound {
		t.Errorf("got code %d, envelope %+v", r.code, d)
	}
}

func TestEmulatorsInstallReusesAnInstalledVersion(t *testing.T) {
	srv, downloads := edenForge(t)
	env := edenEnv(t, srv)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	steps := []struct {
		args      []string
		downloads int32 // so far
	}{
		{[]string{"emulators", "install", "eden"}, 1},
		{[]string{"emulators", "install", "eden"}, 1}, // v0.2.1 is installed
		{[]string{"emulators", "install", "eden", "--from", self, "--version", "mine"}, 1},
		{[]string{"emulators", "install", "eden"}, 2}, // mine replaced v0.2.1
	}
	for _, s := range steps {
		if r := runEnv(t, env, nil, s.args...); r.code != ExitOK {
			t.Fatalf("%v: code %d, stderr %q", s.args, r.code, r.stderr)
		}
		if n := downloads.Load(); n != s.downloads {
			t.Errorf("after %v: downloaded %d times, want %d", s.args, n, s.downloads)
		}
	}
	if r := runEnv(t, env, nil, "emulators", "list"); !strings.Contains(r.stdout, "v0.2.1") {
		t.Errorf("want v0.2.1 installed again, got %q", r.stdout)
	}
}

func TestEmulatorsRemove(t *testing.T) {
	dirs := testDirs(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	steps := []struct {
		args []string
		code errs.Code // "" when it succeeds
	}{
		{[]string{"emulators", "install", "eden", "--from", self, "--version", "v1"}, ""},
		{[]string{"emulators", "install", "eden", "--from", self, "--version", "v2"}, ""},
		{[]string{"emulators", "remove", "cemu"}, errs.CodeNotFound},
		{[]string{"emulators", "remove", "eden", "--version", "v1"}, errs.CodeUsage}, // one version per build
		{[]string{"emulators", "remove", "eden"}, ""},
		{[]string{"emulators", "remove", "eden"}, errs.CodeEmulatorMissing},
	}
	for _, s := range steps {
		r := runIn(t, dirs, append([]string{"--json"}, s.args...)...)
		if d := decode(t, r.stdout); (s.code == "" && !d.OK) || (s.code != "" && (d.Error == nil || d.Error.Code != s.code)) {
			t.Errorf("%v: got %+v, want code %q", s.args, d, s.code)
		}
	}
}

func TestEmulatorsUpdate(t *testing.T) {
	srv, downloads := edenForge(t) // latest: v0.2.1
	env := edenEnv(t, srv)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if r := runEnv(t, env, nil, "emulators", "update", "eden"); r.code != ExitError ||
		!strings.Contains(r.stderr, "not installed") {
		t.Errorf("not installed: code %d, stderr %q", r.code, r.stderr)
	}
	if r := runEnv(t, env, nil, "emulators", "install", "eden", "--from", self, "--version", "v0.2.0"); r.code != ExitOK {
		t.Fatalf("install: %q", r.stderr)
	}

	steps := []struct {
		args []string
		want updateResult
	}{
		{[]string{"--check"}, updateResult{Emulator: "eden", Current: "v0.2.0", Latest: "v0.2.1"}},
		{nil, updateResult{Emulator: "eden", Current: "v0.2.0", Latest: "v0.2.1", Updated: true}},
		{[]string{"eden"}, updateResult{Emulator: "eden", Current: "v0.2.1", Latest: "v0.2.1"}},
	}
	for _, s := range steps {
		r := runEnv(t, env, nil, append([]string{"--json", "emulators", "update"}, s.args...)...)
		_, envelope := job(t, r.stdout)
		var got updateOutput
		if err := json.Unmarshal(envelope.Data, &got); err != nil || len(got.Emulators) != 1 ||
			got.Emulators[0] != s.want {
			t.Errorf("update %v: got %+v (%v), want %+v", s.args, got, err, s.want)
		}
	}
	if n := downloads.Load(); n != 1 {
		t.Errorf("downloaded %d times, want once", n)
	}
}

func TestEmulatorsShow(t *testing.T) {
	dirs := testDirs(t)
	installEden(t, dirs)
	var out emulatorShowOutput
	if err := json.Unmarshal(decode(t, runIn(t, dirs, "--json", "emulators", "show", "eden-nightly-gcc").stdout).Data,
		&out); err != nil {
		t.Fatal(err)
	}
	if out.ID != "eden-nightly-gcc" || out.Adapter != "eden" || out.Installed || len(out.Files) != 3 {
		t.Errorf("got %+v", out)
	}
	if d := decode(t, runIn(t, dirs, "--json", "emulators", "show", "cemu").stdout); d.Error == nil ||
		d.Error.Code != errs.CodeNotFound {
		t.Errorf("unknown emulator: %+v", d)
	}
}

func TestEmulatorsUpdateCheckGivesUpOnAForgeThatDoesNotAnswer(t *testing.T) {
	srv, _ := edenForge(t)
	hung := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select { // answers late: a forge unreachable from the device
		case <-r.Context().Done():
			return
		case <-time.After(5 * time.Second):
		}
		_, _ = io.WriteString(w, `{"tag_name": "v9", "assets": []}`)
	}))
	t.Cleanup(hung.Close)
	env := edenEnv(t, srv)
	cat := env.Catalog.(fixedCatalog)
	hungEden := cat.Emulators["eden"]
	hungEden.Install.Origins = slices.Clone(hungEden.Install.Origins) // the same origin, at a server that never answers
	hungEden.Install.Origins[0].URL = hung.URL
	cat.Emulators["eden-hung"] = hungEden
	env.Catalog = cat
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"eden", "eden-hung"} {
		if r := runEnv(t, env, nil, "emulators", "install", id, "--from", self, "--version", "v0.2.0"); r.code != ExitOK {
			t.Fatalf("install %s: %q", id, r.stderr)
		}
	}
	defer func(old time.Duration) { updateCheckTimeout = old }(updateCheckTimeout)
	updateCheckTimeout = 100 * time.Millisecond
	_, envelope := job(t, runEnv(t, env, nil, "--json", "emulators", "update", "--check").stdout)
	var got updateOutput
	if err := json.Unmarshal(envelope.Data, &got); err != nil || len(got.Emulators) != 2 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if r := got.Emulators[0]; r.Emulator != "eden" || r.Latest != "v0.2.1" || r.Error != nil {
		t.Errorf("the forge that answers: %+v", r)
	}
	if r := got.Emulators[1]; r.Emulator != "eden-hung" || r.Error == nil || r.Error.Code != errs.CodeDownloadFailed {
		t.Errorf("the forge that does not answer: %+v, want download_failed", r)
	}
}

func TestEmulatorsOpenRefusesAnUnknownOne(t *testing.T) {
	r := armcade(t, "--json", "emulators", "open", "nintendont")
	if d := decode(t, r.stdout); r.code != ExitError || d.Error == nil || d.Error.Code != errs.CodeNotFound {
		t.Errorf("got code %d, envelope %+v", r.code, d)
	}
	if r := armcade(t, "emulators", "open"); r.code != ExitUsage {
		t.Errorf("no name: got code %d, want %d", r.code, ExitUsage)
	}
}

func TestEmulatorsOpenRefusesABuildOfAnotherArchitecture(t *testing.T) {
	env := testEnv(testDirs(t))
	env.Arch = "riscv64" // no Dolphin build
	d := decode(t, runEnv(t, env, nil, "--json", "emulators", "open", "dolphin").stdout)
	if d.Error == nil || d.Error.Code != errs.CodeEmulatorUnsupported || d.Error.Params["arch"] != "riscv64" {
		t.Errorf("got %+v, want emulator_unsupported for riscv64", d)
	}
}

// --games-dir values are real paths; one that names no folder's path is a usage error.
func TestResolveGameDirs(t *testing.T) {
	target, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if got, err := resolveGameDirs([]string{link}); err != nil || !slices.Equal(got, []string{target}) {
		t.Errorf("got %q, %v, want %s", got, err, target)
	}
	for _, bad := range []string{"", "/a\n[EmuCore]", "/a\rb"} {
		if _, err := resolveGameDirs([]string{bad}); errs.CodeOf(err) != errs.CodeUsage {
			t.Errorf("%q: %v, want a usage error", bad, err)
		}
	}
}
