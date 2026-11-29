package choices

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/systems"
)

const celeste = "/run/media/armada/SD/ROMs/switch/Celeste.nsp"

func testStore(t *testing.T) Store {
	t.Helper()
	everywhere := map[platform.Arch]*regexp.Regexp{platform.Current(): regexp.MustCompile("x")}
	builds := emulators.NewBuilds(catalog.Catalog{
		Emulators: map[string]catalog.Entry{
			"eden":         {Adapter: "eden", Assets: everywhere},
			"eden-nightly": {Adapter: "eden", Assets: everywhere},
			"eden-x86":     {Adapter: "eden"}, // built for no architecture this test runs on
		},
		Defaults: map[string]map[platform.Arch]string{"switch": {platform.Current(): "eden"}},
	})
	root := t.TempDir()
	return Store{Games: filepath.Join(root, "games"), Systems: filepath.Join(root, "systems"), Builds: builds,
		Arch: platform.Current()}
}

func TestPick(t *testing.T) {
	s := testStore(t)
	steps := []struct {
		do                        func() error
		emulator, version, source string
	}{
		{nil, "eden", "", FromDefault},
		{func() error { return s.UseForSystem(systems.SwitchID, Choice{Emulator: "eden-nightly"}) }, "eden-nightly", "", FromSystem},
		{func() error { return s.UseForGame(celeste, Choice{Emulator: "eden", Version: "v0.2.1"}) }, "eden", "v0.2.1", FromGame},
		{func() error { return s.UseForGame(celeste, Choice{Emulator: "gone"}) }, "eden-nightly", "", FromSystem},
		{func() error { return s.UseForGame(celeste, Choice{Emulator: "eden-x86"}) }, "eden-nightly", "", FromSystem},
		{func() error { return s.ForgetSystem(systems.SwitchID) }, "eden", "", FromDefault},
		{func() error { return s.ForgetGame(celeste) }, "eden", "", FromDefault},
	}
	for i, st := range steps {
		if st.do != nil {
			if err := st.do(); err != nil {
				t.Fatal(err)
			}
		}
		p, ok, err := s.Pick(celeste, systems.SwitchID)
		if err != nil || !ok || p.Build.ID != st.emulator || p.Version != st.version || p.Source != st.source {
			t.Errorf("step %d: got %+v, %v, %v; want %s %q (%s)", i, p, ok, err, st.emulator, st.version, st.source)
		}
	}
	for _, dir := range []string{s.Games, s.Systems} {
		if entries, _ := os.ReadDir(dir); len(entries) != 0 {
			t.Errorf("forgetting leaves %v", entries)
		}
	}
}

func TestOneFilePerGameNamedAfterItsPath(t *testing.T) {
	s := testStore(t)
	if err := s.UseForGame(celeste, Choice{Emulator: "eden"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.Games, "-run-media-armada-SD-ROMs-switch-Celeste.nsp.json")); err != nil {
		t.Error(err)
	}
}

func TestFileNamesKeepPathsApart(t *testing.T) {
	s := Store{Games: "/g"}
	tests := map[string]string{
		"/sd/ROMs/Mario-Kart.nsp": "/g/-sd-ROMs-Mario--Kart.nsp.json",
		"/a-b/c":                  "/g/-a--b-c.json",
		"/a/b-c":                  "/g/-a-b--c.json",
	}
	for path, want := range tests {
		if got := s.gameFile(path); got != want {
			t.Errorf("%s: got %s, want %s", path, got, want)
		}
	}
}
