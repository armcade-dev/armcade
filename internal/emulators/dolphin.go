package emulators

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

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

// Command starts the game without Dolphin's window (-b), with overrides for this run only (-C, not saved in its
// config): fullscreen, and its analytics prompt already answered, so it never pops up over the game (analytics stay
// off, Dolphin's default).
func (Dolphin) Command(r LaunchRequest) Command {
	return Command{Args: []string{r.Executable, "-b", "-C", "Dolphin.Display.Fullscreen=True",
		"-C", "Dolphin.Analytics.PermissionAsked=True", "-e", r.Game}}
}

// dolphinSetting is a setting Dolphin keeps, for both its systems or one: where Dolphin's own config has it, and
// where a game's file has it (GameSettings/<game ID>.ini under ~/.local/share/dolphin-emu, in the legacy section
// and key Dolphin maps onto the same setting: Core/ConfigLoaders/GameConfigLoader.cpp).
type dolphinSetting struct {
	setting  string
	system   systems.ID        // "" for both
	values   map[string]string // armcade's value → what Dolphin stores; nil stores it as is
	def      string            // Dolphin's default, in armcade's values
	emulator dolphinPlace
	game     dolphinPlace
}

// dolphinPlace is an INI key in one of Dolphin's files, or a SYSCONF entry when file is "SYSCONF".
type dolphinPlace struct{ file, section, key string }

const dolphinSysconf = "SYSCONF"

var dolphinSettings = []dolphinSetting{
	{config.RenderScale, "", nil, "1",
		dolphinPlace{"GFX.ini", "Settings", "InternalResolution"},
		dolphinPlace{"", "Video_Settings", "InternalResolution"}},
	// The GameCube IPL's languages.
	{config.Language, systems.GameCubeID, map[string]string{
		"en-US": "0", "de-DE": "1", "fr-FR": "2", "es-ES": "3", "it-IT": "4", "nl-NL": "5",
	}, "en-US", dolphinPlace{"Dolphin.ini", "Core", "SelectedLanguage"}, dolphinPlace{"", "Core", "GameCubeLanguage"}},
	// The Wii's, in its NAND's SYSCONF (DiscIO::Language).
	{config.Language, systems.WiiID, map[string]string{
		"ja": "0", "en-US": "1", "de-DE": "2", "fr-FR": "3", "es-ES": "4", "it-IT": "5", "nl-NL": "6",
		"zh-CN": "7", "zh-TW": "8", "ko-KR": "9",
	}, "en-US", dolphinPlace{dolphinSysconf, "", "IPL.LNG"}, dolphinPlace{"", "Wii", "Language"}},
}

// Settings: the internal resolution, and the language of each system.
func (Dolphin) Settings() []config.Setting {
	var out []config.Setting
	for _, s := range dolphinSettings {
		spec := vocabulary(s.setting)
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

// where returns the file and the setting's place in it for at: Dolphin's config, or the game's file.
func (s dolphinSetting) where(home Home, at Place) (string, dolphinPlace, error) {
	if at.Game == "" {
		if s.emulator.file == dolphinSysconf {
			return filepath.Join(home.Data, "dolphin-emu", "Wii", "shared2", "sys", "SYSCONF"), s.emulator, nil
		}
		return filepath.Join(home.Config, "dolphin-emu", s.emulator.file), s.emulator, nil
	}
	_, id, ok := strings.Cut(at.Game, ":")
	if !ok || len(id) != 6 {
		return "", dolphinPlace{}, fmt.Errorf("dolphin: %q is not a GameCube or Wii game", at.Game)
	}
	return filepath.Join(home.Data, "dolphin-emu", "GameSettings", id+".ini"), s.game, nil
}

// dolphinSettingsOf returns the settings of system.
func dolphinSettingsOf(system systems.ID) []dolphinSetting {
	return slices.DeleteFunc(slices.Clone(dolphinSettings), func(s dolphinSetting) bool {
		return s.system != "" && s.system != system
	})
}

// ReadSettings reads Dolphin's config, or a game's file, for at's system: a key it does not hold is at Dolphin's
// default, or for a game follows Dolphin's.
func (Dolphin) ReadSettings(home Home, at Place) (map[string]string, error) {
	values := map[string]string{}
	for _, s := range dolphinSettingsOf(at.System) {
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
		}
		for option, stored := range s.values {
			if stored == raw {
				values[s.setting] = option
			}
		}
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

// ApplySettings writes values into Dolphin's config, or a game's file, for at's system; an empty value removes
// the key (Dolphin's default applies, or for a game Dolphin's value). Dolphin reads them when it starts.
func (Dolphin) ApplySettings(home Home, at Place, values map[string]string) error {
	for _, s := range dolphinSettingsOf(at.System) {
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
			err = writeSysconf(path, place.key, cmp.Or(value, s.values[s.def]))
		} else {
			err = editINI(path, func(f *ini.File) {
				if value == "" {
					f.DeleteFunc(place.section, func(k string) bool { return k == place.key })
					return
				}
				f.Set(place.section, place.key, value)
			})
		}
		if err != nil {
			return err
		}
	}
	return nil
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
