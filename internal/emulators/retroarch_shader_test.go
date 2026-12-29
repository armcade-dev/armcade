package emulators

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/errs"
)

// shaderHome is a home with slang presets installed and the .info of Snes9x, which names its folder in config/.
func shaderHome(t *testing.T) Home {
	t.Helper()
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	files := map[string]string{
		"info/snes9x_libretro.info":       "display_name = \"Nintendo - SNES / SFC (Snes9x - Current)\"\ncorename = \"Snes9x\"\n",
		"shaders/crt/zfast-crt.slangp":    "shaders = \"1\"\n",
		"shaders/crt/crt-mattias.slangp":  "shaders = \"12\"\n",
		"shaders/handheld/lcd3x.slangp":   "shaders = \"1\"\n",
		"shaders/crt/shaders/zfast.slang": "#version 450\n",
		"shaders/stock.slang":             "#version 450\n",
	}
	for name, data := range files {
		path := filepath.Join(home.Data, "retroarch", name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

// A shader is recommended for the screen its games were drawn for: a core's systems', or a game's system alone.
func TestRetroArchListsTheInstalledPresetsRecommendedFirst(t *testing.T) {
	home := shaderHome(t)
	crt, lcd, mattias := "crt/zfast-crt.slangp", "handheld/lcd3x.slangp", "crt/crt-mattias.slangp"
	for name, tt := range map[string]struct {
		at   Place
		want []Preset
	}{
		"a core of a console":      {Place{Core: "snes9x"}, []Preset{{crt, true}, {mattias, false}, {lcd, false}}},
		"a core of a handheld":     {Place{Core: "gambatte"}, []Preset{{lcd, true}, {mattias, false}, {crt, false}}},
		"a core of both":           {Place{Core: "genesis_plus_gx"}, []Preset{{crt, true}, {lcd, true}, {mattias, false}}},
		"a game on a core of both": {Place{Core: "genesis_plus_gx", System: "gamegear"}, []Preset{{lcd, true}, {mattias, false}, {crt, false}}},
		"a core of 3D games":       {Place{Core: "swanstation"}, []Preset{{mattias, false}, {crt, false}, {lcd, false}}},
		"no core":                  {Place{}, []Preset{{mattias, false}, {crt, false}, {lcd, false}}},
	} {
		got, err := RetroArch{}.Presets(home, tt.at, config.VideoShader)
		if err != nil || !slices.Equal(got, tt.want) {
			t.Errorf("%s: presets %+v, %v; want %+v", name, got, err, tt.want)
		}
	}
	// Before RetroArch's resources are installed there are none.
	if got, err := (RetroArch{}).Presets(Home{Data: t.TempDir()}, Place{}, config.VideoShader); err != nil || got == nil || len(got) != 0 {
		t.Errorf("without shaders/: %+v, %v", got, err)
	}
}

func TestRetroArchKeepsAShaderAsThePresetItLoadsForACoreOrAGame(t *testing.T) {
	home := shaderHome(t)
	folder := filepath.Join(home.Config, "retroarch", "config", "Snes9x")
	zfast := "#reference \"" + filepath.Join(home.Data, "retroarch", "shaders", "crt", "zfast-crt.slangp") + "\"\n"
	for name, tt := range map[string]struct {
		at   Place
		file string
	}{
		"core": {Place{Core: "snes9x"}, "Snes9x.slangp"},
		// A game's is named after its file, identity or not.
		"game": {Place{Core: "snes9x", Path: "/roms/Super Mario World (Europe).sfc"}, "Super Mario World (Europe).slangp"},
	} {
		file := filepath.Join(folder, tt.file)
		apply := func(value string) {
			t.Helper()
			if err := (RetroArch{}).ApplySettings(home, tt.at, map[string]string{config.VideoShader: value}); err != nil {
				t.Fatalf("%s: set %q: %v", name, value, err)
			}
		}
		read := func() map[string]string {
			t.Helper()
			got, err := RetroArch{}.ReadSettings(home, tt.at)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			return got
		}
		if got := read(); len(got) != 0 {
			t.Errorf("%s: before: %v", name, got)
		}
		apply("crt/zfast-crt.slangp")
		if got := readFile(t, file); got != zfast {
			t.Errorf("%s: %s holds %q, want %q", name, file, got, zfast)
		}
		if got := read(); !maps.Equal(got, map[string]string{config.VideoShader: "crt/zfast-crt.slangp"}) {
			t.Errorf("%s: read back %v", name, got)
		}
		apply("off")
		stock := filepath.Join(home.Data, "retroarch", "shaders", "stock.slang")
		if got := readFile(t, file); got != "shaders = \"1\"\nshader0 = \""+stock+"\"\n" {
			t.Errorf("%s: off: %q", name, got)
		}
		if got := read(); !maps.Equal(got, map[string]string{config.VideoShader: "off"}) {
			t.Errorf("%s: off reads %v", name, got)
		}
		// Saved from RetroArch's menu with a parameter of its own: not armcade's value, and kept by its name.
		if err := os.WriteFile(file, []byte(zfast+"BLURSCALEX = \"0.45\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := read(); !maps.Equal(got, map[string]string{config.StoredKey(config.VideoShader): tt.file}) {
			t.Errorf("%s: RetroArch's own preset reads %v", name, got)
		}
		apply("")
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Errorf("%s: unset leaves the file: %v", name, err)
		}
		if got := read(); len(got) != 0 {
			t.Errorf("%s: after unset: %v", name, got)
		}
		apply("") // nothing to remove
	}
}

// The folder may be a link to another disk, and one folder that cannot be read does not hide the others.
func TestRetroArchPresetsOfALinkedFolder(t *testing.T) {
	home := shaderHome(t)
	shaders, disk := filepath.Join(home.Data, "retroarch", "shaders"), filepath.Join(t.TempDir(), "shaders")
	if err := os.Rename(shaders, disk); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(disk, shaders); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(disk, "closed"), 0); err != nil {
		t.Fatal(err)
	}
	presets, err := RetroArch{}.Presets(home, Place{}, config.VideoShader)
	if err != nil || len(presets) != 3 || presets[0].Value != "crt/crt-mattias.slangp" {
		t.Errorf("got %v, %v", presets, err)
	}
}

// A game's preset is its own file: its core's is not read as the game's, nor touched by it.
func TestRetroArchAGamesShaderIsApartFromItsCores(t *testing.T) {
	home := shaderHome(t)
	core, game := Place{Core: "snes9x"}, Place{Core: "snes9x", Path: "/roms/F-Zero.sfc"}
	if err := (RetroArch{}).ApplySettings(home, core, map[string]string{config.VideoShader: "handheld/lcd3x.slangp"}); err != nil {
		t.Fatal(err)
	}
	if got, err := (RetroArch{}).ReadSettings(home, game); err != nil || len(got) != 0 {
		t.Errorf("the game's own: %v, %v", got, err)
	}
	if err := (RetroArch{}).ApplySettings(home, game, map[string]string{config.VideoShader: "off"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := (RetroArch{}).ReadSettings(home, core); got[config.VideoShader] != "handheld/lcd3x.slangp" {
		t.Errorf("the core's after the game's: %v", got)
	}
}

func TestRetroArchReadsAPresetRetroArchSaved(t *testing.T) {
	home := shaderHome(t)
	home.User = filepath.Dir(home.Data)
	file := filepath.Join(home.Config, "retroarch", "config", "Snes9x", "Snes9x.slangp")
	shaders := filepath.Join(home.Data, "retroarch", "shaders")
	relative, err := filepath.Rel(filepath.Dir(file), filepath.Join(shaders, "crt", "crt-mattias.slangp"))
	if err != nil {
		t.Fatal(err)
	}
	for content, want := range map[string]map[string]string{
		// RetroArch refers to the preset from the user's home or the folder of the one it saves: the shorter.
		"#reference \"~/" + filepath.Base(home.Data) + "/retroarch/shaders/crt/crt-mattias.slangp\"\n": {
			config.VideoShader: "crt/crt-mattias.slangp"},
		"#reference \"~/mine.slangp\"\n":           {config.StoredKey(config.VideoShader): "Snes9x.slangp"},
		"#reference \"" + relative + "\"\n":        {config.VideoShader: "crt/crt-mattias.slangp"},
		"#reference \"/elsewhere/mine.slangp\"\n":  {config.StoredKey(config.VideoShader): "Snes9x.slangp"},
		"shaders = \"1\"\nshader0 = \"x.slang\"\n": {config.StoredKey(config.VideoShader): "Snes9x.slangp"},
		"": {config.StoredKey(config.VideoShader): "Snes9x.slangp"},
	} {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if got, err := (RetroArch{}).ReadSettings(home, Place{Core: "snes9x"}); err != nil || !maps.Equal(got, want) {
			t.Errorf("%q reads %v, %v; want %v", content, got, err, want)
		}
	}
}

// A core's folder in config/ is named as the core names itself: armcade knows it of a core with options, and reads
// the .info of any other; without one the core is not installed: it reads as unset and takes no shader.
func TestRetroArchNamesACoresPresetAfterItsLibrary(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	if err := (RetroArch{}).ApplySettings(home, Place{Core: "swanstation"}, map[string]string{config.VideoShader: "off"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home.Config, "retroarch", "config", "SwanStation", "SwanStation.slangp")); err != nil {
		t.Error(err)
	}
	if got, err := (RetroArch{}).ReadSettings(home, Place{Core: "swanstation"}); err != nil || got[config.VideoShader] != "off" {
		t.Errorf("with the core's options: %v, %v", got, err)
	}
	// The three bsnes-mercury profiles call themselves the same, whatever their .info says.
	if err := (RetroArch{}).ApplySettings(home, Place{Core: "bsnes_mercury_accuracy"}, map[string]string{config.VideoShader: "off"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home.Config, "retroarch", "config", "bsnes-mercury", "bsnes-mercury.slangp")); err != nil {
		t.Error(err)
	}
	// Cores whose .info says another name than they do.
	for core, want := range map[string]string{"meteor": "Meteor GBA", "tia": "tia", "holani": "holani"} {
		if got, err := retroarchLibrary(home, core); err != nil || got != want {
			t.Errorf("%s: %q, %v, want %q", core, got, err, want)
		}
	}
	err := RetroArch{}.ApplySettings(home, Place{Core: "snes9x"}, map[string]string{config.VideoShader: "off"})
	if errs.CodeOf(err) != errs.CodeCoreMissing {
		t.Errorf("a core without .info: %v, want %s", err, errs.CodeCoreMissing)
	}
	if got, err := (RetroArch{}).ReadSettings(home, Place{Core: "snes9x"}); err != nil || len(got) != 0 {
		t.Errorf("reading a core without .info: %v, %v, want nothing", got, err)
	}
}
