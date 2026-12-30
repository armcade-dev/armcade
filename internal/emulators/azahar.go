package emulators

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/ini"
	"github.com/armcade-dev/armcade/internal/systems"
)

// Azahar is the Nintendo 3DS emulator (https://github.com/azahar-emu/azahar). Its config is a Qt INI, as Eden's.
type Azahar struct{}

func (Azahar) ID() string { return "azahar" }

func (Azahar) Name() string { return "Azahar" }

func (Azahar) Systems() []systems.ID { return []systems.ID{systems.N3DSID} }

// Command starts the game fullscreen (-f).
func (Azahar) Command(r LaunchRequest) Command {
	return Command{
		Args: []string{r.Executable, "-f", r.Game},
		// Its AppImage's self-updater hook otherwise asks with a dialog whether to update.
		Env: []string{"DISABLE_AUTO_UPDATES=1"},
	}
}

// OpenCommand opens Azahar's window, in the environment its games run in.
func (Azahar) OpenCommand(r LaunchRequest) Command {
	return Command{Args: []string{r.Executable}, Env: slices.Concat(Azahar{}.Command(r).Env, qtScale(r))}
}

// InstallDefaults renders at 3x, sharp and smooth on the Retroid Pocket Duo, and lays the two screens side by
// side, both large enough to read and the bottom one to touch on a single panel (Azahar's own default, hybrid,
// adds a third, small copy of the top screen), unless the user chose them: Azahar rewrites its whole config on
// start, so a key at \default=true is its default, not a choice. On a second panel the bottom screen goes there.
// VSync goes off too.
func (Azahar) InstallDefaults(home Home) (map[string]string, error) {
	path, err := azaharFile(home.Config, "")
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	f := ini.Parse(data)
	defaults := vsyncInstallDefault(f, "Renderer", "use_vsync")
	for _, d := range []struct{ setting, section, key, value string }{
		{config.RenderScale, "Renderer", "resolution_factor", "3"},
		{"screen_layout", "Layout", "layout_option", "side"},
	} {
		_, stored := f.Get(d.section, d.key)
		if def, _ := f.Get(d.section, d.key+`\default`); !stored || def == "true" {
			defaults[d.setting] = d.value
		}
	}
	return defaults, nil
}

// azaharUnattended are the qt-config.ini keys that keep Azahar's dialogs and pauses away from a game Steam runs:
// Steam's exit closes the window (no confirmation), no update prompt, and Steam's overlay must not pause the game.
var azaharUnattended = []struct{ section, key, value string }{
	{"UI", "confirmClose", "false"},
	{"UI", "pauseWhenInBackground", "false"},
	{"Miscellaneous", "check_for_update_on_start", "false"},
}

// Prepare writes azaharUnattended, and Vulkan while the config names no graphics API: only Vulkan puts the bottom
// screen on a second panel, and a user's later choice of OpenGL is kept. It also creates Azahar's data folder, so
// Azahar never asks to migrate Citra's or Lime3DS's data, and links the updates and DLC of the updates folder into
// its SD card (n3dsTitleLinks): those copied there since, and none of those removed. A game runs without them rather
// than not at all (an SD card folder on exFAT, which holds no links): only setting the folder reports why.
func (Azahar) Prepare(home Home) error {
	if err := os.MkdirAll(filepath.Join(home.Data, "azahar-emu"), 0o755); err != nil {
		return err
	}
	path, err := azaharFile(home.Config, "")
	if err != nil {
		return err
	}
	f, err := ini.Load(path)
	if err != nil {
		return err
	}
	for _, k := range azaharUnattended {
		f.Set(k.section, k.key+`\default`, "false")
		f.Set(k.section, k.key, k.value)
	}
	if _, ok := f.Get("Renderer", "graphics_api"); !ok {
		setAzahar(f, azaharGraphicsAPI, "vulkan", false)
	}
	if err := f.Save(); err != nil {
		return err
	}
	dir := readAzaharUpdatesDir(f)
	_ = n3dsTitleLinks(azaharTitleDir(home, f), dir).apply(dir, dir)
	return nil
}

// azaharGraphicsAPI is Azahar's renderer (Settings::GraphicsAPI). This build defaults to Vulkan.
var azaharGraphicsAPI = qtEnum{"graphics_api", "Renderer", "graphics_api",
	map[string]string{"opengl": "1", "vulkan": "2"}, "vulkan", &config.Spec{
		Key: "graphics_api", Kind: config.KindEnum, Scopes: []config.Scope{config.ScopeEmulator},
		Options: []string{"vulkan", "opengl"},
		Help:    "Vulkan or OpenGL; Vulkan is needed to show the bottom screen on a second panel",
	}}

// azaharVariants are the keys Azahar keeps as a QVariant of an integer type, and reads plain as its default.
var azaharVariants = map[string]byte{"graphics_api": qtLong, "region_value": qtLong, "layout_option": qtULong}

// setAzahar writes one of Azahar's enums as setQt does, in the QVariant form Azahar reads for those that need it.
func setAzahar(f *ini.File, e qtEnum, value string, perGame bool) {
	setQt(f, e, value, perGame)
	typ, ok := azaharVariants[e.key]
	stored, set := f.Get(e.section, e.key)
	if !ok || !set {
		return
	}
	if n, err := strconv.ParseInt(stored, 10, 64); err == nil {
		f.Set(e.section, e.key, qtVariantInt(typ, n))
	}
}

// azaharEnums are Azahar's enums (src/common/settings.h, src/citra_qt/uisettings.h).
var azaharEnums = []qtEnum{
	{config.RenderScale, "Renderer", "resolution_factor", azaharScales(), "1", nil},
	// Azahar's default is auto (-1), which armcade has no value for: it reads unset.
	{config.Region, "System", "region_value", map[string]string{
		"japan": "0", "usa": "1", "europe": "2", "australia": "3", "china": "4", "korea": "5", "taiwan": "6",
	}, "", nil},
	{config.AsyncShaders, "Renderer", "async_shader_compilation", onOff, "off", nil},
	{config.VSync, "Renderer", "use_vsync", onOff, "on", nil},
	azaharGraphicsAPI,
	// Separate windows (4) and custom (6) are left out: the first is what the second panel uses on its own, the
	// second needs coordinates armcade does not offer.
	{"screen_layout", "Layout", "layout_option", map[string]string{
		"default": "0", "single": "1", "large": "2", "side": "3", "hybrid": "5",
	}, "default", &config.Spec{
		Key: "screen_layout", Kind: config.KindEnum, Scopes: []config.Scope{config.ScopeEmulator, config.ScopeGame},
		Options: []string{"default", "single", "large", "side", "hybrid"},
		Help:    "where the two 3DS screens go on one display; with a second panel the bottom screen goes there",
	}},
}

// azaharScales maps render_scale 1–16 to resolution_factor, the same multiple. Auto (0, the window's size) is left
// out: on a handheld it is no sharper than a fixed multiple.
func azaharScales() map[string]string {
	scales := map[string]string{}
	for n := 1; n <= 16; n++ {
		scales[strconv.Itoa(n)] = strconv.Itoa(n)
	}
	return scales
}

const azaharConfig = "qt-config.ini"

// azaharProgramID is a 3DS program ID as armcade's identity holds it and Azahar names a game's file (%016X).
var azaharProgramID = regexp.MustCompile(`^[0-9A-F]{16}$`)

// azaharFile returns the config Azahar keeps for game, or its own one when game is "": a game's is
// custom/<program ID>.ini, holding only what the game sets over Azahar's.
func azaharFile(userConfig, game string) (string, error) {
	if game == "" {
		return filepath.Join(userConfig, "azahar-emu", azaharConfig), nil
	}
	id, ok := strings.CutPrefix(game, string(systems.N3DSID)+":")
	if !ok || !azaharProgramID.MatchString(id) {
		return "", fmt.Errorf("azahar: %q is not a 3DS program", game)
	}
	return filepath.Join(userConfig, "azahar-emu", "custom", id+".ini"), nil
}

// Settings: the updates folder, whose titles it reads from its SD card (see n3dsTitleLinks); player 1's pad and
// Azahar's enums, graphics_api and screen_layout being its own.
func (Azahar) Settings() []config.Setting {
	out := make([]config.Setting, 0, 2+len(azaharEnums))
	out = append(out,
		config.Setting{Spec: vocabulary(config.UpdatesDir),
			Native: azaharConfig + " [" + azaharArmcadeSection + "] " + azaharUpdatesDir + ", linked into the SD card"},
		config.Setting{Spec: vocabulary(config.Controller), Native: azaharConfig + ` [Controls] profiles\<n>\*`})
	for _, e := range azaharEnums {
		spec := e.spec()
		spec.Options, spec.Default = e.options(), e.def
		out = append(out, config.Setting{Spec: spec, Native: azaharConfig + " [" + e.section + "] " + e.key})
	}
	return out
}

// ReadSettings reads Azahar's qt-config.ini, or a game's file, as Eden's: Azahar writes the same companions.
func (Azahar) ReadSettings(home Home, at Place) (map[string]string, error) {
	path, err := azaharFile(home.Config, at.Game)
	if err != nil {
		return nil, err
	}
	f, err := ini.Load(path)
	if err != nil {
		return nil, err
	}
	values := map[string]string{}
	if at.Game == "" {
		if dir := readAzaharUpdatesDir(f); dir != "" {
			values[config.UpdatesDir] = dir
		}
		prefix := azaharProfile(f)
		a, _ := f.Get("Controls", prefix+"button_a")
		if qtUnquote(a) == azaharSteamPad()["button_a"] {
			values[config.Controller] = "steam"
		}
	}
	readQtEnums(f, azaharEnums, values, at.Game != "")
	return values, nil
}

// ApplySettings writes values into Azahar's qt-config.ini, or a game's file. Azahar rewrites its config whole when
// it exits, so a change made while it runs is lost. A new updates folder has its titles linked into the SD card,
// and the old one's unlinked.
func (Azahar) ApplySettings(home Home, at Place, values map[string]string) error {
	path, err := azaharFile(home.Config, at.Game)
	if err != nil {
		return err
	}
	f, err := ini.Load(path)
	if err != nil {
		return err
	}
	if dir, ok := values[config.UpdatesDir]; ok && at.Game == "" {
		links := func(dir string) extraLinks { return n3dsTitleLinks(azaharTitleDir(home, f), dir) }
		if err := changeLinks(links, readAzaharUpdatesDir(f), dir); err != nil {
			return err
		}
		setAzaharUpdatesDir(f, dir)
	}
	if pad, ok := values[config.Controller]; ok && at.Game == "" {
		setAzaharPad(f, pad)
	}
	for _, e := range azaharEnums {
		if value, ok := values[e.setting]; ok {
			setAzahar(f, e, value, at.Game != "")
		}
	}
	return f.Save()
}

// azaharSteamPad maps Azahar's inputs to Steam's virtual pad through SDL's GameController API, which names a pad's
// buttons alike whatever the pad: no GUID needed. Face buttons go by position, as on a 3DS: A is the east button
// (the Xbox pad's B). Debug, GPIO14 and power have no button on a 3DS's face: left alone.
func azaharSteamPad() map[string]string {
	const pad = "engine:sdl,api:controller,maptype:all"
	button := func(n int) string { return pad + ",button:" + strconv.Itoa(n) }
	return map[string]string{
		"button_a": button(1), "button_b": button(0), "button_x": button(3), "button_y": button(2),
		"button_l": button(9), "button_r": button(10), "button_start": button(6), "button_select": button(4),
		"button_home": button(5), "button_up": button(11), "button_down": button(12), "button_left": button(13),
		"button_right": button(14),
		"button_zl":    pad + ",axis:4,direction:+,threshold:0.5",
		"button_zr":    pad + ",axis:5,direction:+,threshold:0.5",
		"circle_pad":   pad + ",axis_x:0,axis_y:1,deadzone:0.1",
		"c_stick":      pad + ",axis_x:2,axis_y:3,deadzone:0.1",
	}
}

// azaharProfile returns the key prefix of the current input profile ([Controls] profile, 0-based; Qt arrays are
// 1-based): "profiles\<profile+1>\". A profile at or past profiles\size does not exist: the first one stands in.
func azaharProfile(f *ini.File) string {
	n := 0
	if def, _ := f.Get("Controls", `profile\default`); def != "true" {
		raw, _ := f.Get("Controls", "profile")
		if p, err := strconv.Atoi(raw); err == nil && p > 0 {
			n = p
		}
		if size, _ := f.Get("Controls", `profiles\size`); n > 0 {
			if count, err := strconv.Atoi(size); err == nil && count > 0 && n >= count {
				n = 0
			}
		}
	}
	return `profiles\` + strconv.Itoa(n+1) + `\`
}

// setAzaharPad binds the current profile to pad ("steam"), creating the first profile when there is none, or with
// "" removes the bindings armcade writes, so Azahar's defaults (the keyboard) apply.
func setAzaharPad(f *ini.File, pad string) {
	if size, _ := f.Get("Controls", `profiles\size`); pad != "" && (size == "" || size == "0") {
		f.Set("Controls", "profile", "0")
		f.Set("Controls", `profiles\1\name`, "Default")
		f.Set("Controls", `profiles\size`, "1")
	}
	prefix := azaharProfile(f)
	binds := azaharSteamPad()
	for _, input := range slices.Sorted(maps.Keys(binds)) {
		key := prefix + input
		if pad == "" {
			f.Delete("Controls", key, key+`\default`)
			continue
		}
		f.Set("Controls", key+`\default`, "false")
		f.Set("Controls", key, qtString(binds[input]))
	}
}

// AddGameDirs: qt-config.ini's game folders, after the installed and system titles Azahar lists first
// (citra_qt/configuration/config.cpp, ReadPathValues).
func (Azahar) AddGameDirs(home Home, dirs []string) error {
	path, err := azaharFile(home.Config, "")
	if err != nil {
		return err
	}
	return addQtGameDirs(path, []string{"INSTALLED", "SYSTEM"}, dirs)
}
