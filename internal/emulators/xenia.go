package emulators

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/armcade-dev/armcade/internal/toml"
)

// xeniaProgram is a Xenia this package runs: Xenia Edge or a fork of it. Its files live under one storage root: its
// config, xenia-edge.config.toml, which it rewrites whole on every start, from the settings it knows; a game's own
// config/<TITLE ID>.config.toml, holding only what the game sets; and content/, its profiles, saves and installed
// content.
type xeniaProgram struct {
	id, name string
	folder   string // its storage root, in ~/.local/share
	// games are the settings some games need other than the program's: only what was seen to work in the game.
	games map[string]map[string]string
	// fps60 are the games whose frame rate can go from 30 to 60, with the patch of each version: only those seen to
	// keep it in one of them.
	fps60 map[string][]xeniaBytePatch
	// contentOf is the program whose content folder (profiles, saves, installed content) this one uses; nil for its own.
	contentOf *xeniaProgram
}

// XeniaEdge is the Xbox 360 emulator Xenia Edge (https://github.com/has207/xenia-edge), a fork of Xenia Canary.
type XeniaEdge struct{}

var xeniaEdge = xeniaProgram{id: "xenia-edge", name: "Xenia Edge", folder: "Xenia", games: map[string]map[string]string{
	"xbox360:41560845": {config.AsyncShaders: "off"}, // Blur: noise over the picture, its post-processing missing
	"xbox360:4D530AA4": {xeniaRounding: "off"},       // Forza Horizon 2: 22.5 to 25.7 fps on the Odin 3
}}

func (XeniaEdge) ID() string                                 { return xeniaEdge.ID() }
func (XeniaEdge) Name() string                               { return xeniaEdge.Name() }
func (XeniaEdge) Systems() []systems.ID                      { return xeniaEdge.Systems() }
func (XeniaEdge) Command(r LaunchRequest) Command            { return xeniaEdge.Command(r) }
func (XeniaEdge) OpenCommand(r LaunchRequest) Command        { return xeniaEdge.OpenCommand(r) }
func (XeniaEdge) Prepare(home Home) error                    { return xeniaEdge.Prepare(home) }
func (XeniaEdge) GameDefaults(game string) map[string]string { return xeniaEdge.GameDefaults(game) }
func (XeniaEdge) Settings() []config.Setting                 { return xeniaEdge.Settings() }
func (XeniaEdge) ReadSettings(home Home, at Place) (map[string]string, error) {
	return xeniaEdge.ReadSettings(home, at)
}
func (XeniaEdge) ApplySettings(home Home, at Place, values map[string]string) error {
	return xeniaEdge.ApplySettings(home, at, values)
}

func (x xeniaProgram) ID() string { return x.id }

func (x xeniaProgram) Name() string { return x.name }

func (xeniaProgram) Systems() []systems.ID { return []systems.ID{systems.Xbox360ID} }

func (x xeniaProgram) root(home Home) string { return filepath.Join(home.Data, x.folder) }

func (x xeniaProgram) toml(home Home) string {
	return filepath.Join(x.root(home), "xenia-edge.config.toml")
}

// Command starts the game fullscreen, with the storage root given, as Xenia reads it before its config. A disc image
// or ZArchive is opened as it is; a folder by its default.xex as named on disk (its marker), as Xenia takes a folder
// for an XNA game. When the game exits, Xenia goes back to its game list: Steam's "Exit game" closes it.
func (x xeniaProgram) Command(r LaunchRequest) Command {
	target := r.Game
	if r.Marker != "" {
		target = r.Marker
	}
	args := []string{r.Executable, "--storage_root=" + x.root(r.Home), "--fullscreen=true"}
	args = append(args, x.gameArgs(r.Home, r.Identity)...)
	return Command{Args: append(args, target), Env: xeniaEnv(r)}
}

// GameDefaults returns what game runs with where its own config sets nothing.
func (x xeniaProgram) GameDefaults(game string) map[string]string { return x.games[game] }

// gameArgs passes game's defaults, but for those its config sets: an argument would win over it.
func (x xeniaProgram) gameArgs(home Home, game string) []string {
	defaults := x.games[game]
	if len(defaults) == 0 {
		return nil
	}
	path, err := x.file(home, game)
	if err != nil {
		return nil
	}
	f, err := toml.Load(path)
	if err != nil {
		return nil // Xenia is left to deal with it
	}
	var args []string
	for _, e := range xeniaEnums {
		option, ok := defaults[e.key]
		if _, set := f.Get(e.table, e.name); ok && !set {
			args = append(args, "--"+e.name+"="+e.values[option])
		}
	}
	return args
}

// adreno8xx reports whether chip (LaunchRequest.Adreno) is an Adreno 8xx.
func adreno8xx(chip uint32) bool { return chip>>24 == 0x44 }

// xeniaEnv makes Turnip, Mesa's Adreno driver, draw straight to memory on an Adreno 8xx: drawing in tiles, its
// default, games hang the GPU ("Graphics device lost"). A TU_DEBUG the user set (Steam's launch options) is kept.
func xeniaEnv(r LaunchRequest) []string {
	set := slices.ContainsFunc(r.Environ, func(kv string) bool { return strings.HasPrefix(kv, "TU_DEBUG=") })
	if set || !adreno8xx(r.Adreno) {
		return nil
	}
	return []string{"TU_DEBUG=sysmem"}
}

// OpenCommand opens Xenia's window on the storage root its games use: its config is read from there.
func (x xeniaProgram) OpenCommand(r LaunchRequest) Command {
	return Command{Args: []string{r.Executable, "--storage_root=" + x.root(r.Home)}, Env: xeniaEnv(r)}
}

// Prepare gives Xenia a profile signed in on player 1, so it neither asks for one with a dialog no pad answers nor runs
// games that cannot save: when it has none, armcade makes one; when player 1 has none signed in (a content folder
// copied from elsewhere, a profile gone), it signs in the first. A profile the user made and signed in is left alone.
// It also turns off Discord's rich presence, as no Discord runs on a handheld, and the daily check for a new Xenia,
// whose dialog holds the game until answered, with no pad able to: armcade updates it.
func (x xeniaProgram) Prepare(home Home) error {
	f, err := toml.Load(x.toml(home))
	if err != nil {
		return err
	}
	if root, _ := f.Get("Storage", "content_root"); x.contentOf != nil && toml.Unquote(root) == "" {
		of, err := toml.Load(x.contentOf.toml(home))
		if err != nil {
			return err
		}
		f.Set("Storage", "content_root", toml.Quote(x.contentOf.content(home, of)))
	}
	content := x.content(home, f)
	profiles, err := xeniaProfiles(content)
	if err != nil {
		return err
	}
	if len(profiles) == 0 {
		xuid, err := xeniaCreateProfile(content, xeniaGamertag)
		if err != nil {
			return err
		}
		profiles = []string{xuid}
	}
	f.Set("General", "discord", "false")
	f.Set("General", "check_for_updates", "false")
	signed, _ := f.Get("Profiles", "logged_profile_slot_0_xuid")
	if !slices.Contains(profiles, strings.ToUpper(toml.Unquote(signed))) {
		f.Set("Profiles", "logged_profile_slot_0_xuid", toml.Quote(profiles[0]))
	}
	return f.Save()
}

// content returns Xenia's content folder: [Storage] content_root, relative to the storage root unless absolute,
// or content in it.
func (x xeniaProgram) content(home Home, f *toml.File) string {
	root := x.root(home)
	raw, _ := f.Get("Storage", "content_root")
	dir := toml.Unquote(raw)
	if dir == "" {
		return filepath.Join(root, "content")
	}
	if !filepath.IsAbs(dir) {
		return filepath.Join(root, dir)
	}
	return dir
}

// xeniaEnum is a setting Xenia stores as one value of its config, as a raw TOML literal.
type xeniaEnum struct {
	key, table, name string
	values           map[string]string // option -> stored
	empty            string            // the option an empty string stands for, where Xenia takes one
}

var xeniaLanguages = map[string]string{ // [Console] user_language: XLanguage (xbox.h)
	"en-US": "1", "ja": "2", "de-DE": "3", "fr-FR": "4", "es-ES": "5", "it-IT": "6", "ko-KR": "7", "zh-TW": "8",
	"pt-PT": "9", "pl-PL": "11", "ru-RU": "12", "nl-NL": "16", "zh-CN": "17",
}

var xeniaAspectRatios = map[string]string{"4:3": "false", "16:9": "true"} // [Console] widescreen

var xeniaEnums = []xeniaEnum{
	{key: config.Language, table: "Console", name: "user_language", values: xeniaLanguages},
	{key: config.AspectRatio, table: "Console", name: "widescreen", values: xeniaAspectRatios},
	{key: config.AsyncShaders, table: "GPU", name: "async_shader_compilation", values: onOff},
	{key: xeniaRounding, table: "GPU", name: "alu_round_toward_zero", values: onOff},
	{key: xeniaUpscaler, table: "Display", name: "postprocess_scaling_and_sharpening", empty: "bilinear",
		values: map[string]string{"bilinear": `"bilinear"`, "cas": `"cas"`, "fsr": `"fsr"`}},
	{key: xeniaAntialiasing, table: "Display", name: "postprocess_antialiasing", empty: "off",
		values: map[string]string{"off": `"none"`, "fxaa": `"fxaa"`, "fxaa_extreme": `"fxaa_extreme"`}},
	{key: xeniaAnisotropic, table: "GPU", name: "anisotropic_override",
		values: map[string]string{"auto": "-1", "off": "0", "2": "2", "4": "3", "8": "4", "16": "5"}},
}

const (
	xeniaUpscaler     = "upscaler"
	xeniaRounding     = "accurate_rounding"
	xeniaAntialiasing = "antialiasing"
	xeniaAnisotropic  = "anisotropic_filtering"
)

// xeniaScales are the render scales offered, both axes alike: Xenia goes to 7, but past 3 no handheld's GPU keeps a
// game playable.
var xeniaScales = []string{"1", "2", "3"}

// Settings: the resolution, the console's language and picture shape, the upscaler, antialiasing and texture filtering,
// how shaders are built and whether they round as the console, for Xenia or a game. No controller: Xenia gives player 1 the first SDL pad, Steam's virtual one in the games Steam launches.
func (x xeniaProgram) Settings() []config.Setting {
	scale := vocabulary(config.RenderScale)
	scale.Options = xeniaScales
	scale.Default = "1"
	only := func(key, def string, values map[string]string) config.Spec {
		spec := vocabulary(key)
		spec.Default = def
		spec.Options = keepOptions(spec.Options, values)
		return spec
	}
	own := func(key, help, def string, options ...string) config.Spec { // of Xenia alone; def is one of options
		return config.Spec{Key: key, Kind: config.KindEnum, Options: options, Default: def, Help: help,
			Scopes: []config.Scope{config.ScopeEmulator, config.ScopeGame}}
	}
	upscaler := own(xeniaUpscaler,
		"how the picture is scaled to the screen: bilinear, or sharpened by AMD's CAS or upscaled by its FSR",
		"bilinear", "bilinear", "cas", "fsr")
	antialiasing := own(xeniaAntialiasing,
		"smooth jagged edges in the finished picture (FXAA), softening it a little: extreme smooths more",
		"off", "off", "fxaa", "fxaa_extreme")
	anisotropic := own(xeniaAnisotropic,
		"keep textures seen at an angle sharp, as a road's: up to 16 samples, or as each game asks (auto); a few "+
			"games glitch",
		"auto", "auto", "off", "2", "4", "8", "16")
	rounding := own(xeniaRounding,
		"round shader results as the console does: off is faster on some GPUs, but breaks some games' geometry",
		"on", "on", "off")
	settings := []config.Setting{
		{Spec: scale, Native: "xenia-edge.config.toml [GPU] draw_resolution_scale_x, draw_resolution_scale_y"},
		{Spec: only(config.Language, "en-US", xeniaLanguages), Native: "xenia-edge.config.toml [Console] user_language"},
		{Spec: only(config.AspectRatio, "16:9", xeniaAspectRatios),
			Native: "xenia-edge.config.toml [Console] widescreen"},
		{Spec: upscaler, Native: "xenia-edge.config.toml [Display] postprocess_scaling_and_sharpening"},
		{Spec: antialiasing, Native: "xenia-edge.config.toml [Display] postprocess_antialiasing"},
		{Spec: anisotropic, Native: "xenia-edge.config.toml [GPU] anisotropic_override"},
		{Spec: only(config.AsyncShaders, "on", onOff), Native: "xenia-edge.config.toml [GPU] async_shader_compilation"},
		{Spec: rounding, Native: "xenia-edge.config.toml [GPU] alu_round_toward_zero"},
	}
	if s, ok := x.frameRate(); ok {
		settings = append(settings, s)
	}
	return settings
}

// keepOptions returns the options values has, in their order.
func keepOptions(options []string, values map[string]string) []string {
	kept := make([]string, 0, len(values))
	for _, o := range options {
		if values[o] != "" {
			kept = append(kept, o)
		}
	}
	return kept
}

// xeniaTitleID is a title ID as Xenia names a game's config ({:08X}).
var xeniaTitleID = regexp.MustCompile(`^[0-9A-F]{8}$`)

// file returns Xenia's config, or the config of game ("xbox360:4D5307E6"), read over it.
func (x xeniaProgram) file(home Home, game string) (string, error) {
	if game == "" {
		return x.toml(home), nil
	}
	id, ok := strings.CutPrefix(game, string(systems.Xbox360ID)+":")
	if !ok || !xeniaTitleID.MatchString(id) {
		return "", fmt.Errorf("%s: %q is not an Xbox 360 game", x.id, game)
	}
	return filepath.Join(x.root(home), "config", id+".config.toml"), nil
}

// ReadSettings reads Xenia's config, or a game's. Xenia writes every setting into its own, its defaults included:
// an empty string is a setting's default.
func (x xeniaProgram) ReadSettings(home Home, at Place) (map[string]string, error) {
	path, err := x.file(home, at.Game)
	if err != nil {
		return nil, err
	}
	f, err := toml.Load(path)
	if err != nil {
		return nil, err
	}
	values := map[string]string{}
	if x, ok := f.Get("GPU", "draw_resolution_scale_x"); ok {
		y, _ := f.Get("GPU", "draw_resolution_scale_y")
		if x == y && slices.Contains(xeniaScales, x) {
			values[config.RenderScale] = x
		} else {
			values[config.StoredKey(config.RenderScale)] = x
		}
	}
	for _, e := range xeniaEnums {
		if raw, ok := f.Get(e.table, e.name); ok {
			if raw == `""` && e.empty != "" {
				raw = e.values[e.empty]
			}
			readOption(values, e.key, raw, e.values)
		}
	}
	rate, err := x.readFrameRate(home, at.Game)
	if err != nil {
		return nil, err
	}
	if rate != "" {
		values[xeniaFrameRate] = rate
	}
	return values, nil
}

// ApplySettings writes Xenia's config, or a game's; an empty value removes the key, so Xenia's default, or for a game
// Xenia's own value, applies.
func (x xeniaProgram) ApplySettings(home Home, at Place, values map[string]string) error {
	path, err := x.file(home, at.Game)
	if err != nil {
		return err
	}
	if rate, ok := values[xeniaFrameRate]; ok {
		if err := x.applyFrameRate(home, at.Game, rate); err != nil {
			return err
		}
		if len(values) == 1 {
			return nil // nothing for the config
		}
	}
	f, err := toml.Load(path)
	if err != nil {
		return err
	}
	if scale, ok := values[config.RenderScale]; ok {
		for _, axis := range []string{"draw_resolution_scale_x", "draw_resolution_scale_y"} {
			if scale == "" {
				f.Delete("GPU", axis)
			} else {
				f.Set("GPU", axis, scale)
			}
		}
	}
	for _, e := range xeniaEnums {
		if option, ok := values[e.key]; ok {
			if option == "" {
				f.Delete(e.table, e.name)
			} else {
				f.Set(e.table, e.name, e.values[option])
			}
		}
	}
	return f.Save()
}
