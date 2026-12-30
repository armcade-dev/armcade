package emulators

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/ini"
	"github.com/armcade-dev/armcade/internal/state"
	"github.com/armcade-dev/armcade/internal/systems"
)

// PPSSPP is the PSP emulator (https://www.ppsspp.org). On Linux its memory stick is ~/.config/ppsspp: its config is
// PSP/SYSTEM/ppsspp.ini there, and a game's own settings PSP/SYSTEM/<disc ID>_ppsspp.ini, which holds only what the
// game sets over PPSSPP's (keys it lacks follow ppsspp.ini). It maps any gamepad by itself, Steam's included, so it
// has no controller setting.
type PPSSPP struct{}

func (PPSSPP) ID() string { return "ppsspp" }

func (PPSSPP) Name() string { return "PPSSPP" }

func (PPSSPP) Systems() []systems.ID { return []systems.ID{systems.PSPID} }

// Command starts the game fullscreen; --pause-menu-exit makes the pause menu's Exit quit PPSSPP, back to Steam,
// instead of opening PPSSPP's game browser, which is no use in a game Steam launched.
func (PPSSPP) Command(r LaunchRequest) Command {
	return Command{Args: []string{r.Executable, "--fullscreen", "--pause-menu-exit", r.Game}}
}

// OpenCommand opens PPSSPP's menu.
func (PPSSPP) OpenCommand(r LaunchRequest) Command {
	return Command{Args: []string{r.Executable}}
}

// ppssppSetting is a setting PPSSPP keeps under the same section and key in ppsspp.ini and in a game's file.
type ppssppSetting struct {
	setting, section, key string
	values                map[string]string // armcade's value → what PPSSPP stores
	def                   string            // PPSSPP's default, in armcade's values; "" when it has none fixed
	auto                  string            // what PPSSPP stores for a default armcade has no value for: reads unset
}

var ppssppSettings = []ppssppSetting{
	// 1x to 10x, as its menu offers; its 0 (auto, the window's size) is not a multiple. It defaults to 2x on a screen
	// 1000 pixels wide or more, 1x below.
	{config.RenderScale, "Graphics", "InternalResolution", map[string]string{
		"1": "1", "2": "2", "3": "3", "4": "4", "5": "5", "6": "6", "7": "7", "8": "8", "9": "9", "10": "10",
	}, "", "0"},
	{config.VSync, "Graphics", "VerticalSync", map[string]string{"on": "True", "off": "False"}, "on", ""},
	// The PSP's system language (PSP_SYSTEMPARAM_LANGUAGE_*); its -1, the default, follows PPSSPP's own UI
	// language.
	{config.Language, "SystemParam", "GameLanguage", map[string]string{
		"ja": "0", "en-US": "1", "fr-FR": "2", "es-ES": "3", "de-DE": "4", "it-IT": "5", "nl-NL": "6", "pt-PT": "7",
		"ru-RU": "8", "ko-KR": "9", "zh-TW": "10", "zh-CN": "11",
	}, "", "-1"},
}

// Settings: the updates folder, whose DLC it reads from its memory stick (see pspDLCLinks); the internal
// resolution and the system language, for PPSSPP or a game; VSync, for PPSSPP.
func (PPSSPP) Settings() []config.Setting {
	out := make([]config.Setting, 0, 1+len(ppssppSettings))
	out = append(out, config.Setting{Spec: vocabulary(config.UpdatesDir),
		Native: "ppsspp.ini [" + ppssppArmcadeSection + "] " + ppssppUpdatesDir + ", linked into PSP/GAME"})
	for _, s := range ppssppSettings {
		spec := vocabulary(s.setting)
		spec.Default = s.def
		spec.Options = slices.DeleteFunc(slices.Clone(spec.Options), func(o string) bool {
			_, ok := s.values[o]
			return !ok
		})
		out = append(out, config.Setting{Spec: spec, Native: "ppsspp.ini [" + s.section + "] " + s.key})
	}
	return out
}

// pspDiscID is how a PSP game is named in its identity and its settings file ("ULUS10041").
var pspDiscID = regexp.MustCompile(`^[A-Z]{4}\d{5}$`)

// ppssppFile returns ppsspp.ini, or the file of game ("psp:ULUS10041") when it is not "".
func ppssppFile(userConfig, game string) (string, error) {
	dir := filepath.Join(userConfig, "ppsspp", "PSP", "SYSTEM")
	if game == "" {
		return filepath.Join(dir, "ppsspp.ini"), nil
	}
	id, ok := strings.CutPrefix(game, string(systems.PSPID)+":")
	if !ok || !pspDiscID.MatchString(id) {
		return "", fmt.Errorf("ppsspp: %q is not a PSP game", game)
	}
	return filepath.Join(dir, id+"_ppsspp.ini"), nil
}

// InstallDefaults turns VSync off.
func (PPSSPP) InstallDefaults(home Home) (map[string]string, error) {
	path, err := ppssppFile(home.Config, "")
	if err != nil {
		return nil, err
	}
	f, err := ini.Load(path)
	if err != nil {
		return nil, err
	}
	return vsyncInstallDefault(f, "Graphics", "VerticalSync"), nil
}

// ReadSettings reads ppsspp.ini, or a game's file: a key it does not hold is at PPSSPP's default, or for a game
// follows ppsspp.ini. A value armcade does not offer (auto) reads as unset.
func (PPSSPP) ReadSettings(home Home, at Place) (map[string]string, error) {
	path, err := ppssppFile(home.Config, at.Game)
	if err != nil {
		return nil, err
	}
	f, err := ini.Load(path)
	if err != nil {
		return nil, err
	}
	values := map[string]string{}
	if dir := readPPSSPPUpdatesDir(f); at.Game == "" && dir != "" {
		values[config.UpdatesDir] = dir
	}
	for _, s := range ppssppSettings {
		raw, ok := f.Get(s.section, s.key)
		if !ok {
			continue
		}
		if raw != s.auto {
			readOption(values, s.setting, raw, s.values)
		}
	}
	return values, nil
}

// ApplySettings writes values into ppsspp.ini, or a game's file; an empty value removes the key (PPSSPP's default
// applies, or for a game ppsspp.ini's). PPSSPP reads them when it starts, and rewrites a game's file whole when the
// game stops (every per-game key, at the value it ran with): from then on the game keeps its own copy of each. A new
// updates folder has its DLC linked into the memory stick, and the old one's unlinked.
func (PPSSPP) ApplySettings(home Home, at Place, values map[string]string) error {
	path, err := ppssppFile(home.Config, at.Game)
	if err != nil {
		return err
	}
	f, err := ini.Load(path)
	if err != nil {
		return err
	}
	if dir, ok := values[config.UpdatesDir]; ok && at.Game == "" {
		links := func(dir string) extraLinks { return pspDLCLinks(ppssppGameDir(home.Config), dir) }
		if err := changeLinks(links, readPPSSPPUpdatesDir(f), dir); err != nil {
			return err
		}
		setOrDelete(f, ppssppArmcadeSection, ppssppUpdatesDir, dir)
	}
	for _, s := range ppssppSettings {
		value, ok := values[s.setting]
		switch {
		case !ok:
		case value == "":
			f.Delete(s.section, s.key)
		default:
			f.Set(s.section, s.key, s.values[value])
		}
	}
	return f.Save()
}

// Prepare links the DLC in the updates folder into the memory stick, for DLC added to it since (games copy), and
// unlinks what was removed from it. A game runs without its DLC rather than not at all (a memory stick on exFAT,
// which holds no links): only setting the folder reports why it cannot be linked.
func (PPSSPP) Prepare(home Home) error {
	path, _ := ppssppFile(home.Config, "")
	f, err := ini.Load(path)
	if err != nil {
		return err
	}
	dir := readPPSSPPUpdatesDir(f)
	_ = pspDLCLinks(ppssppGameDir(home.Config), dir).apply(dir, dir)
	return nil
}

// ppssppToken is where PPSSPP keeps its RetroAchievements token: the token alone, next to ppsspp.ini.
func ppssppToken(userConfig string) string {
	return filepath.Join(userConfig, "ppsspp", "PSP", "SYSTEM", "ppsspp_retroachievements.dat")
}

// SetAchievements writes the account into ppsspp.ini ([Achievements] AchievementsUserName, AchievementsEnable) and
// the token file. Hardcore (AchievementsChallengeMode, on by default in PPSSPP) is left as it is.
func (PPSSPP) SetAchievements(home Home, a Achievements) error {
	token := ppssppToken(home.Config)
	if a.Token == "" {
		if err := os.Remove(token); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	} else if err := state.WriteFile(token, []byte(a.Token), 0o600); err != nil {
		return err
	}
	path, _ := ppssppFile(home.Config, "")
	f, err := ini.Load(path)
	if err != nil {
		return err
	}
	if a.User == "" {
		f.Delete("Achievements", "AchievementsUserName")
		f.Set("Achievements", "AchievementsEnable", "False")
	} else {
		f.Set("Achievements", "AchievementsUserName", a.User)
		f.Set("Achievements", "AchievementsEnable", "True")
	}
	return f.Save()
}

// ReadAchievements reads the account from ppsspp.ini and the token file.
func (PPSSPP) ReadAchievements(home Home) (AchievementsState, error) {
	path, _ := ppssppFile(home.Config, "")
	f, err := ini.Load(path)
	if err != nil {
		return AchievementsState{}, err
	}
	token, err := os.ReadFile(ppssppToken(home.Config))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return AchievementsState{}, err
	}
	var s AchievementsState
	s.Account.User, _ = f.Get("Achievements", "AchievementsUserName")
	s.Account.Token = strings.TrimSpace(string(token))
	enabled, _ := f.Get("Achievements", "AchievementsEnable")
	hardcore, ok := f.Get("Achievements", "AchievementsChallengeMode")
	s.Enabled = strings.EqualFold(enabled, "true")
	s.Hardcore = !ok || strings.EqualFold(hardcore, "true") // PPSSPP's default is on
	return s, nil
}

// AddGameDirs: ppsspp.ini's [PinnedPaths], the folders its game browser pins (Core/Config.cpp): it reads every key
// of the section, which it writes as Path0 to Path<n-1>; new ones go past the highest, so a file edited by hand
// loses none. It unpins one that is gone.
func (PPSSPP) AddGameDirs(home Home, dirs []string) error {
	path, err := ppssppFile(home.Config, "")
	if err != nil {
		return err
	}
	f, err := ini.Load(path)
	if err != nil {
		return err
	}
	keys := f.Keys("PinnedPaths")
	have := make([]string, 0, len(keys))
	next := 0
	for _, k := range keys {
		v, _ := f.Get("PinnedPaths", k)
		have = append(have, v)
		if digits, ok := strings.CutPrefix(k, "Path"); ok {
			if n, err := strconv.Atoi(digits); err == nil {
				next = max(next, n+1)
			}
		}
	}
	for i, d := range newDirs(have, dirs) {
		f.Set("PinnedPaths", fmt.Sprintf("Path%d", next+i), d)
	}
	return f.Save()
}
