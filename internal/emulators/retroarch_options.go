package emulators

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/armcade-dev/armcade/internal/config"
)

// retroarchCoreOptions are the settings of a core armcade offers: each of the vocabulary, written as the core's own
// options. RetroArch keeps a core's options in config/<library>/<library>.opt (global_core_options off, which
// Prepare pins), library being the name the core gives itself; a missing option is at the core's default. A game with
// options of its own has them all in config/<library>/<game>.opt, read instead of the core's (readCoreSettings).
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
		{config.GeometryCorrection, "off", oneOption("swanstation_GPU_PGXPEnable", retroarchOnOff), nil},
	}},
	"mednafen_psx_hw": {"Beetle PSX HW", []retroarchOption{
		{config.RenderScale, "1", beetleScales("beetle_psx_hw_internal_resolution"), nil},
		{config.GeometryCorrection, "off", map[string]map[string]string{
			"on":  {"beetle_psx_hw_pgxp_mode": "memory only", "beetle_psx_hw_pgxp_texture": "enabled"},
			"off": {"beetle_psx_hw_pgxp_mode": "disabled"},
		}, nil},
	}},
	// PGXP is left out: this one draws in software.
	"mednafen_psx": {"Beetle PSX", []retroarchOption{
		{config.RenderScale, "1", beetleScales("beetle_psx_internal_resolution"), nil},
	}},
	// Twice the resolution is all its NEON renderer draws.
	"pcsx_rearmed": {"PCSX-ReARMed", []retroarchOption{
		{config.RenderScale, "1", oneOption("pcsx_rearmed_neon_enhancement_enable",
			map[string]string{"1": "disabled", "2": "enabled"}), nil},
	}},
	"gambatte": {"Gambatte", []retroarchOption{
		{"gb_colorization", "off", oneOption("gambatte_gb_colorization",
			map[string]string{"off": "disabled", "auto": "auto", "gbc": "GBC", "sgb": "SGB"}), nil},
		{config.ColorCorrection, "on", oneOption("gambatte_gbc_color_correction",
			map[string]string{"on": "GBC only", "off": "disabled"}), nil},
	}},
	"mgba": {"mGBA", []retroarchOption{
		{config.ColorCorrection, "off", oneOption("mgba_color_correction",
			map[string]string{"on": "Auto", "off": "OFF"}), nil},
	}},
	"fceumm":            noSpriteLimit("FCEUmm", "fceumm_nospritelimit"),
	"genesis_plus_gx":   noSpriteLimit("Genesis Plus GX", "genesis_plus_gx_no_sprite_limit"),
	"picodrive":         noSpriteLimit("PicoDrive", "picodrive_sprlim"),
	"mednafen_pce_fast": noSpriteLimit("Beetle PCE Fast", "pce_fast_nospritelimit"),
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
		{"screen_format", "auto", oneOption("hakux_screen_format", map[string]string{
			"auto": "auto", "4:3": "normal", "16:9": "widescreen",
		}), nil},
	}},
}

// retroarchCoreSpecs are the settings a single core has, which are in no vocabulary.
var retroarchCoreSpecs = map[string]config.Spec{
	"gb_colorization": {Key: "gb_colorization", Kind: config.KindEnum, Options: []string{"off", "auto", "gbc", "sgb"},
		Help: "colour a Game Boy's games: as a Game Boy Color (gbc) or a Super Game Boy (sgb) did, or the best of " +
			"both (auto)"},
	// Not aspect_ratio, RetroArch's own: this one is what the console tells the game.
	"screen_format": {Key: "screen_format", Kind: config.KindEnum, Options: []string{"auto", "4:3", "16:9"},
		Help: "the television the Xbox tells its games it has; auto is 16:9 for the games known to draw in it"},
}

// beetleScales are Beetle PSX's internal resolutions, under key.
func beetleScales(key string) map[string]map[string]string {
	return oneOption(key, map[string]string{"1": "1x(native)", "2": "2x", "4": "4x", "8": "8x", "16": "16x"})
}

// noSpriteLimit is a core whose one option here, key, lifts the console's limit of sprites per line.
func noSpriteLimit(library, key string) retroarchCoreOptions {
	return retroarchCoreOptions{library, []retroarchOption{
		{config.ReduceFlicker, "off", oneOption(key, map[string]string{"on": "enabled", "off": "disabled"}), nil},
	}}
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

// retroarchCoreSettings declares the settings of every core with options, each for its core.
func retroarchCoreSettings() []config.Setting {
	var out []config.Setting
	for _, core := range slices.Sorted(maps.Keys(retroarchOptions)) {
		c := retroarchOptions[core]
		for _, o := range c.options {
			spec, ok := retroarchCoreSpecs[o.setting]
			if !ok {
				spec = vocabulary(o.setting)
			}
			spec.Scopes = []config.Scope{config.ScopeCore, config.ScopeGame}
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

// held returns what f holds of the setting: a value of armcade's, or what the core holds when it has none for it;
// ok is false when f holds neither, or the core's default (auto).
func (o retroarchOption) held(f *retroarchCfg) (value, stored string, ok bool) {
	if v, ok := o.read(f); ok {
		return v, "", true
	}
	raw, ok := o.stored(f)
	return "", raw, ok
}

// alike says whether the core runs the same with a and b: a missing option is at the core's default.
func (o retroarchOption) alike(a, b *retroarchCfg) bool {
	of := func(f *retroarchCfg) [2]string {
		value, stored, ok := o.held(f)
		if !ok {
			value = o.def
		}
		return [2]string{value, stored}
	}
	return of(a) == of(b)
}

// follow gives f the setting as from has it. As write, it leaves alone an option that only some value sets and neither
// file's value does: it was set in the core's menu on its own.
func (o retroarchOption) follow(f, from *retroarchCfg) {
	old, _ := o.read(f)
	value, _ := o.read(from)
	for _, key := range o.keys() {
		_, replaced := o.values[old][key]
		_, written := o.values[value][key]
		if !replaced && !written && !o.everyValueSets(key) {
			continue
		}
		if v, ok := from.get(key); ok {
			f.set(key, v)
		} else {
			f.delete(key)
		}
	}
}

// retroarchOwnKey is armcade's line in a game's options: the settings set for that game, which stay its own when the
// core comes to have the same value. RetroArch keeps a line it does not know when it rewrites the file.
const retroarchOwnKey = "armcade_own"

// retroarchOwned returns the settings f says are its game's own.
func retroarchOwned(f *retroarchCfg) []string {
	line, _ := f.get(retroarchOwnKey)
	return strings.Fields(line)
}

// setRetroarchOwned makes owned the settings f says are its game's own.
func setRetroarchOwned(f *retroarchCfg, owned []string) {
	f.delete(retroarchOwnKey)
	if len(owned) > 0 {
		f.set(retroarchOwnKey, strings.Join(slices.Compact(slices.Sorted(slices.Values(owned))), " "))
	}
}

// own says whether the setting is the game's whose options are f: set for it, or in its menu to other than core's.
func (o retroarchOption) own(f, core *retroarchCfg) bool {
	return slices.Contains(retroarchOwned(f), o.setting) || !o.alike(f, core)
}

// readCoreSettings reads the options of at's core, or its game's. A game's file is a copy of the core's, which
// RetroArch reads instead of it and completes when it exits: own tells the game's options from the core's.
func readCoreSettings(home Home, at Place, values map[string]string) error {
	c := retroarchOptions[at.Core]
	if len(c.options) == 0 {
		return nil
	}
	f, core, err := retroarchOptionFiles(home, at)
	if err != nil || f == nil {
		return err
	}
	for _, o := range c.options {
		if core != nil && !o.own(f, core) {
			continue
		}
		value, stored, ok := o.held(f)
		switch {
		case ok && stored == "":
			values[o.setting] = value
		case ok:
			values[config.StoredKey(o.setting)] = stored
		case core != nil && o.def != "": // a game back at the default of a core set to something else
			values[o.setting] = o.def
		case core != nil: // or at a default armcade has no value for
			values[config.StoredKey(o.setting)] = strings.Join(slices.Sorted(maps.Values(o.auto)), ", ")
		}
	}
	return nil
}

// retroarchOptionFiles returns the options at's level reads: the core's, or a game's and the core's it is a copy of;
// a game's is nil without a file.
func retroarchOptionFiles(home Home, at Place) (f, core *retroarchCfg, err error) {
	path, err := retroarchCoreFile(home, at, retroarchOptionsExt)
	if err != nil {
		return nil, nil, err
	}
	if at.Path == "" {
		f, err = readRetroarchCfg(path)
		return f, nil, err
	}
	if !exists(path) {
		return nil, nil, nil
	}
	if f, err = readRetroarchCfg(path); err != nil {
		return nil, nil, err
	}
	core, _, err = retroarchOptionFiles(home, Place{Scope: config.ScopeCore, Core: at.Core})
	return f, core, err
}

const retroarchOptionsExt = ".opt"

// applyCoreSettings writes values into the options of at's core, or its game's: a copy of the core's when the game
// has none yet, removed once nothing in it is its own. A core's change goes to the copies that followed it too, as
// RetroArch does not read the core's file for those games.
func applyCoreSettings(home Home, at Place, values map[string]string) error {
	options := slices.DeleteFunc(slices.Clone(retroarchOptions[at.Core].options), func(o retroarchOption) bool {
		_, ok := values[o.setting]
		return !ok
	})
	if len(options) == 0 {
		return nil
	}
	path, err := retroarchCoreFile(home, at, retroarchOptionsExt)
	if err != nil {
		return err
	}
	core, _, err := retroarchOptionFiles(home, Place{Scope: config.ScopeCore, Core: at.Core})
	if err != nil {
		return err
	}
	if at.Path != "" {
		// RetroArch reads one file: the game's, else the one its menu saved for the game's folder, else the core's. The
		// game's starts as the one it takes the place of.
		folder := filepath.Join(filepath.Dir(path), filepath.Base(filepath.Dir(at.Path))+retroarchOptionsExt)
		if folder != path && exists(folder) {
			if core, err = readRetroarchCfg(folder); err != nil {
				return err
			}
		}
		return applyGameOptions(path, core, options, values)
	}
	files, err := os.ReadDir(filepath.Dir(path))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	changed := parseRetroarchCfg(core.bytes())
	for _, o := range options {
		o.write(changed, values[o.setting])
	}
	for _, entry := range files {
		file := filepath.Join(filepath.Dir(path), entry.Name())
		if file == path || filepath.Ext(file) != retroarchOptionsExt {
			continue
		}
		err := editRetroarchCfg(file, func(f *retroarchCfg) {
			for _, o := range options {
				switch {
				case !o.own(f, core):
					o.follow(f, changed)
				case o.alike(f, changed): // set in the core's menu, it would stop telling itself from the core's
					setRetroarchOwned(f, append(retroarchOwned(f), o.setting))
				}
			}
		})
		if err != nil {
			return err
		}
	}
	return editRetroarchCfg(path, func(f *retroarchCfg) { f.lines = changed.lines })
}

// applyGameOptions writes values into a game's options at path; wider is the file RetroArch reads without it.
func applyGameOptions(path string, wider *retroarchCfg, options []retroarchOption, values map[string]string) error {
	wider = parseRetroarchCfg(wider.bytes())
	wider.delete(retroarchOwnKey) // a folder's file may be that of a game named as the folder
	f := parseRetroarchCfg(wider.bytes())
	if exists(path) {
		var err error
		if f, err = readRetroarchCfg(path); err != nil {
			return err
		}
	}
	owned := retroarchOwned(f)
	for _, o := range options {
		owned = slices.DeleteFunc(owned, func(s string) bool { return s == o.setting })
		if value := values[o.setting]; value != "" {
			o.write(f, value)
			owned = append(owned, o.setting)
		} else {
			o.follow(f, wider)
		}
	}
	setRetroarchOwned(f, owned)
	if slices.Equal(f.pairs(), wider.pairs()) {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	return editRetroarchCfg(path, func(file *retroarchCfg) { file.lines = f.lines })
}
