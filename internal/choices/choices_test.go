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

const wonder = "/roms/Super Mario Bros. Wonder [010015100B514000].nup"

// nup is the Switch game at path, as recognised: a NUP file.
func nup(path string) systems.File {
	return systems.File{Path: path, System: systems.SwitchID, Kind: systems.KindGame, Format: systems.FormatNUP}
}

// formatStore is a store over two emulators of the Switch: Eden (eden, the default, and eden-nightly), which reads
// no NUP file, and Banana Native, which reads nothing else.
func formatStore(t *testing.T) Store {
	t.Helper()
	everywhere := catalog.Install{Type: catalog.InstallTypeAppImage, Origins: []catalog.Origin{{Type: "forgejo",
		Files: map[platform.Arch]*regexp.Regexp{platform.Current(): regexp.MustCompile("x")}}}}
	root := t.TempDir()
	return Store{Games: filepath.Join(root, "games"), Systems: filepath.Join(root, "systems"), Arch: platform.Current(),
		Builds: emulators.NewBuilds(catalog.Catalog{
			Emulators: map[string]catalog.Entry{
				"eden":          {Adapter: "eden", Install: everywhere},
				"eden-nightly":  {Adapter: "eden", Install: everywhere},
				"banana-native": {Adapter: "banana-native", Install: everywhere},
			},
			Defaults: map[string]map[platform.Arch]string{"switch": {platform.Current(): "eden"}},
		}, emulators.Finder{})}
}

// wantPick fails unless pick gives game to build, from source.
func wantPick(t *testing.T, pick func(systems.File) (Pick, bool, error), game systems.File, build string, source Source) {
	t.Helper()
	if p, ok, err := pick(game); err != nil || !ok || p.Build.ID != build || p.Source != source {
		t.Errorf("%s: got %s (%s), %v, %v; want %s (%s)", game.Format, p.Build.ID, p.Source, ok, err, build, source)
	}
}

func TestTheDefaultIsTheFirstBuildThatReadsTheFormat(t *testing.T) {
	s := formatStore(t)
	wantPick(t, s.Pick, nsp(celeste), "eden", SourceDefault)
	wantPick(t, s.Pick, nup(wonder), "banana-native", SourceDefault)
}

func TestPickSkipsASystemChoiceThatDoesNotReadTheFormat(t *testing.T) {
	s := formatStore(t)
	if err := s.UseForSystem(systems.SwitchID, Choice{Emulator: "eden-nightly"}); err != nil {
		t.Fatal(err)
	}
	wantPick(t, s.Pick, nsp(celeste), "eden-nightly", SourceSystem)
	wantPick(t, s.Pick, nup(wonder), "banana-native", SourceDefault)
}

func TestPickSkipsAGameChoiceThatDoesNotReadItsFormat(t *testing.T) {
	s := formatStore(t)
	if err := s.UseForGame(wonder, Choice{Emulator: "eden"}); err != nil {
		t.Fatal(err)
	}
	wantPick(t, s.Pick, nup(wonder), "banana-native", SourceDefault)
}

func TestPickTakesAGameChoiceThatReadsItsFormat(t *testing.T) {
	s := formatStore(t)
	if err := s.UseForGame(wonder, Choice{Emulator: "banana-native"}); err != nil {
		t.Fatal(err)
	}
	wantPick(t, s.Pick, nup(wonder), "banana-native", SourceGame)
}

// wantSystemPick fails unless the Switch's games, no game in particular, run with build, from source.
func wantSystemPick(t *testing.T, s Store, build string, source Source) {
	t.Helper()
	if p, ok, err := s.SystemPick(systems.SwitchID); err != nil || !ok || p.Build.ID != build || p.Source != source {
		t.Errorf("got %s (%s), %v, %v; want %s (%s)", p.Build.ID, p.Source, ok, err, build, source)
	}
}

// With no game in particular, the system's emulator is the default of its games whatever their format.
func TestSystemPickIsTheSystemsDefault(t *testing.T) {
	wantSystemPick(t, formatStore(t), "eden", SourceDefault)
}

func TestSystemPickIsTheSystemsChoice(t *testing.T) {
	s := formatStore(t)
	if err := s.UseForSystem(systems.SwitchID, Choice{Emulator: "eden-nightly"}); err != nil {
		t.Fatal(err)
	}
	wantSystemPick(t, s, "eden-nightly", SourceSystem)
}

// A choice for the whole system that reads none of the formats its default reads is not one: a file written by hand,
// or by an armcade that knew other formats.
func TestSystemPickSkipsAChoiceThatStrandsAFormat(t *testing.T) {
	s := formatStore(t)
	if err := s.UseForSystem(systems.SwitchID, Choice{Emulator: "banana-native"}); err != nil {
		t.Fatal(err)
	}
	wantSystemPick(t, s, "eden", SourceDefault)
}

func TestPickSkipsASystemChoiceThatStrandsAFormat(t *testing.T) {
	s := formatStore(t)
	if err := s.UseForSystem(systems.SwitchID, Choice{Emulator: "banana-native"}); err != nil {
		t.Fatal(err)
	}
	wantPick(t, s.Pick, nup(wonder), "banana-native", SourceDefault)
}

// A listing's picker answers as Pick does, for games with and without a choice of their own.
func TestPickerAnswersAsPick(t *testing.T) {
	s := formatStore(t)
	if err := s.UseForSystem(systems.SwitchID, Choice{Emulator: "eden-nightly"}); err != nil {
		t.Fatal(err)
	}
	if err := s.UseForGame(celeste, Choice{Emulator: "eden"}); err != nil {
		t.Fatal(err)
	}
	pick, err := s.Picker()
	if err != nil {
		t.Fatal(err)
	}
	wantPick(t, pick, nsp(celeste), "eden", SourceGame)
	wantPick(t, pick, nsp("/roms/Hades.nsp"), "eden-nightly", SourceSystem)
	wantPick(t, pick, nup(wonder), "banana-native", SourceDefault)
}

// An emulator that knows it does not run a game leaves it to the next one that does; the game's own choice stays.
func TestPickPassesOverAnEmulatorThatDoesNotRunTheGame(t *testing.T) {
	const other = "/run/media/armada/SD/ROMs/switch/Other.nsp"
	runs := map[string]map[string]Support{celeste: {"eden-nightly": Unsupported}, other: {"eden-nightly": Supported}}
	all := map[string]Support{"eden-nightly": Unsupported, "eden": Unsupported}
	for _, c := range []struct {
		name             string
		support          map[string]Support // of celeste
		own              string
		emulator, passed string
		source           Source
	}{
		{"the system's choice", runs[celeste], "", "eden", "eden-nightly", SourceDefault},
		{"the game's own choice", runs[celeste], "eden-nightly", "eden-nightly", "", SourceGame},
		{"none runs it", all, "", "eden-nightly", "", SourceSystem},
		{"the next cannot tell until installed", map[string]Support{"eden-nightly": Unsupported, "eden": SupportUnknown}, "",
			"eden-nightly", "", SourceSystem},
	} {
		s := testStore(t)
		s.Supports = func(b emulators.Build, game systems.File) Support {
			if game.Path == celeste {
				return c.support[b.ID]
			}
			return runs[other][b.ID]
		}
		if err := s.UseForSystem(systems.SwitchID, Choice{Emulator: "eden-nightly"}); err != nil {
			t.Fatal(err)
		}
		if c.own != "" {
			if err := s.UseForGame(celeste, Choice{Emulator: c.own}); err != nil {
				t.Fatal(err)
			}
		}
		listed, err := s.Picker()
		if err != nil {
			t.Fatal(err)
		}
		for name, pick := range map[string]func(systems.File) (Pick, bool, error){"Pick": s.Pick, "Picker": listed} {
			if p, ok, err := pick(nsp(other)); err != nil || !ok || p.Build.ID != "eden-nightly" || p.PassedOver != "" {
				t.Errorf("%s, %s: the other game got %+v, %v, %v", c.name, name, p, ok, err)
			}
			p, ok, err := pick(nsp(celeste))
			if err != nil || !ok || p.Build.ID != c.emulator || p.PassedOver != c.passed || p.Source != c.source {
				t.Errorf("%s, %s: got %+v, %v, %v; want %s (%s), passing over %q", c.name, name, p, ok, err, c.emulator,
					c.source, c.passed)
			}
		}
	}
}

// Support is each build's: when the default's emulator is active in a build that does not run the game, the default
// itself does.
func TestPickTakesTheBuildThatRunsTheGame(t *testing.T) {
	s := testStore(t)
	s.Installed = map[string]bool{"eden-nightly": true}
	s.Supports = func(b emulators.Build, _ systems.File) Support {
		if b.ID == "eden-nightly" {
			return Unsupported
		}
		return Supported
	}
	if p, ok, err := s.Pick(nsp(celeste)); err != nil || !ok || p.Build.ID != "eden" || p.PassedOver != "eden-nightly" {
		t.Errorf("got %+v, %v, %v; want eden, passing over eden-nightly", p, ok, err)
	}
}
