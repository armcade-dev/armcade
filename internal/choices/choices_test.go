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

// nsp is the Switch game at path, as recognised: a package.
func nsp(path string) systems.File {
	return systems.File{Path: path, System: systems.SwitchID, Kind: systems.KindGame, Format: systems.FormatNSP}
}

func testStore(t *testing.T) Store {
	t.Helper()
	everywhere := []catalog.Origin{{Type: "forgejo", Files: map[platform.Arch]*regexp.Regexp{platform.Current(): regexp.MustCompile("x")}}}
	builds := emulators.NewBuilds(catalog.Catalog{
		Emulators: map[string]catalog.Entry{
			"eden":         {Adapter: "eden", Install: catalog.Install{Type: catalog.InstallTypeAppImage, Origins: everywhere}},
			"eden-nightly": {Adapter: "eden", Install: catalog.Install{Type: catalog.InstallTypeAppImage, Origins: everywhere}},
			"eden-x86":     {Adapter: "eden", Install: catalog.Install{Type: catalog.InstallTypeAppImage}}, // built for no architecture this test runs on
			// RetroArch's builds: snes9x, then bsnes, for snes games.
			"frontend":         {Adapter: "retroarch", Install: catalog.Install{Type: catalog.InstallTypeAppImage, Origins: everywhere}},
			"frontend-nightly": {Adapter: "retroarch", Install: catalog.Install{Type: catalog.InstallTypeAppImage, Origins: everywhere}},
		},
		Defaults: map[string]map[platform.Arch]string{"switch": {platform.Current(): "eden"},
			"snes": {platform.Current(): "frontend"}},
	}, emulators.Finder{})
	root := t.TempDir()
	return Store{Games: filepath.Join(root, "games"), Systems: filepath.Join(root, "systems"), Builds: builds,
		Arch: platform.Current()}
}

func TestPick(t *testing.T) {
	s := testStore(t)
	steps := []struct {
		do       func() error
		emulator string
		source   Source
	}{
		{nil, "eden", SourceDefault},
		{func() error { return s.UseForSystem(systems.SwitchID, Choice{Emulator: "eden-nightly"}) }, "eden-nightly", SourceSystem},
		{func() error { return s.UseForGame(celeste, Choice{Emulator: "eden"}) }, "eden", SourceGame},
		{func() error { return s.UseForGame(celeste, Choice{Emulator: "gone"}) }, "eden-nightly", SourceSystem},
		{func() error { return s.UseForGame(celeste, Choice{Emulator: "eden-x86"}) }, "eden-nightly", SourceSystem},
		{func() error { return s.ForgetSystem(systems.SwitchID) }, "eden", SourceDefault},
		{func() error { return s.ForgetGame(celeste) }, "eden", SourceDefault},
	}
	for i, st := range steps {
		if st.do != nil {
			if err := st.do(); err != nil {
				t.Fatal(err)
			}
		}
		p, ok, err := s.Pick(nsp(celeste))
		if err != nil || !ok || p.Build.ID != st.emulator || p.Source != st.source {
			t.Errorf("step %d: got %+v, %v, %v; want %s (%s)", i, p, ok, err, st.emulator, st.source)
		}
	}
	for _, dir := range []string{s.Games, s.Systems} {
		if entries, _ := os.ReadDir(dir); len(entries) != 0 {
			t.Errorf("forgetting leaves %v", entries)
		}
	}
}

// Without a choice, the build of the default's emulator armcade installed runs a system's games.
func TestSystemPickTakesTheInstalledBuild(t *testing.T) {
	s := testStore(t)
	s.Installed = map[string]bool{"eden-nightly": true}
	if p, ok, err := s.SystemPick(systems.SwitchID); err != nil || !ok || p.Build.ID != "eden-nightly" || p.Source != SourceDefault {
		t.Errorf("got %+v, %v, %v; want eden-nightly (default)", p, ok, err)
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

func TestAVersionAnOlderArmcadeChoseIsIgnored(t *testing.T) {
	s := testStore(t)
	if err := os.MkdirAll(s.Games, 0o700); err != nil {
		t.Fatal(err)
	}
	old := `{"emulator": "eden-nightly", "version": "v0.1"}`
	if err := os.WriteFile(s.gameFile(celeste), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	if p, ok, err := s.Pick(nsp(celeste)); err != nil || !ok || p.Build.ID != "eden-nightly" {
		t.Errorf("got %+v, %v, %v; want eden-nightly", p, ok, err)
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

func TestMoveGameCarriesItsChoice(t *testing.T) {
	s := testStore(t)
	moved := "/roms/switch/Celeste moved.nsp"
	if err := s.MoveGame(celeste, moved); err != nil {
		t.Fatalf("a game without a choice: %v", err)
	}
	if err := s.UseForGame(celeste, Choice{Emulator: "eden-nightly"}); err != nil {
		t.Fatal(err)
	}
	if err := s.MoveGame(celeste, moved); err != nil {
		t.Fatal(err)
	}
	if p, _, _ := s.Pick(nsp(moved)); p.Source != SourceGame || p.Build.ID != "eden-nightly" {
		t.Errorf("the moved game: got %+v, want its own choice", p)
	}
	if p, _, _ := s.Pick(nsp(celeste)); p.Source == SourceGame {
		t.Errorf("the old path still has a choice: %+v", p)
	}
}

const smw = "/roms/snes/Super Mario World.sfc"

func TestPickACore(t *testing.T) {
	s := testStore(t)
	steps := []struct {
		do         func() error
		emulator   string
		core       string
		source     Source
		coreSource Source
	}{
		{nil, "frontend", "snes9x", SourceDefault, SourceDefault},
		{func() error { return s.UseForSystem("snes", Choice{Emulator: "frontend", Core: "bsnes"}) },
			"frontend", "bsnes", SourceSystem, SourceSystem},
		{func() error { return s.UseForGame(smw, Choice{Emulator: "frontend"}) }, // the system's core
			"frontend", "bsnes", SourceGame, SourceSystem},
		{func() error { return s.UseForGame(smw, Choice{Emulator: "frontend", Core: "mesen-s"}) }, // not recommended
			"frontend", "mesen-s", SourceGame, SourceGame},
		{func() error { return s.UseForGame(smw, Choice{Emulator: "frontend", Core: "../x"}) }, // not a core's name
			"frontend", "bsnes", SourceGame, SourceSystem},
		{func() error { return s.UseForGame(smw, Choice{Emulator: "frontend-nightly"}) }, // another build, same program
			"frontend-nightly", "bsnes", SourceGame, SourceSystem},
		{func() error { return s.UseForSystem("snes", Choice{Emulator: "eden"}) }, // runs no snes: skipped
			"frontend-nightly", "snes9x", SourceGame, SourceDefault},
		{func() error { return s.ForgetGame(smw) }, "frontend", "snes9x", SourceDefault, SourceDefault},
	}
	for i, st := range steps {
		if st.do != nil {
			if err := st.do(); err != nil {
				t.Fatal(err)
			}
		}
		p, ok, err := s.Pick(systems.File{Path: smw, System: "snes"})
		if err != nil || !ok || p.Build.ID != st.emulator || p.Core != st.core || p.Source != st.source ||
			p.CoreSource != st.coreSource {
			t.Errorf("step %d: got %+v, %v, %v; want %s (%s) with %s (%s)", i, p, ok, err, st.emulator, st.source,
				st.core, st.coreSource)
		}
	}
	if err := s.UseForGame(celeste, Choice{Emulator: "eden", Core: "snes9x"}); err != nil {
		t.Fatal(err)
	}
	if p, _, _ := s.Pick(nsp(celeste)); p.Core != "" || p.CoreSource != "" {
		t.Errorf("a build loading no core: got %+v", p)
	}
}
