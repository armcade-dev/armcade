package emulators

import (
	"cmp"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/state"
	"github.com/armcade-dev/armcade/internal/systems"
)

// The shader a core's games are drawn with (video_shader) is the preset RetroArch loads by itself
// (auto_shaders_enable, which Prepare pins) from config/, the first it finds: <Core>/<game>.slangp, then
// <Core>/<Core>.slangp. Armcade writes those two, as RetroArch's menu does when a preset is saved for a game or a
// core: a "#reference" to a preset under shaders/, or no shader at all (retroarchNoShader). <Core> is the name the
// core gives itself (retroarchLibrary), <game> the name of the file RetroArch is handed, without its extension.
const (
	retroarchPresetExt = ".slangp"
	retroarchReference = "#reference "
)

// retroarchNoShader is the preset that draws the picture as it is: one pass of the stock shader among the ones
// installed at shaders. A preset without passes ("shaders = 0") crashes RetroArch 1.22.2 on glcore.
func retroarchNoShader(shaders string) string {
	return "shaders = \"1\"\nshader0 = \"" + filepath.Join(shaders, "stock.slang") + "\"\n"
}

// screen is the display a system's games were drawn for, which says the shaders that suit them.
type screen string

const (
	screenCRT screen = "crt" // a television
	screenLCD screen = "lcd" // a handheld's own
)

// retroarchRecommendedShaders are the presets armcade recommends for each screen, best first: those guides to
// RetroArch name today. All run a SNES game at nine times its speed or more on an Odin 3 at 1080p; crt-royale comes
// after the other CRTs as it adds seconds to every start. One that is not installed is not listed.
var retroarchRecommendedShaders = map[screen][]string{
	screenCRT: {"crt/crt-guest-advanced.slangp", "crt/crt-guest-advanced-fast.slangp", "crt/crt-hyllian.slangp",
		"crt/crt-geom.slangp", "crt/zfast-crt.slangp", "crt/crt-royale.slangp",
		"pixel-art-scaling/sharp-bilinear-2x-prescale.slangp"},
	screenLCD: {"handheld/lcd3x.slangp", "handheld/lcd-grid-v2.slangp",
		"pixel-art-scaling/sharp-bilinear-2x-prescale.slangp"},
}

// retroarchScreens are the systems a shader is recommended for: those of pixel art. A system of 3D games drawn
// above its resolution (N64, PlayStation, Dreamcast, Xbox) has none: a CRT's mask undoes what render_scale gives.
var retroarchScreens = map[systems.ID]screen{
	"nes": screenCRT, "snes": screenCRT, "megadrive": screenCRT, "mastersystem": screenCRT, "sg-1000": screenCRT,
	"segacd": screenCRT, "sega32x": screenCRT, "pcengine": screenCRT, "atari2600": screenCRT, "atari7800": screenCRT,
	"gb": screenLCD, "gbc": screenLCD, "gba": screenLCD, "gamegear": screenLCD, "atarilynx": screenLCD,
	"ngp": screenLCD, "ngpc": screenLCD, "wonderswan": screenLCD, "wonderswancolor": screenLCD,
}

// retroarchRecommended returns the presets recommended at a place: its system's (a game's), else those of every
// system its core runs; none without either.
func retroarchRecommended(at Place) []string {
	of := []systems.ID{at.System}
	if at.System == "" {
		cores := retroarchCoreList()
		if i := slices.IndexFunc(cores, func(c Core) bool { return c.ID == at.Core }); i >= 0 {
			of = cores[i].Systems
		}
	}
	var out []string
	for _, s := range of {
		out = append(out, retroarchRecommendedShaders[retroarchScreens[s]]...)
	}
	return out
}

func retroarchShaderSetting() config.Setting {
	return config.Setting{Spec: vocabulary(config.VideoShader), AnyCore: true,
		Native: "config/{core}/{core}.slangp, a game's config/{core}/{game}.slangp"}
}

// retroarchShaders is where the slang presets are: the resource video_shader_dir names.
func retroarchShaders(home Home) string { return filepath.Join(retroarchData(home), "shaders") }

// Presets lists every slang preset under shaders/, by its path there.
func (RetroArch) Presets(home Home, at Place, key string) ([]Preset, error) {
	presets := []Preset{}
	recommended := retroarchRecommended(at)
	if key != config.VideoShader {
		return presets, nil
	}
	// The folder may be a link to another disk, which WalkDir does not follow.
	root, err := filepath.EvalSymlinks(retroarchShaders(home))
	if errors.Is(err, fs.ErrNotExist) { // not there before RetroArch's resources are installed
		return presets, nil
	}
	if err != nil {
		return nil, err
	}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil && path != root {
			return nil // a folder that cannot be read hides its own presets alone
		}
		if err != nil || d.IsDir() || filepath.Ext(path) != retroarchPresetExt {
			return err
		}
		rel, err := filepath.Rel(root, path)
		value := filepath.ToSlash(rel)
		presets = append(presets, Preset{Value: value, Recommended: slices.Contains(recommended, value)})
		return err
	})
	if err != nil {
		return nil, err
	}
	// The recommended first, in their own order; the rest by value.
	rank := func(p Preset) int {
		if i := slices.Index(recommended, p.Value); i >= 0 {
			return i
		}
		return len(recommended)
	}
	slices.SortFunc(presets, func(a, b Preset) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a.Value, b.Value))
	})
	return presets, nil
}

// retroarchLibrary returns the name core gives itself (its library_name), after which RetroArch names the core's
// folder in config/: the one armcade knows of a core (with its options, or as its Library), else the corename of the
// core's .info. A core without one is not installed.
func retroarchLibrary(home Home, core string) (string, error) {
	if c, ok := retroarchOptions[core]; ok {
		return c.library, nil
	}
	cores := retroarchCoreList()
	if i := slices.IndexFunc(cores, func(c Core) bool { return c.ID == core }); i >= 0 && cores[i].Library != "" {
		return cores[i].Library, nil
	}
	info, err := readRetroarchCfg(filepath.Join(retroarchData(home), "info", core+coreInfoSuffix))
	if err != nil {
		return "", err
	}
	name, _ := info.get("corename")
	if name == "" || name != filepath.Base(name) { // it names a folder
		return "", CoreMissing(RetroArch{}, core)
	}
	return name, nil
}

// retroarchPresetFile is the preset RetroArch loads for at: its core's, or with a game's file (Path) the game's.
func retroarchPresetFile(home Home, at Place) (string, error) {
	library, err := retroarchLibrary(home, at.Core)
	if err != nil {
		return "", err
	}
	name := library
	if at.Path != "" {
		name = strings.TrimSuffix(filepath.Base(at.Path), filepath.Ext(at.Path))
	}
	return filepath.Join(retroarchRoot(home), retroarchFolders["rgui_config_directory"], library,
		name+retroarchPresetExt), nil
}

// readRetroarchShader reads the preset of at into values: nothing without a file, the preset under shaders/ it
// refers to and nothing else, off for retroarchNoShader; anything else, as saved from RetroArch's menu with
// parameters of its own, is stored under the file's name. A core without .info has no folder to hold one: a
// settings screen still reads, and only setting a shader fails.
func readRetroarchShader(home Home, at Place, values map[string]string) error {
	file, err := retroarchPresetFile(home, at)
	if errs.CodeOf(err) == errs.CodeCoreMissing {
		return nil
	}
	if err != nil {
		return err
	}
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if v, ok := retroarchPresetValue(home, file, strings.TrimSpace(string(data))); ok {
		values[config.VideoShader] = v
	} else {
		values[config.StoredKey(config.VideoShader)] = filepath.Base(file)
	}
	return nil
}

// retroarchPresetValue returns armcade's value for text, what the preset at file holds: one line.
func retroarchPresetValue(home Home, file, text string) (string, bool) {
	shaders := retroarchShaders(home)
	if text == strings.TrimSpace(retroarchNoShader(shaders)) {
		return config.PresetOff, true
	}
	if strings.Contains(text, "\n") {
		return "", false
	}
	ref, ok := strings.CutPrefix(text, retroarchReference)
	if !ok {
		return "", false
	}
	ref = strings.Trim(strings.TrimSpace(ref), `"`)
	// RetroArch writes it from the user's home or from the preset's folder, whichever is shorter.
	if fromHome, ok := strings.CutPrefix(ref, "~/"); ok {
		ref = filepath.Join(home.User, fromHome)
	} else if !filepath.IsAbs(ref) {
		ref = filepath.Join(filepath.Dir(file), ref)
	}
	rel, err := filepath.Rel(shaders, ref)
	if err != nil || !filepath.IsLocal(rel) || filepath.Ext(rel) != retroarchPresetExt {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// applyRetroarchShader writes value as the preset of at; "" removes the file, whatever it held: a game takes its
// core's again, a core none.
func applyRetroarchShader(home Home, at Place, value string) error {
	file, err := retroarchPresetFile(home, at)
	if err != nil {
		return err
	}
	switch value {
	case "":
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	case config.PresetOff:
		return state.WriteFile(file, []byte(retroarchNoShader(retroarchShaders(home))), 0o644)
	}
	preset := filepath.Join(retroarchShaders(home), filepath.FromSlash(value))
	return state.WriteFile(file, []byte(retroarchReference+`"`+preset+`"`+"\n"), 0o644)
}
