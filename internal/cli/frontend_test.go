package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

// buildbot is a fake upstream of RetroArch: its AppImage on a forge and the libretro buildbot, recording what is
// downloaded.
type buildbot struct {
	srv *httptest.Server
	mux *http.ServeMux
	mu  sync.Mutex
	got []string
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
	return b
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
