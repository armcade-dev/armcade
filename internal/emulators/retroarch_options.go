package emulators

import (
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/armcade-dev/armcade/internal/config"
)

// retroarchCoreOptions are the settings of a core armcade offers: each of the vocabulary, written as the core's own
// options. RetroArch keeps a core's options in config/<library>/<library>.opt (global_core_options off, which
// Prepare pins), library being the name the core gives itself; a missing option is at the core's default.
// Keys and values are the cores' (libretro_core_options.h in each core's source).
type retroarchCoreOptions struct {
	library string
	options []retroarchOption
}

// retroarchOption is one setting of a core: each of armcade's values with the core options it writes, several when
// one value needs them all (SwanStation's widescreen hack draws wide only with a 16:9 picture).
type retroarchOption struct {
	setting string
	def     string // the core's default, in armcade's values; "" when it has none of them
	values  map[string]map[string]string
	// auto is what the core writes for a default armcade has no value for: it reads unset. RetroArch saves every
	// option of a core, at its default too, when it unloads it.
	auto map[string]string
}

var retroarchOptions = map[string]retroarchCoreOptions{
	"swanstation": {"SwanStation", []retroarchOption{
		{config.RenderScale, "1", scaleOptions("swanstation_GPU_ResolutionScale", 16), nil},
		{config.Widescreen, "off", map[string]map[string]string{
			"on":  {"swanstation_GPU_WidescreenHack": "true", "swanstation_Display_AspectRatio": "16:9"},
			"off": {"swanstation_GPU_WidescreenHack": "false"},
		}, nil},
	}},
	// GLideN64's options, its default renderer: at factor 0 (its default) it draws at a fixed 640x480.
	"mupen64plus_next": {"Mupen64Plus-Next", []retroarchOption{
		{config.RenderScale, "", scaleOptions("mupen64plus-EnableNativeResFactor", 8),
			map[string]string{"mupen64plus-EnableNativeResFactor": "0"}},
		{config.Widescreen, "off", map[string]map[string]string{
			"on":  {"mupen64plus-aspect": "16:9 adjusted"},
			"off": {"mupen64plus-aspect": "4:3"},
		}, nil},
	}},
	// Flycast's options keep the prefix of Reicast, the emulator it comes from.
	"flycast": {"Flycast", []retroarchOption{
		{config.RenderScale, "1", flycastResolutions(), nil},
		{config.Widescreen, "off", map[string]map[string]string{
			"on":  {"reicast_widescreen_hack": "enabled"},
			"off": {"reicast_widescreen_hack": "disabled"},
		}, nil},
	}},
	// hakuX-lr draws at twice the Xbox's resolution unless told. A game in 720p has a scale of its own
	// (hakux_render_scale_720p), left to the core's menu. Its language and video region default to "auto" (RetroArch's
	// language; PAL for European games, NTSC-M otherwise), which armcade has no value for; its screen format's auto is
	// widescreen for games known to have it, normal otherwise. Letterbox is left to the core's menu.
	"hakux-lr": {"hakuX-lr", []retroarchOption{
		{config.RenderScale, "2", scaleOptions("hakux_render_scale", 4), nil},
		{config.Language, "", oneOption("hakux_language", map[string]string{
			"en-US": "english", "ja": "japanese", "de-DE": "german", "fr-FR": "french", "es-ES": "spanish",
			"it-IT": "italian", "ko-KR": "korean", "zh-TW": "chinese", "pt-PT": "portuguese",
		}), map[string]string{"hakux_language": "auto"}},
		{config.Region, "", oneOption("hakux_video_region", map[string]string{
			"usa": "ntsc-m", "japan": "ntsc-j", "europe": "pal",
		}), map[string]string{"hakux_video_region": "auto"}},
		{config.AspectRatio, "auto", oneOption("hakux_screen_format", map[string]string{
			"auto": "auto", "4:3": "normal", "16:9": "widescreen",
		}), nil},
	}},
}

// oneOption maps each of armcade's values onto one core option, key, set to the core's value for it.
func oneOption(key string, values map[string]string) map[string]map[string]string {
	out := make(map[string]map[string]string, len(values))
	for value, core := range values {
		out[value] = map[string]string{key: core}
	}
	return out
}

// scaleOptions maps render scales 1 to n onto key's values, the multiple itself.
func scaleOptions(key string, n int) map[string]map[string]string {
	out := make(map[string]map[string]string, n)
	for i := 1; i <= n; i++ {
		out[strconv.Itoa(i)] = map[string]string{key: strconv.Itoa(i)}
	}
	return out
}

// flycastResolutions maps render scales onto Flycast's internal resolutions, multiples of the Dreamcast's 640x480.
func flycastResolutions() map[string]map[string]string {
	resolutions := map[string]string{
		"0.5": "320x240", "1": "640x480", "1.25": "800x600", "1.5": "960x720", "2": "1280x960", "2.25": "1440x1080",
		"2.5": "1600x1200", "3": "1920x1440", "4": "2560x1920", "5": "3200x2400", "6": "3840x2880", "7": "4480x3360",
		"8": "5120x3840", "9": "5760x4320", "10": "6400x4800", "11": "7040x5280", "12": "7680x5760",
		"13": "8320x6240", "14": "8960x6720", "15": "9600x7200", "16": "10240x7680",
	}
	out := make(map[string]map[string]string, len(resolutions))
	for scale, res := range resolutions {
		out[scale] = map[string]string{"reicast_internal_resolution": res}
	}
	return out
}

// retroarchOptionsFile is where RetroArch keeps the options of a core named library.
func retroarchOptionsFile(home Home, library string) string {
	return filepath.Join(retroarchRoot(home), retroarchFolders["rgui_config_directory"], library, library+".opt")
}

// retroarchCoreSettings declares the settings of every core with options, each for its core.
func retroarchCoreSettings() []config.Setting {
	var out []config.Setting
	for _, core := range slices.Sorted(maps.Keys(retroarchOptions)) {
		c := retroarchOptions[core]
		for _, o := range c.options {
			spec := vocabulary(o.setting)
			spec.Scopes = []config.Scope{config.ScopeEmulator}
			spec.Options = slices.DeleteFunc(slices.Clone(spec.Options), func(v string) bool {
				_, ok := o.values[v]
				return !ok
			})
			spec.Default = o.def
			out = append(out, config.Setting{Spec: spec, Cores: []string{core},
				Native: "config/" + c.library + "/" + c.library + ".opt " + strings.Join(o.keys(), ", ")})
		}
	}
	return out
}

// keys returns every core option the setting writes, sorted.
func (o retroarchOption) keys() []string {
	keys := map[string]struct{}{}
	for _, written := range o.values {
		for key := range written {
			keys[key] = struct{}{}
		}
	}
	return slices.Sorted(maps.Keys(keys))
}

// stored returns what f holds of the setting's own options (those every value sets) when no value of armcade's
// matches them, as the core holds it; false when f holds none, or the core's default (auto).
func (o retroarchOption) stored(f *retroarchCfg) (string, bool) {
	if o.isAuto(f) {
		return "", false
	}
	var held []string
	for _, key := range o.keys() {
		if got, ok := f.get(key); ok && o.everyValueSets(key) {
			held = append(held, got)
		}
	}
	return strings.Join(held, ", "), len(held) > 0
}

// isAuto says whether f holds the core's default that armcade has no value for.
func (o retroarchOption) isAuto(f *retroarchCfg) bool {
	for key, want := range o.auto {
		if got, ok := f.get(key); !ok || got != want {
			return false
		}
	}
	return len(o.auto) > 0
}

// everyValueSets says whether key is an option of each of the setting's values: the setting's own.
func (o retroarchOption) everyValueSets(key string) bool {
	for _, written := range o.values {
		if _, ok := written[key]; !ok {
			return false
		}
	}
	return true
}

// read returns the value whose options f holds, all of them; false when none does.
func (o retroarchOption) read(f *retroarchCfg) (string, bool) {
	for _, value := range slices.Sorted(maps.Keys(o.values)) {
		matches := true
		for key, want := range o.values[value] {
			if got, ok := f.get(key); !ok || got != want {
				matches = false
			}
		}
		if matches {
			return value, true
		}
	}
	return "", false
}

// write sets value's options; "" removes them: the core's defaults apply. It removes only the options of the value it
// replaces and those every value sets: an option only some value sets (SwanStation's 16:9 picture, with its
// widescreen hack) may have been set in the core's menu on its own, and stays.
func (o retroarchOption) write(f *retroarchCfg, value string) {
	current, _ := o.read(f)
	for _, key := range o.keys() {
		_, replaced := o.values[current][key]
		if replaced || o.everyValueSets(key) {
			f.delete(key)
		}
	}
	written := o.values[value]
	for _, key := range slices.Sorted(maps.Keys(written)) {
		f.set(key, written[key])
	}
}

// readCoreSettings reads core's options file.
func readCoreSettings(home Home, core string) (map[string]string, error) {
	values := map[string]string{}
	c, ok := retroarchOptions[core]
	if !ok {
		return values, nil
	}
	f, err := readRetroarchCfg(retroarchOptionsFile(home, c.library))
	if err != nil {
		return nil, err
	}
	for _, o := range c.options {
		if v, ok := o.read(f); ok {
			values[o.setting] = v
		} else if raw, ok := o.stored(f); ok {
			values[config.StoredKey(o.setting)] = raw
		}
	}
	return values, nil
}

// applyCoreSettings writes values into core's options file.
func applyCoreSettings(home Home, core string, values map[string]string) error {
	c, ok := retroarchOptions[core]
	if !ok {
		return nil
	}
	return editRetroarchCfg(retroarchOptionsFile(home, c.library), func(f *retroarchCfg) {
		for _, o := range c.options {
			if v, ok := values[o.setting]; ok {
				o.write(f, v)
			}
		}
	})
}
