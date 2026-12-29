package emulators

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/state"
	"github.com/armcade-dev/armcade/internal/systems"
)

// RetroArch is the libretro frontend (https://www.retroarch.com). It runs no system itself: it loads a libretro
// core. Video, audio, input and the menu are RetroArch's, so what every core shares is set here. What it downloads
// from the libretro buildbot (Frontend) lives in ~/.local/share/retroarch/, for all its builds.
//
// Armcade keeps two files in ~/.config/retroarch/armcade/, away from the user's own retroarch.cfg:
//   - base.cfg, passed as --config: RetroArch's own, which it rewrites whole when it exits.
//   - armcade.cfg, passed as --appendconfig, so its keys win: the ones armcade pins before each run and the
//     settings it holds (the pad, the RetroAchievements account).
//
// RetroArch saves the appended values into the base config too, which is why that is never the user's.
type RetroArch struct{}

const retroarchID = "retroarch"

func (RetroArch) ID() string { return retroarchID }

func (RetroArch) Name() string { return "RetroArch" }

// Systems: none of its own, as a game runs with a core.
func (RetroArch) Systems() []systems.ID { return []systems.ID{} }

// Command starts the game with the request's core, or with none RetroArch's menu.
func (RetroArch) Command(r LaunchRequest) Command {
	if r.Core == "" {
		return retroarchCommand(r.Executable, r.Home)
	}
	return retroarchCommand(r.Executable, r.Home, "-L", r.Core, r.Game)
}

// OpenCommand opens RetroArch's menu on armcade's config files, as a game does.
func (RetroArch) OpenCommand(r LaunchRequest) Command {
	return retroarchCommand(r.Executable, r.Home)
}

// retroarchCommand starts the RetroArch at exe on armcade's two config files, followed by args.
// DISABLE_AUTO_UPDATES keeps the AppImage's self-updater hook from asking to update.
func retroarchCommand(exe string, home Home, args ...string) Command {
	return Command{
		Args: append([]string{exe, "--config", retroarchBaseCfg(home), "--appendconfig", retroarchArmcadeCfg(home)},
			args...),
		Env: []string{"DISABLE_AUTO_UPDATES=1"},
	}
}

func retroarchRoot(home Home) string { return filepath.Join(home.Config, "retroarch") }

func retroarchBaseCfg(home Home) string {
	return filepath.Join(retroarchRoot(home), "armcade", "base.cfg")
}

func retroarchArmcadeCfg(home Home) string {
	return filepath.Join(retroarchRoot(home), "armcade", "armcade.cfg")
}

// retroarchSeed is what a new base.cfg starts with, RetroArch's to change afterwards: the glcore video driver, which
// slang shaders and hardware-rendered cores need, and the Ozone menu, made for a pad.
const retroarchSeed = "video_driver = \"glcore\"\nmenu_driver = \"ozone\"\n"

// seedRetroarchBase creates base.cfg when there is none: before the first game, and before a setting is written there.
func seedRetroarchBase(home Home) error {
	base := retroarchBaseCfg(home)
	if exists(base) {
		return nil
	}
	// For its user alone: RetroArch saves the appended values there, the RetroAchievements token included.
	return state.WriteFile(base, []byte(retroarchSeed), 0o600)
}

// retroarchFolders are the keys naming the folders RetroArch keeps its files in, each under its config folder:
// BIOS files, saves, savestates, and the overrides and options of cores and games.
var retroarchFolders = map[string]string{
	"system_directory":      "system",
	"savefile_directory":    "saves",
	"savestate_directory":   "states",
	"rgui_config_directory": "config",
}

// retroarchData is where RetroArch keeps what armcade downloads for it from the buildbot, whichever build runs.
func retroarchData(home Home) string { return filepath.Join(home.Data, "retroarch") }

// retroarchResources are the buildbot's zips its AppImage lacks, and the RetroArch's key naming each one's folder:
// its menu's icons and fonts, the cores' info files (their names, the BIOS files they read) and slang shaders.
var retroarchResources = []struct{ key, name, path string }{
	{"assets_directory", "assets", "assets/frontend/assets.zip"},
	{"libretro_info_path", "info", "assets/frontend/info.zip"},
	{"video_shader_dir", "shaders", "assets/frontend/shaders_slang.zip"},
}

// retroarchCores are the cores armcade recommends, in retroarch_cores.json: which runs each system well, best
// first. Data the adapter owns, whichever of its builds loads them.
//
//go:embed retroarch_cores.json
var retroarchCores []byte

// retroarchCoreList parses retroarch_cores.json once. The tests read it: a damaged one never ships.
var retroarchCoreList = sync.OnceValue(func() []Core {
	var cores []Core
	if err := json.Unmarshal(retroarchCores, &cores); err != nil {
		panic("retroarch_cores.json: " + err.Error())
	}
	return cores
})

// Cores: retroarch_cores.json's.
func (RetroArch) Cores() []Core { return retroarchCoreList() }

// CoresDir: ~/.local/share/retroarch/cores/.
func (RetroArch) CoresDir(home Home) string { return filepath.Join(retroarchData(home), "cores") }

// Resources: in ~/.local/share/retroarch/<name>/.
func (RetroArch) Resources(home Home) []Resource {
	out := make([]Resource, len(retroarchResources))
	for i, r := range retroarchResources {
		out[i] = Resource{Name: r.name, Path: r.path, Dir: filepath.Join(retroarchData(home), r.name)}
	}
	return out
}

// retroarchUnattended keep RetroArch from showing what a game launched from Steam must not: its start screen, a
// second press to quit, its updaters (armcade installs cores and assets), a pause when Steam's overlay takes the
// focus, a window. It saves its config on exit, so what is changed in its menu stays, and Start+Select
// (input_menu_toggle_gamepad_combo 4) opens that menu.
var retroarchUnattended = map[string]string{
	"rgui_show_start_screen":          "false",
	"quit_press_twice":                "false",
	"menu_show_online_updater":        "false",
	"menu_show_core_updater":          "false",
	"pause_nonactive":                 "false",
	"video_fullscreen":                "true",
	"config_save_on_exit":             "true",
	"global_core_options":             "false", // each core's options in a file of its own (retroarchOptions)
	"input_menu_toggle_gamepad_combo": "4",
	// A core's and a game's own settings, options and shader in config/ are read, and without a notice on each start.
	"auto_overrides_enable":                  "true",
	"game_specific_options":                  "true",
	"notification_show_config_override_load": "false",
}

// retroarchPinned returns the keys of armcade.cfg that Prepare sets, whatever they held: with shaders on and loaded
// by themselves, a core's or a game's preset in config/ is drawn (video_shader).
func retroarchPinned(home Home) map[string]string {
	pinned := maps.Clone(retroarchUnattended)
	pinned["video_shader_enable"] = "true"
	pinned["auto_shaders_enable"] = "true"
	for key, dir := range retroarchFolders {
		pinned[key] = filepath.Join(retroarchRoot(home), dir)
	}
	for _, r := range retroarchResources {
		pinned[r.key] = filepath.Join(retroarchData(home), r.name)
	}
	return pinned
}

// retroarchSaves are the extensions of the saves cores name after the content: RetroArch's own .srm, and the
// Sega CD backup RAM Genesis Plus GX keeps per game (.brm).
var retroarchSaves = []string{".srm", ".brm"}

// CarrySave copies other's save (retroarchSaves) to game's name in every folder of saves that has the first and not the
// second: RetroArch names a save after the content's file, in a folder per core or in saves itself. Savestates
// and the disc a playlist was left at (.ldci) are not carried.
func (RetroArch) CarrySave(home Home, game, other string) error {
	saves := filepath.Join(retroarchRoot(home), retroarchFolders["savefile_directory"])
	entries, err := os.ReadDir(saves)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	stem := func(path string) string { return strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)) }
	dirs := []string{saves}
	for _, e := range entries {
		if e.IsDir() {
			dirs = append(dirs, filepath.Join(saves, e.Name()))
		}
	}
	for _, dir := range dirs {
		for _, ext := range retroarchSaves {
			from, to := filepath.Join(dir, stem(other)+ext), filepath.Join(dir, stem(game)+ext)
			data, err := os.ReadFile(from)
			if err != nil || exists(to) {
				continue // no save to carry, or one already there: never written over
			}
			if err := state.WriteFile(to, data, 0o644); err != nil {
				return err
			}
		}
	}
	return nil
}

// Prepare creates RetroArch's folders and base.cfg when missing, with the defaults a core's or a game's own settings
// need there (addRetroarchDefaults), gives it the .info of the cores that bring their
// own, and pins armcade.cfg's keys.
func (RetroArch) Prepare(home Home) error {
	for _, dir := range retroarchFolders {
		if err := os.MkdirAll(filepath.Join(retroarchRoot(home), dir), 0o755); err != nil {
			return err
		}
	}
	if err := seedRetroarchBase(home); err != nil {
		return err
	}
	if err := retroarchCoreInfos(home); err != nil {
		return err
	}
	if err := editRetroarchCfg(retroarchBaseCfg(home), addRetroarchDefaults); err != nil {
		return err
	}
	pinned := retroarchPinned(home)
	return editRetroarchCfg(retroarchArmcadeCfg(home), func(f *retroarchCfg) {
		for _, key := range slices.Sorted(maps.Keys(pinned)) {
			f.set(key, pinned[key])
		}
	})
}

// retroarchCoreInfos copies into info/ the .info a core of its own origin brings next to its file, when info/ lacks
// it or holds another: the buildbot's info.zip knows no such core, and unpacking it again drops the copy. Only
// with info/ there, as a resource whose folder exists is never downloaded.
func retroarchCoreInfos(home Home) error {
	dir := filepath.Join(retroarchData(home), "info")
	if !exists(dir) {
		return nil
	}
	infos, err := filepath.Glob(filepath.Join(RetroArch{}.CoresDir(home), "*", "*"+coreInfoSuffix))
	if err != nil {
		return err
	}
	for _, src := range infos {
		want, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		dst := filepath.Join(dir, filepath.Base(src))
		if got, err := os.ReadFile(dst); err == nil && bytes.Equal(got, want) {
			continue
		}
		if err := copyFile(src, dst); err != nil {
			return err
		}
	}
	return nil
}

// retroarchSteamPad binds player 1 to Steam's virtual gamepad: the sdl2 joypad driver, which gives it SDL's
// GameController layout whatever the handheld's own controls are, with RetroArch's autoconfig off, as armcade
// installs no autoconfig profiles. RetroPad buttons go by position, as on a SNES pad: b is the south button.
// Validated on the Odin 3.
var retroarchSteamPad = map[string]string{
	"input_joypad_driver":          "sdl2",
	"input_autodetect_enable":      "false",
	"input_player1_b_btn":          "0",
	"input_player1_a_btn":          "1",
	"input_player1_y_btn":          "2",
	"input_player1_x_btn":          "3",
	"input_player1_select_btn":     "4",
	"input_player1_start_btn":      "6",
	"input_player1_l3_btn":         "7",
	"input_player1_r3_btn":         "8",
	"input_player1_l_btn":          "9",
	"input_player1_r_btn":          "10",
	"input_player1_up_btn":         "11",
	"input_player1_down_btn":       "12",
	"input_player1_left_btn":       "13",
	"input_player1_right_btn":      "14",
	"input_player1_l2_axis":        "+4",
	"input_player1_r2_axis":        "+5",
	"input_player1_l_x_plus_axis":  "+0",
	"input_player1_l_x_minus_axis": "-0",
	"input_player1_l_y_plus_axis":  "+1",
	"input_player1_l_y_minus_axis": "-1",
	"input_player1_r_x_plus_axis":  "+2",
	"input_player1_r_x_minus_axis": "-2",
	"input_player1_r_y_plus_axis":  "+3",
	"input_player1_r_y_minus_axis": "-3",
}

// Settings: player 1's pad, RetroArch's own (retroarchSettings) and the shader, for all of it, a core or a game; and
// the options of the cores armcade knows (retroarchOptions), for the core or a game.
func (RetroArch) Settings() []config.Setting {
	pad := config.Setting{Spec: vocabulary(config.Controller),
		Native: "armcade.cfg input_joypad_driver, input_autodetect_enable, input_player1_*"}
	return slices.Concat([]config.Setting{pad}, retroarchCoreSettings(), []config.Setting{retroarchShaderSetting()},
		retroarchOwnSettings())
}

// ReadSettings reads what RetroArch keeps at at's level: its config and, for a core or a game, their overrides; the
// core's options; and the shader. A game given without its file and core has none, and neither does a core whose
// name armcade cannot tell, not installed: a settings screen still reads.
func (RetroArch) ReadSettings(home Home, at Place) (map[string]string, error) {
	values := map[string]string{}
	if at.Core != "" {
		_, err := retroarchLibrary(home, at.Core)
		if errs.CodeOf(err) == errs.CodeCoreMissing {
			return values, nil
		}
		if err != nil {
			return nil, err
		}
	}
	switch {
	case at.Core == "" && (at.Game != "" || at.Path != ""):
		return values, nil
	case at.Core == "":
		if err := readRetroarchPad(home, values); err != nil {
			return nil, err
		}
	default:
		if err := readCoreSettings(home, at, values); err != nil {
			return nil, err
		}
	}
	if err := readRetroarchSettings(home, at, values); err != nil {
		return nil, err
	}
	return values, readRetroarchShader(home, at, values)
}

// readRetroarchPad reads player 1's pad: steam only when every key of retroarchSteamPad is there.
func readRetroarchPad(home Home, values map[string]string) error {
	f, err := readRetroarchCfg(retroarchArmcadeCfg(home))
	if err != nil {
		return err
	}
	for key, want := range retroarchSteamPad {
		if got, ok := f.get(key); !ok || got != want {
			return nil
		}
	}
	values[config.Controller] = "steam"
	return nil
}

// ApplySettings writes values where RetroArch keeps them at at's level (ReadSettings).
func (RetroArch) ApplySettings(home Home, at Place, values map[string]string) error {
	if at.Core == "" && (at.Game != "" || at.Path != "") || at.Game != "" && at.Path == "" {
		return fmt.Errorf("retroarch keeps a game's settings by its file and core: %+v", at)
	}
	if at.Core != "" {
		if err := applyCoreSettings(home, at, values); err != nil {
			return err
		}
	} else if pad, ok := values[config.Controller]; ok {
		if err := applyRetroarchPad(home, pad); err != nil {
			return err
		}
	}
	if err := applyRetroarchSettings(home, at, values); err != nil {
		return err
	}
	if shader, ok := values[config.VideoShader]; ok {
		return applyRetroarchShader(home, at, shader)
	}
	return nil
}

// applyRetroarchPad writes the pad into armcade.cfg. Unset, exactly the keys of retroarchSteamPad are removed, from
// base.cfg too, where RetroArch saved them when it last exited: its own binding applies again.
func applyRetroarchPad(home Home, pad string) error {
	keys := slices.Sorted(maps.Keys(retroarchSteamPad))
	if pad == "" {
		return retroarchForget(home, keys)
	}
	return editRetroarchCfg(retroarchArmcadeCfg(home), func(f *retroarchCfg) {
		for _, key := range keys {
			f.set(key, retroarchSteamPad[key])
		}
	})
}

// retroarchForget removes keys from armcade.cfg and from base.cfg, which holds the copy RetroArch saved of every
// appended value when it last exited.
func retroarchForget(home Home, keys []string) error {
	for _, path := range []string{retroarchArmcadeCfg(home), retroarchBaseCfg(home)} {
		err := editRetroarchCfg(path, func(f *retroarchCfg) {
			for _, key := range keys {
				f.delete(key)
			}
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// SetAchievements writes the account into armcade.cfg (cheevos_username, cheevos_token, cheevos_enable), where it
// wins over what RetroArch keeps in base.cfg. Signing out also removes the copy RetroArch saved there. Hardcore
// (cheevos_hardcore_mode_enable, on by default in RetroArch) is left as it is.
func (RetroArch) SetAchievements(home Home, a Achievements) error {
	if a.User == "" {
		if err := retroarchForget(home, []string{"cheevos_username", "cheevos_token"}); err != nil {
			return err
		}
		return editRetroarchCfg(retroarchArmcadeCfg(home), func(f *retroarchCfg) { f.set("cheevos_enable", "false") })
	}
	return editRetroarchCfg(retroarchArmcadeCfg(home), func(f *retroarchCfg) {
		f.set("cheevos_username", a.User)
		f.set("cheevos_token", a.Token)
		f.set("cheevos_enable", "true")
	})
}

// ReadAchievements reads the account from armcade.cfg, and hardcore from it or, as RetroArch's own setting, from
// base.cfg.
func (RetroArch) ReadAchievements(home Home) (AchievementsState, error) {
	f, err := readRetroarchCfg(retroarchArmcadeCfg(home))
	if err != nil {
		return AchievementsState{}, err
	}
	base, err := readRetroarchCfg(retroarchBaseCfg(home))
	if err != nil {
		return AchievementsState{}, err
	}
	var s AchievementsState
	s.Account.User, _ = f.get("cheevos_username")
	s.Account.Token, _ = f.get("cheevos_token")
	enabled, _ := f.get("cheevos_enable")
	hardcore, ok := f.get("cheevos_hardcore_mode_enable")
	if !ok {
		hardcore, ok = base.get("cheevos_hardcore_mode_enable")
	}
	s.Enabled = enabled == "true"
	s.Hardcore = !ok || hardcore == "true" // RetroArch's default is on
	return s, nil
}
