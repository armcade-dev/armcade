package emulators

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"iter"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/ini"
	"github.com/armcade-dev/armcade/internal/state"
	"github.com/armcade-dev/armcade/internal/sysconf"
	"github.com/armcade-dev/armcade/internal/systems"
)

// Dolphin is the GameCube and Wii emulator (https://dolphin-emu.org). On Linux it keeps its config in
// ~/.config/dolphin-emu and its data (per-game settings, the Wii NAND) in ~/.local/share/dolphin-emu, unless a
// ~/.dolphin-emu folder exists.
type Dolphin struct{}

func (Dolphin) ID() string { return "dolphin" }

func (Dolphin) Name() string { return "Dolphin" }

func (Dolphin) Systems() []systems.ID { return []systems.ID{systems.GameCubeID, systems.WiiID} }

// Command starts the game without Dolphin's window (-b), fullscreen, with no dialog over it that a pad cannot
// answer, through overrides for this run only (-C, not saved in its config): its analytics prompt already answered
// (analytics stay off, Dolphin's default), no confirmation to stop (Steam's exit closes the window), panic alerts
// only logged (a warning would hold the game until closed), no warning on NKit images, and the next disc of a
// multi-disc game (a playlist, .m3u, as the game) put in when the game asks for it.
func (Dolphin) Command(r LaunchRequest) Command {
	args := []string{r.Executable, "-b"}
	for _, o := range dolphinOverrides {
		args = append(args, "-C", o)
	}
	return Command{Args: append(args, "-e", r.Game)}
}

// OpenCommand opens Dolphin's window. Of a game's overrides it keeps the one that keeps Dolphin from asking, on
// each start until answered, whether to report usage statistics: armcade never writes that answer to its config.
func (Dolphin) OpenCommand(r LaunchRequest) Command {
	return Command{Args: []string{r.Executable, "-C", "Dolphin.Analytics.PermissionAsked=True"}, Env: qtScale(r)}
}

var dolphinOverrides = []string{
	"Dolphin.Display.Fullscreen=True",
	"Dolphin.Analytics.PermissionAsked=True",
	"Dolphin.Interface.ConfirmStop=False",
	"Dolphin.Interface.UsePanicHandlers=False",
	"Dolphin.Interface.SkipNKitWarning=True",
	"Dolphin.Core.AutoDiscChange=True",
}

// dolphinSetting is a setting Dolphin keeps, for both its systems or one: where Dolphin's own config has it, and
// where a game's file has it (GameSettings/<game ID>.ini under ~/.local/share/dolphin-emu, in the legacy section
// and key Dolphin maps onto the same setting: Core/ConfigLoaders/GameConfigLoader.cpp). A setting of one system is
// that system's (config.ScopeSystem): Dolphin keeps no other settings per system.
type dolphinSetting struct {
	setting  string
	system   systems.ID        // the one whose setting it is, in Dolphin's config too; "" for both
	values   map[string]string // armcade's value → what Dolphin stores; nil stores it as is
	def      string            // Dolphin's default, in armcade's values
	emulator dolphinPlace
	game     dolphinPlace // zero for a setting that is Dolphin's alone, not a game's
	own      *config.Spec // Dolphin's own setting, or a vocabulary one Dolphin narrows; nil for the vocabulary's
}

// dolphinPlace is an INI key in one of Dolphin's files, or a SYSCONF entry when file is "SYSCONF".
type dolphinPlace struct{ file, section, key string }

const dolphinSysconf = "SYSCONF"

// dolphinScales are the internal resolutions Dolphin offers, whole multiples up to its MaxInternalResolution (12),
// stored as they are; its 0 (auto, the window's size) is not a multiple.
var dolphinScales = map[string]string{
	"1": "1", "2": "2", "3": "3", "4": "4", "5": "5", "6": "6", "7": "7", "8": "8", "9": "9", "10": "10", "11": "11",
	"12": "12",
}

var dolphinSettings = []dolphinSetting{
	{config.RenderScale, "", dolphinScales, "1",
		dolphinPlace{"GFX.ini", "Settings", "InternalResolution"},
		dolphinPlace{"", "Video_Settings", "InternalResolution"}, nil},
	// Off is Dolphin's default, specialised shaders built while the game waits; on is its hybrid ubershaders, drawing
	// with a generic shader while the specialised one builds in the background.
	{config.AsyncShaders, "", map[string]string{"on": "2", "off": "0"}, "off",
		dolphinPlace{"GFX.ini", "Settings", "ShaderCompilationMode"},
		dolphinPlace{"", "Video_Settings", "ShaderCompilationMode"}, nil},
	{"precompile_shaders", "", map[string]string{"on": "True", "off": "False"}, "off",
		dolphinPlace{"GFX.ini", "Settings", "WaitForShadersBeforeStarting"},
		dolphinPlace{"", "Video_Settings", "WaitForShadersBeforeStarting"}, &config.Spec{
			Key: "precompile_shaders", Kind: config.KindEnum, Options: []string{"on", "off"},
			Help: "build the shaders cached by earlier runs before the game starts: a longer start, less stutter",
		}},
	// AspectMode (VideoCommon/VideoConfig.h): Auto, ForceWide, ForceStandard, Stretch.
	{config.AspectRatio, "", map[string]string{"auto": "0", "16:9": "1", "4:3": "2", "stretch": "3"}, "auto",
		dolphinPlace{"GFX.ini", "Settings", "AspectRatio"},
		dolphinPlace{"", "Video_Settings", "AspectRatio"}, nil},
	// Its widescreen hack. A Wii game that is 16:9 by itself (the console's own setting) needs none.
	{config.Widescreen, "", map[string]string{"on": "True", "off": "False"}, "off",
		dolphinPlace{"GFX.ini", "Settings", "wideScreenHack"},
		dolphinPlace{"", "Video_Settings", "wideScreenHack"}, nil},
	{config.VSync, "", map[string]string{"on": "True", "off": "False"}, "off",
		dolphinPlace{"GFX.ini", "Hardware", "VSync"}, dolphinPlace{}, nil},
	// The GameCube IPL's languages.
	{config.Language, systems.GameCubeID, map[string]string{
		"en-US": "0", "de-DE": "1", "fr-FR": "2", "es-ES": "3", "it-IT": "4", "nl-NL": "5",
	}, "en-US", dolphinPlace{"Dolphin.ini", "Core", "SelectedLanguage"}, dolphinPlace{"", "Core", "GameCubeLanguage"},
		nil},
	// The Wii's, in its NAND's SYSCONF (DiscIO::Language).
	{config.Language, systems.WiiID, map[string]string{
		"ja": "0", "en-US": "1", "de-DE": "2", "fr-FR": "3", "es-ES": "4", "it-IT": "5", "nl-NL": "6",
		"zh-CN": "7", "zh-TW": "8", "ko-KR": "9",
	}, "en-US", dolphinPlace{dolphinSysconf, "", "IPL.LNG"}, dolphinPlace{"", "Wii", "Language"}, nil},
}

// Settings: player 1's pad and the Wii Remote's layout on it, the internal resolution, how and when shaders are
// built, and each system's language.
func (Dolphin) Settings() []config.Setting {
	out := make([]config.Setting, 0, 2+len(dolphinSettings))
	out = append(out, config.Setting{Spec: vocabulary(config.Controller),
		Native: "GCPadNew.ini [GCPad1], WiimoteNew.ini [Wiimote1]"})
	out = append(out, config.Setting{Spec: dolphinWiiSpec(), Systems: []systems.ID{systems.WiiID},
		Native: "WiimoteNew.ini [Wiimote1]; for a game, GameSettings [Controls] WiimoteProfile1"})
	for _, s := range dolphinSettings {
		spec := s.spec()
		spec.Scopes = []config.Scope{config.ScopeEmulator}
		if s.system != "" {
			spec.Scopes = []config.Scope{config.ScopeSystem}
		}
		if s.game != (dolphinPlace{}) {
			spec.Scopes = append(spec.Scopes, config.ScopeGame)
		}
		spec.Default = s.def
		if s.values != nil {
			spec.Options = slices.DeleteFunc(slices.Clone(spec.Options), func(o string) bool {
				_, ok := s.values[o]
				return !ok
			})
		}
		native := s.emulator.file + " [" + s.emulator.section + "] " + s.emulator.key
		if s.emulator.file == dolphinSysconf {
			native = "the Wii NAND's SYSCONF " + s.emulator.key
		}
		setting := config.Setting{Spec: spec, Native: native}
		if s.system != "" {
			setting.Systems = []systems.ID{s.system}
		}
		out = append(out, setting)
	}
	return out
}

// spec returns the setting's spec: Dolphin's own, or the vocabulary's.
func (s dolphinSetting) spec() config.Spec {
	if s.own != nil {
		return *s.own
	}
	return vocabulary(s.setting)
}

// where returns the file and the setting's place in it for at: the game's file, or Dolphin's config, which is also
// where a system's own setting is.
func (s dolphinSetting) where(home Home, at Place) (string, dolphinPlace, error) {
	if at.Game == "" {
		if s.emulator.file == dolphinSysconf {
			return filepath.Join(home.Data, "dolphin-emu", "Wii", "shared2", "sys", "SYSCONF"), s.emulator, nil
		}
		return filepath.Join(home.Config, "dolphin-emu", s.emulator.file), s.emulator, nil
	}
	path, err := dolphinGameSettings(home, at.Game)
	return path, s.game, err
}

// dolphinGameSettings is the GameSettings file of game (its identity, "wii:RMCP01"), named after its game ID.
func dolphinGameSettings(home Home, game string) (string, error) {
	_, id, ok := systems.SplitIdentity(game)
	if !ok || len(id) != 6 {
		return "", fmt.Errorf("dolphin: %q is not a GameCube or Wii game", game)
	}
	return filepath.Join(home.Data, "dolphin-emu", "GameSettings", id+".ini"), nil
}

// dolphinSettingsOf yields the settings Dolphin keeps at at's level.
func dolphinSettingsOf(at Place) iter.Seq[dolphinSetting] {
	return func(yield func(dolphinSetting) bool) {
		for _, s := range dolphinSettings {
			if s.system != "" && s.system != at.System || at.Game != "" && s.game == (dolphinPlace{}) {
				continue
			}
			if !yield(s) {
				return
			}
		}
	}
}

// ReadSettings reads the files of at's level: a key they do not hold follows the next wider one.
func (Dolphin) ReadSettings(home Home, at Place) (map[string]string, error) {
	values := map[string]string{}
	if at.Game == "" && at.Scope != config.ScopeSystem {
		pad, err := readDolphinPad(home)
		if err != nil {
			return nil, err
		}
		if pad != "" {
			values[config.Controller] = pad
		}
	}
	if at.System == systems.WiiID {
		if err := readDolphinWii(home, at, values); err != nil {
			return nil, err
		}
	}
	for s := range dolphinSettingsOf(at) {
		path, place, err := s.where(home, at)
		if err != nil {
			return nil, err
		}
		raw, ok, err := readDolphin(path, place)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if s.values == nil {
			values[s.setting] = raw
			continue
		}
		readOption(values, s.setting, raw, s.values)
	}
	return values, nil
}

func readDolphin(path string, place dolphinPlace) (string, bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if place.file != dolphinSysconf {
		v, ok := ini.Parse(data).Get(place.section, place.key)
		return v, ok, nil
	}
	f, err := sysconf.Parse(data)
	if err != nil {
		return "", false, nil // Dolphin replaces an invalid SYSCONF with its defaults
	}
	b, ok := f.Byte(place.key)
	return strconv.Itoa(int(b)), ok, nil
}

// ApplySettings writes values into the files of at's level; an empty value removes the key, so the next wider level's
// applies, or Dolphin's default. Dolphin reads them when it starts.
func (Dolphin) ApplySettings(home Home, at Place, values map[string]string) error {
	if pad, ok := values[config.Controller]; ok && at.Game == "" {
		if err := setDolphinPad(home, pad); err != nil {
			return err
		}
	}
	if layout, ok := values[dolphinWiiController]; ok && at.System == systems.WiiID {
		if err := applyDolphinWii(home, at, layout); err != nil {
			return err
		}
	}
	for s := range dolphinSettingsOf(at) {
		value, ok := values[s.setting]
		if !ok {
			continue
		}
		if s.values != nil && value != "" {
			value = s.values[value]
		}
		path, place, err := s.where(home, at)
		if err != nil {
			return err
		}
		if place.file == dolphinSysconf {
			if err := writeDolphinSysconf(home, path, place.key, cmp.Or(value, s.values[s.def])); err != nil {
				return err
			}
			continue
		}
		f, err := ini.Load(path)
		if err != nil {
			return err
		}
		setOrDelete(f, place.section, place.key, value)
		if err := f.Save(); err != nil {
			return err
		}
	}
	return nil
}

// writeDolphinSysconf sets a byte entry of the NAND's SYSCONF at path and of Dolphin's backup of it, when there is
// one: Dolphin backs it up while a Wii game runs and, if that run was killed, copies the backup over the NAND's on its
// next start (Core/WiiRoot.cpp), which would undo the change.
func writeDolphinSysconf(home Home, path, key, value string) error {
	if err := writeSysconf(path, key, value); err != nil {
		return err
	}
	backup := filepath.Join(home.Data, "dolphin-emu", "Backup", "SYSCONF")
	if _, err := os.Stat(backup); err != nil {
		return nil
	}
	return writeSysconf(backup, key, value)
}

// writeSysconf sets a byte entry of the Wii's SYSCONF, starting from Dolphin's defaults when its NAND has none yet.
func writeSysconf(path, key, value string) error {
	n, err := strconv.Atoi(value)
	if err != nil || n < 0 || n > 0xff {
		return fmt.Errorf("dolphin: %s takes a byte, not %q", key, value)
	}
	f := sysconf.Defaults()
	if data, err := os.ReadFile(path); err == nil {
		if parsed, err := sysconf.Parse(data); err == nil {
			f = parsed
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	f.SetByte(key, byte(n))
	data, err := f.Bytes()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return state.WriteFile(path, data, 0o644)
}

// dolphinSteamPad is Steam's virtual gamepad through Dolphin's evdev backend, named as the kernel names it.
// Dolphin's SDL backend names it after Steam's virtualgamepadinfo.txt instead, which changes with the handheld
// ("#SettingsController_SteamController" on an Odin 3, "SteamOS Handheld Controller" on a Thor).
const dolphinSteamPad = "evdev/0/Microsoft X-Box 360 pad 0"

// The pad's controls as Dolphin's evdev backend names them: buttons by their event code without BTN_ (the Xbox
// X button is BTN_NORTH, its Y BTN_WEST), axes by index in event code order (X, Y, the left trigger, RX, RY, the right
// trigger, then the d-pad's hat); a vertical axis grows downwards.
const (
	padSouth, padEast, padX, padY = "`SOUTH`", "`EAST`", "`NORTH`", "`WEST`"
	padLB, padRB                  = "`TL`", "`TR`"
	padBack, padStart, padGuide   = "`SELECT`", "`START`", "`MODE`"
	padL3, padR3                  = "`THUMBL`", "`THUMBR`"
	padLT, padRT                  = "`Axis 2+`", "`Axis 5+`"
	padDpadUp, padDpadDown        = "`Axis 7-`", "`Axis 7+`"
	padDpadLeft, padDpadRight     = "`Axis 6-`", "`Axis 6+`"
)

// dolphinGCPad is GameCube pad 1 on the gamepad, laid out as Dolphin's own SDL Gamepad profile
// (Data/Sys/Profiles/GCPad): face buttons by position, Z on the right shoulder.
var dolphinGCPad = map[string]string{
	"Buttons/A": padSouth, "Buttons/B": padEast, "Buttons/X": padX, "Buttons/Y": padY,
	"Buttons/Z": padRB, "Buttons/Start": padStart,
	"Main Stick/Up": "`Axis 1-`", "Main Stick/Down": "`Axis 1+`", "Main Stick/Left": "`Axis 0-`",
	"Main Stick/Right": "`Axis 0+`", "Main Stick/Calibration": "100.00",
	"C-Stick/Up": "`Axis 4-`", "C-Stick/Down": "`Axis 4+`", "C-Stick/Left": "`Axis 3-`",
	"C-Stick/Right": "`Axis 3+`", "C-Stick/Calibration": "100.00",
	"Triggers/L": padLT, "Triggers/R": padRT, "Triggers/L-Analog": padLT, "Triggers/R-Analog": padRT,
	"D-Pad/Up": padDpadUp, "D-Pad/Down": padDpadDown, "D-Pad/Left": padDpadLeft, "D-Pad/Right": padDpadRight,
}

const dolphinGCPadFile, dolphinGCPadSection = "GCPadNew.ini", "GCPad1"

// readDolphinPad tells whether player 1 is on Steam's virtual gamepad.
func readDolphinPad(home Home) (string, error) {
	f, err := ini.Load(filepath.Join(home.Config, "dolphin-emu", dolphinGCPadFile))
	if err != nil {
		return "", err
	}
	if device, _ := f.Get(dolphinGCPadSection, "Device"); device == dolphinSteamPad {
		return "steam", nil
	}
	return "", nil
}

// setDolphinPad binds GameCube pad 1 and Wii Remote 1 to pad ("steam"), replacing their bindings, or with "" gives
// them back to Dolphin's defaults (the keyboard). Wii Remote 1 keeps its layout when it has one of armcade's, or gets
// the first one.
func setDolphinPad(home Home, pad string) error {
	gc, err := ini.Load(filepath.Join(home.Config, "dolphin-emu", dolphinGCPadFile))
	if err != nil {
		return err
	}
	gc.Clear(dolphinGCPadSection) // player 1 is armcade's: no stale binding
	if pad != "" {
		gc.Set(dolphinGCPadSection, "Device", dolphinSteamPad)
		for _, key := range slices.Sorted(maps.Keys(dolphinGCPad)) {
			gc.Set(dolphinGCPadSection, key, dolphinGCPad[key])
		}
	}
	if err := gc.Save(); err != nil {
		return err
	}
	f, err := ini.Load(dolphinWiimoteFile(home))
	if err != nil {
		return err
	}
	if pad == "" {
		f.Clear(dolphinWiimoteSection)
		return f.Save()
	}
	layout := dolphinWiiFirst
	if device, _ := f.Get(dolphinWiimoteSection, "Device"); device == dolphinSteamPad {
		if l, ok := wiiLayoutOf(f, dolphinWiimoteSection); ok {
			layout = l
		}
	}
	return setDolphinWiimote(home, layout)
}

// dolphinAchievements is where Dolphin keeps its RetroAchievements account, token included.
func dolphinAchievements(home Home) string {
	return filepath.Join(home.Config, "dolphin-emu", "RetroAchievements.ini")
}

// dolphinAchievementsHost is the server armcade's Dolphin signs in to, over plain HTTP: its AppImage ships no CA
// certificates, so it reaches no HTTPS host and clears the token after failing to sign in. The token travels
// unencrypted (docs/retroachievements.md). A Flatpak's runtime has them: it keeps Dolphin's own HTTPS host.
const dolphinAchievementsHost = "http://retroachievements.org"

// SetAchievements writes the account into RetroAchievements.ini ([Achievements] Username, ApiToken, Enabled) and
// points Dolphin at dolphinAchievementsHost, or a Flatpak at its default host. Hardcore (HardcoreEnabled, on by
// default in Dolphin) is left as it is.
func (Dolphin) SetAchievements(home Home, a Achievements) error {
	path := dolphinAchievements(home)
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		if err := state.WriteFile(path, nil, 0o600); err != nil { // it holds the token: the user's only
			return err
		}
	}
	f, err := ini.Load(path)
	if err != nil {
		return err
	}
	if a.User == "" {
		f.Delete("Achievements", "Username", "ApiToken", "HostUrl")
		f.Set("Achievements", "Enabled", "False")
	} else {
		f.Set("Achievements", "Username", a.User)
		f.Set("Achievements", "ApiToken", a.Token)
		if home.Install == catalog.InstallTypeFlatpak {
			f.Delete("Achievements", "HostUrl")
		} else {
			f.Set("Achievements", "HostUrl", dolphinAchievementsHost)
		}
		f.Set("Achievements", "Enabled", "True")
	}
	return f.Save()
}

// ReadAchievements reads the account from RetroAchievements.ini.
func (Dolphin) ReadAchievements(home Home) (AchievementsState, error) {
	f, err := ini.Load(dolphinAchievements(home))
	if err != nil {
		return AchievementsState{}, err
	}
	var s AchievementsState
	s.Account.User, _ = f.Get("Achievements", "Username")
	s.Account.Token, _ = f.Get("Achievements", "ApiToken")
	enabled, _ := f.Get("Achievements", "Enabled")
	hardcore, ok := f.Get("Achievements", "HardcoreEnabled")
	s.Enabled = strings.EqualFold(enabled, "true")
	s.Hardcore = !ok || strings.EqualFold(hardcore, "true") // Dolphin's default is on
	return s, nil
}

// AddGameDirs: Dolphin.ini's [General] ISOPath0 to ISOPath<ISOPaths-1> (Core/Config/MainSettings.cpp,
// GetIsoPaths). Its RecursiveISOPaths, one choice for every folder, stays the user's.
func (Dolphin) AddGameDirs(home Home, dirs []string) error {
	f, err := ini.Load(filepath.Join(home.Config, "dolphin-emu", "Dolphin.ini"))
	if err != nil {
		return err
	}
	raw, _ := f.Get("General", "ISOPaths")
	n, _ := strconv.Atoi(raw)
	n = max(n, 0)
	have := make([]string, 0, n)
	for i := range n {
		if v, _ := f.Get("General", fmt.Sprintf("ISOPath%d", i)); v != "" {
			have = append(have, v)
		}
	}
	add := newDirs(have, dirs)
	if len(add) == 0 {
		return nil
	}
	for i, d := range add {
		f.Set("General", fmt.Sprintf("ISOPath%d", n+i), d)
	}
	f.Set("General", "ISOPaths", strconv.Itoa(n+len(add)))
	return f.Save()
}
