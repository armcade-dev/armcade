package emulators

import (
	"fmt"
	"maps"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/ini"
	"github.com/armcade-dev/armcade/internal/systems"
)

// Configurable is an emulator whose settings armcade reads and writes in the emulator's own config: that file is
// the only record of them, so what the user changes in the emulator shows as it is.
type Configurable interface {
	// Settings declares what the emulator takes: the vocabulary's keys it supports, with its own values, and keys
	// only it has.
	Settings() []config.Setting
	// ReadSettings returns the value of each setting in the emulator's config, in armcade's values, its default
	// included when the config says it uses it; a setting the config does not hold is left out, and one it holds
	// with a value armcade has none for is under config.StoredKey, as stored (readOption). With a game (its
	// identity), only the settings the game sets itself, over the emulator's.
	ReadSettings(home Home, at Place) (map[string]string, error)
	// ApplySettings writes values, already validated against Settings, into the emulator's config, or the game's
	// when game is set. It touches only the keys in values: a key given empty is reset to the emulator's default,
	// or for a game to the emulator's value.
	ApplySettings(home Home, at Place, values map[string]string) error
}

// PresetLister is an emulator with a setting of kind preset (config.KindPreset): it lists the presets it has
// installed, which are that setting's values besides config.PresetOff.
type PresetLister interface {
	// Presets returns the presets installed for key, those recommended at the place (its system or its core's)
	// first, the best first, then the rest by value; none before the emulator has any.
	Presets(home Home, at Place, key string) ([]Preset, error)
}

// Preset is a value of a setting of kind preset: a file's path under the emulator's preset folder.
type Preset struct {
	Value       string `json:"value"`
	Recommended bool   `json:"recommended,omitempty"` // one armcade knows to suit the place and run well
}

// Place is the config a setting is read from or written to: the one of a level (Scope), and at each what it is of,
// a system, a core or a game. A game (its identity) has its system too, or the core it runs on; one a frontend runs
// may have no identity: the frontend keeps its config by Path.
type Place struct {
	Scope  config.Scope
	Game   string
	Path   string // the game's file, the one its emulator is handed, when the caller has it (config.Target.Path)
	System systems.ID
	Core   string
}

// Home is where an emulator keeps its own files: its config (~/.config) and its data (~/.local/share), where
// some keep per-game settings. Each build has its own (Build.Home).
type Home struct {
	Config string
	Data   string
	// User is the user's home: where a Flatpak build keeps its own Config and Data (Build.Home), and what an emulator
	// keeps outside both (Banana Native's packs, ~/Games/BananaNative).
	User string
	// MachineID is the file holding the machine's ID, which DuckStation keys its RetroAchievements token with;
	// empty, it is /etc/machine-id.
	MachineID string
	// Install is how the build reading this Home was installed, when an adapter works around what armcade's
	// AppImages lack (Dolphin's RetroAchievements over HTTP): InstallTypeFlatpak; empty for armcade's own.
	Install catalog.InstallType
}

// edenContentDirs is the Qt array of folders Eden loads updates and DLC from ([UI] in qt-config.ini). Armcade owns
// it: folders added in Eden's own UI are replaced.
const edenContentDirs = `Paths\external_content_dirs`

// qtEnum is a setting a Qt emulator (Eden, Azahar) stores as one of a fixed set of values: values map armcade's
// values to what the emulator writes, an enum's index (Eden: src/common/settings_enums.h, checked against v0.2.1) or
// a boolean.
type qtEnum struct {
	setting, section, key string
	values                map[string]string
	def                   string       // the emulator's default, in armcade's values; "" when it has none of them
	own                   *config.Spec // for a setting only the emulator has; nil for one of the vocabulary
}

var edenEnums = []qtEnum{
	{config.Language, "System", "language_index", map[string]string{
		"ja": "0", "en-US": "1", "fr-FR": "2", "de-DE": "3", "it-IT": "4", "es-ES": "5", "ko-KR": "7", "nl-NL": "8",
		"pt-PT": "9", "ru-RU": "10", "en-GB": "12", "fr-CA": "13", "es-419": "14", "zh-CN": "15", "zh-TW": "16",
		"pt-BR": "17", "pl-PL": "18", "th-TH": "19",
	}, "en-US", nil},
	{config.Region, "System", "region_index", map[string]string{
		"japan": "0", "usa": "1", "europe": "2", "australia": "3", "china": "4", "korea": "5", "taiwan": "6",
	}, "usa", nil},
	{config.RenderScale, "Renderer", "resolution_setup", map[string]string{ // ResolutionSetup: Res1_4X … Res8X
		"0.25": "0", "0.5": "1", "0.75": "2", "1": "3", "1.25": "4", "1.5": "5",
		"2": "6", "3": "7", "4": "8", "5": "9", "6": "10", "7": "11", "8": "12",
	}, "1", nil},
	{config.ConsoleMode, "System", "use_docked_mode", map[string]string{"handheld": "0", "docked": "1"}, "docked",
		nil},
	{config.AsyncShaders, "Renderer", "use_asynchronous_shaders", map[string]string{"on": "true", "off": "false"},
		"off", nil},
	// VSyncMode: Immediate (Mailbox where the driver lacks it) and Fifo. Mailbox and FifoRelaxed read as stored.
	{config.VSync, "Renderer", "use_vsync", map[string]string{"off": "0", "on": "2"}, "on", nil},
	edenCPUBackend(runtime.GOARCH),
	{"gpu_accuracy", "Renderer", "gpu_accuracy", map[string]string{"low": "0", "medium": "1", "high": "2"}, "medium",
		&config.Spec{
			Key: "gpu_accuracy", Kind: config.KindEnum, Scopes: []config.Scope{config.ScopeEmulator, config.ScopeGame},
			Options: []string{"low", "medium", "high"},
			Help:    "how exactly the Switch's GPU is emulated: low is fastest, high fixes games that draw wrong",
		}},
}

// edenCPUBackend is how Eden runs the game's code: natively (NCE, aarch64 only, its default there) or recompiled
// (Dynarmic). Armcade runs on the device's own architecture, so goarch is the device's.
func edenCPUBackend(goarch string) qtEnum {
	values, def := map[string]string{"dynarmic": "0"}, "dynarmic"
	if goarch == "arm64" {
		values["nce"], def = "1", "nce"
	}
	return qtEnum{"cpu_backend", "Cpu", "cpu_backend", values, def, &config.Spec{
		Key: "cpu_backend", Kind: config.KindEnum, Scopes: []config.Scope{config.ScopeEmulator, config.ScopeGame},
		Options: []string{"nce", "dynarmic"},
		Help:    "run the game's code natively (nce, fastest) or recompiled (dynarmic, for games nce breaks)",
	}}
}

const edenConfig = "qt-config.ini"

// edenFile returns the config Eden keeps for game, or its own one when game is "": a game's is
// custom/<title ID>.ini, holding only what the game sets over Eden's.
func edenFile(userConfig, game string) (string, error) {
	if game == "" {
		return filepath.Join(userConfig, "eden", edenConfig), nil
	}
	titleID, ok := strings.CutPrefix(game, "switch:")
	if !ok || len(titleID) != 16 {
		return "", fmt.Errorf("eden: %q is not a Switch title", game)
	}
	return filepath.Join(userConfig, "eden", "custom", strings.ToUpper(titleID)+".ini"), nil
}

// Settings: the updates folder, player 1's pad and Eden's enums, cpu_backend and gpu_accuracy being Eden's own.
func (Eden) Settings() []config.Setting {
	out := make([]config.Setting, 0, 2+len(edenEnums))
	out = append(out,
		config.Setting{Spec: vocabulary(config.UpdatesDir), Native: edenConfig + " [UI] " + edenContentDirs},
		config.Setting{Spec: vocabulary(config.Controller), Native: edenConfig + " [Controls] player_0_*"},
	)
	for _, e := range edenEnums {
		spec := e.spec()
		spec.Options, spec.Default = e.options(), e.def
		out = append(out, config.Setting{Spec: spec, Native: edenConfig + " [" + e.section + "] " + e.key})
	}
	return out
}

// spec returns the setting's spec: the emulator's own, or the vocabulary's.
func (e qtEnum) spec() config.Spec {
	if e.own != nil {
		return *e.own
	}
	return vocabulary(e.setting)
}

// options returns the values the emulator takes, in the spec's order.
func (e qtEnum) options() []string {
	return slices.DeleteFunc(slices.Clone(e.spec().Options), func(o string) bool {
		_, ok := e.values[o]
		return !ok
	})
}

// vocabulary returns the vocabulary's spec of key, which adapters only narrow.
func vocabulary(key string) config.Spec {
	spec, ok := config.FindSpec(key)
	if !ok {
		panic("no setting " + key + " in the vocabulary")
	}
	return spec
}

// optionsIn returns the options an emulator takes: those it has a value for, in the options' order.
func optionsIn(options []string, values map[string]string) []string {
	return slices.DeleteFunc(slices.Clone(options), func(o string) bool {
		_, ok := values[o]
		return !ok
	})
}

// InstallDefaults turns VSync off.
func (Eden) InstallDefaults(home Home) (map[string]string, error) {
	path, err := edenFile(home.Config, "")
	if err != nil {
		return nil, err
	}
	f, err := ini.Load(path)
	if err != nil {
		return nil, err
	}
	return vsyncInstallDefault(f, "Renderer", "use_vsync"), nil
}

// vsyncInstallDefault is vsync off, as gamescope shows whole frames without it, while f lacks its key. One f holds
// stays even at the emulator's default (on): saved, a user's choice of on looks the same.
func vsyncInstallDefault(f *ini.File, section, key string) map[string]string {
	if _, ok := f.Get(section, key); ok {
		return map[string]string{}
	}
	return map[string]string{config.VSync: "off"}
}

// ReadSettings reads Eden's qt-config.ini, or a game's file. Eden marks a value at its default with a "\default=true"
// companion: it reads as Eden's default. In a game's file, a value counts only with "\use_global=false": Eden
// writes every key there, the others following its own config.
func (Eden) ReadSettings(home Home, at Place) (map[string]string, error) {
	game := at.Game
	path, err := edenFile(home.Config, game)
	if err != nil {
		return nil, err
	}
	f, err := ini.Load(path)
	if err != nil {
		return nil, err
	}
	values := map[string]string{}
	if game != "" {
		readQtEnums(f, edenEnums, values, true)
		return values, nil
	}
	if size, _ := f.Get("UI", edenContentDirs+`\size`); size != "" && size != "0" {
		if dir, ok := f.Get("UI", edenContentDirs+`\1\path`); ok {
			values[config.UpdatesDir] = qtUnquote(dir)
		}
	}
	if a, _ := f.Get("Controls", "player_0_button_a"); strings.Contains(qtUnquote(a), "guid:"+steamPadGUID) {
		values[config.Controller] = "steam"
	}
	readQtEnums(f, edenEnums, values, false)
	return values, nil
}

// readQtEnums reads a Qt emulator's enums from f into values; in a game's file (perGame), only those the game sets.
func readQtEnums(f *ini.File, enums []qtEnum, values map[string]string, perGame bool) {
	for _, e := range enums {
		if global, _ := f.Get(e.section, e.key+`\use_global`); perGame && global != "false" {
			continue
		}
		raw, ok := f.Get(e.section, e.key)
		if def, _ := f.Get(e.section, e.key+`\default`); ok && def == "true" {
			if e.def != "" { // a default armcade has no value for (Azahar's auto region) reads unset
				values[e.setting] = e.def // the emulator uses its default, whatever is stored
			}
			continue
		}
		if ok {
			if n, isNumber := qtVariantNumber(raw); isNumber { // Azahar's integers (azaharVariants)
				raw = n
			}
			readOption(values, e.setting, raw, e.values)
		}
	}
}

// ApplySettings writes values into Eden's qt-config.ini, or a game's file. Eden rewrites its config when it exits,
// so a change made while it runs is lost until the next apply.
func (Eden) ApplySettings(home Home, at Place, values map[string]string) error {
	game := at.Game
	path, err := edenFile(home.Config, game)
	if err != nil {
		return err
	}
	f, err := ini.Load(path)
	if err != nil {
		return err
	}
	if dir, ok := values[config.UpdatesDir]; ok {
		setContentDir(f, dir)
	}
	if pad, ok := values[config.Controller]; ok {
		setPlayer1Pad(f, pad)
	}
	for _, e := range edenEnums {
		if value, ok := values[e.setting]; ok {
			setQt(f, e, value, game != "")
		}
	}
	return f.Save()
}

// steamPadGUID is Steam's virtual gamepad (an Xbox 360 pad, 28de:11ff) as Eden keys SDL pads: SDL's GUID with the
// name's CRC zeroed. Games launched from Steam see this pad, with the player's Steam Input layout, whatever the
// handheld's own controls are.
const steamPadGUID = "03000000de280000ff11000001000000"

// steamPadBinds maps Eden's player 1 inputs to the Steam pad's SDL buttons and axes. Face buttons go by position,
// as on a Switch: A is the east button (the Xbox pad's B).
func steamPadBinds() map[string]string {
	pad := "engine:sdl,port:0,guid:" + steamPadGUID
	button := func(n int) string { return pad + ",button:" + strconv.Itoa(n) }
	stick := func(x, y int) string {
		return fmt.Sprintf("%s,axis_x:%d,axis_y:%d,offset_x:0.000000,offset_y:0.000000,invert_x:+,invert_y:+,"+
			"deadzone:0.150000,range:0.950000", pad, x, y)
	}
	return map[string]string{
		"button_a": button(1), "button_b": button(0), "button_x": button(3), "button_y": button(2),
		"button_l": button(4), "button_r": button(5), "button_minus": button(6), "button_plus": button(7),
		"button_home": button(8), "button_lstick": button(9), "button_rstick": button(10),
		"button_zl": pad + ",axis:2,threshold:0.500000,invert:+", "button_zr": pad + ",axis:5,threshold:0.500000,invert:+",
		"button_dup": pad + ",hat:0,direction:up", "button_ddown": pad + ",hat:0,direction:down",
		"button_dleft": pad + ",hat:0,direction:left", "button_dright": pad + ",hat:0,direction:right",
		"lstick": stick(0, 1), "rstick": stick(3, 4),
	}
}

// setPlayer1Pad binds player 1 to pad ("steam"), or with "" gives the inputs back to Eden's defaults (the
// keyboard).
func setPlayer1Pad(f *ini.File, pad string) {
	binds := steamPadBinds()
	for _, input := range slices.Sorted(maps.Keys(binds)) {
		key, bind := "player_0_"+input, binds[input]
		if pad == "" {
			f.Delete("Controls", key, key+`\default`)
			continue
		}
		f.Set("Controls", key+`\default`, "false")
		f.Set("Controls", key, qtString(bind))
	}
}

// setContentDir makes dir Eden's only external content folder; "" leaves none.
func setContentDir(f *ini.File, dir string) {
	f.DeleteFunc("UI", func(k string) bool { return strings.HasPrefix(k, edenContentDirs+`\`) })
	n := 0
	if dir != "" {
		n = 1
		f.Set("UI", edenContentDirs+`\1\path`, qtString(dir))
	}
	f.Set("UI", edenContentDirs+`\size`, strconv.Itoa(n))
}

// setQt writes one of a Qt emulator's enums as it stores it, with its "\default" companion: the emulator ignores a
// stored value whose companion says it is the default; in a game's file (perGame), also "\use_global=false", or the
// emulator reads its own config's value. An empty value removes them all, so the emulator's default, or for a game
// its global value, applies.
func setQt(f *ini.File, e qtEnum, value string, perGame bool) {
	stored, ok := e.values[value]
	if !ok {
		f.Delete(e.section, e.key, e.key+`\default`, e.key+`\use_global`)
		return
	}
	if perGame {
		f.Set(e.section, e.key+`\use_global`, "false")
	}
	f.Set(e.section, e.key+`\default`, "false")
	f.Set(e.section, e.key, stored)
}

// qtString encodes s as a QSettings INI string value: quoted, so commas (a list otherwise), semicolons and
// non-ASCII text read back as written.
func qtString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// qtUnquote decodes a QSettings INI string value written quoted (qtString) or plain.
func qtUnquote(v string) string {
	if len(v) < 2 || v[0] != '"' || v[len(v)-1] != '"' {
		return v
	}
	return strings.NewReplacer(`\\`, `\`, `\"`, `"`).Replace(v[1 : len(v)-1])
}

// onOff maps an on/off setting to the booleans DuckStation and ARMSX2 write.
var onOff = map[string]string{"on": "true", "off": "false"}

// readOption records what an emulator stored for key: armcade's value for raw, values mapping one to the other, or
// raw itself under config.StoredKey when armcade has none for it, so it never reads as the default.
func readOption(values map[string]string, key, raw string, options map[string]string) {
	if option, ok := optionOf(options, raw); ok {
		values[key] = option
		return
	}
	values[config.StoredKey(key)] = raw
}

// optionOf returns armcade's value of what an emulator stored, values mapping one to the other.
func optionOf(values map[string]string, stored string) (string, bool) {
	for option, v := range values {
		if v == stored {
			return option, true
		}
	}
	return "", false
}

// setOrDelete sets section's key to value, or deletes it when value is "": the emulator's default then applies.
func setOrDelete(f *ini.File, section, key, value string) {
	if value == "" {
		f.Delete(section, key)
		return
	}
	f.Set(section, key, value)
}

// newDirs returns dirs, cleaned, that are not in have, each once.
func newDirs(have, dirs []string) []string {
	known := make(map[string]struct{}, len(have)+len(dirs))
	for _, d := range have {
		known[filepath.Clean(d)] = struct{}{}
	}
	var out []string
	for _, d := range dirs {
		d = filepath.Clean(d)
		if _, ok := known[d]; !ok {
			known[d] = struct{}{}
			out = append(out, d)
		}
	}
	return out
}

// addRecursivePaths adds dirs to [GameList] RecursivePaths, the folders scanned with their subfolders, a list written
// as the key repeated (PCSX2's GameList.cpp, DuckStation's game_list.cpp). A dir already in it, or in Paths (the
// folders scanned without their subfolders), is not added.
func addRecursivePaths(path string, dirs []string) error {
	f, err := ini.Load(path)
	if err != nil {
		return err
	}
	have := slices.Concat(f.Values("GameList", "Paths"), f.Values("GameList", "RecursivePaths"))
	for _, d := range newDirs(have, dirs) {
		f.Add("GameList", "RecursivePaths", d)
	}
	return f.Save()
}

// addQtGameDirs adds dirs to [UI] Paths\gamedirs, the array Eden's and Azahar's Qt configs keep (1-based, with its
// size), each scanned with its subfolders. Both add their own entries (own) to a list read empty, and to no other:
// written into one, they stay. Neither deletes the keys of an entry past size when the list shrinks: an entry
// written there drops them first, or a stale deep_scan\default=true would win over its deep_scan.
func addQtGameDirs(path string, own, dirs []string) error {
	const section, prefix = "UI", `Paths\gamedirs\`
	f, err := ini.Load(path)
	if err != nil {
		return err
	}
	raw, _ := f.Get(section, prefix+"size")
	n, _ := strconv.Atoi(raw)
	n = max(n, 0)
	have := make([]string, 0, n)
	for i := 1; i <= n; i++ {
		v, _ := f.Get(section, fmt.Sprintf("%s%d\\path", prefix, i))
		have = append(have, qtUnquote(v))
	}
	add := newDirs(have, dirs)
	if len(add) == 0 {
		return nil
	}
	entry := func(path string) string { // a new entry's key prefix, its stale keys dropped
		n++
		key := fmt.Sprintf("%s%d\\", prefix, n)
		f.DeleteFunc(section, func(k string) bool { return strings.HasPrefix(k, key) })
		f.Set(section, key+"path", path)
		return key
	}
	if n == 0 {
		for _, p := range own {
			entry(p)
		}
	}
	for _, d := range add {
		key := entry(qtString(d))
		f.Set(section, key+`deep_scan\default`, "false")
		f.Set(section, key+"deep_scan", "true")
	}
	f.Set(section, prefix+"size", strconv.Itoa(n))
	return f.Save()
}
