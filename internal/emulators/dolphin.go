package emulators

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/ini"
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

// dolphinSetting is a setting Dolphin keeps in one of its INIs: section and key in the emulator's file (under
// ~/.config/dolphin-emu), and the legacy section and key a game's file uses (GameSettings/<game ID>.ini, under
// ~/.local/share/dolphin-emu), which Dolphin maps onto the same setting.
type dolphinSetting struct {
	setting              string
	file, section, key   string
	gameSection, gameKey string
}

var dolphinSettings = []dolphinSetting{
	{config.RenderScale, "GFX.ini", "Settings", "InternalResolution", "Video_Settings", "InternalResolution"},
}

// Settings: the internal resolution, for Dolphin or a game.
func (Dolphin) Settings() []config.Setting {
	var out []config.Setting
	for _, s := range dolphinSettings {
		spec := vocabulary(s.setting)
		spec.Default = "1"
		out = append(out, config.Setting{Spec: spec, Native: s.file + " [" + s.section + "] " + s.key})
	}
	return out
}

// dolphinGameFile returns Dolphin's file of game ("gc:GALE01"), named after its game ID.
func dolphinGameFile(home Home, game string) (string, error) {
	_, id, ok := strings.Cut(game, ":")
	if !ok || len(id) != 6 {
		return "", fmt.Errorf("dolphin: %q is not a GameCube or Wii game", game)
	}
	return filepath.Join(home.Data, "dolphin-emu", "GameSettings", id+".ini"), nil
}

// ReadSettings reads Dolphin's INIs, or a game's file: a key it does not hold is at Dolphin's default, or for a game
// follows Dolphin's.
func (Dolphin) ReadSettings(home Home, game string) (map[string]string, error) {
	values := map[string]string{}
	for _, s := range dolphinSettings {
		path, section, key := filepath.Join(home.Config, "dolphin-emu", s.file), s.section, s.key
		if game != "" {
			var err error
			if path, err = dolphinGameFile(home, game); err != nil {
				return nil, err
			}
			section, key = s.gameSection, s.gameKey
		}
		data, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		if v, ok := ini.Parse(data).Get(section, key); ok {
			values[s.setting] = v
		}
	}
	return values, nil
}

// ApplySettings writes values into Dolphin's INIs, or a game's file; an empty value removes the key. Dolphin reads
// them when it starts.
func (Dolphin) ApplySettings(home Home, game string, values map[string]string) error {
	for _, s := range dolphinSettings {
		value, ok := values[s.setting]
		if !ok {
			continue
		}
		path, section, key := filepath.Join(home.Config, "dolphin-emu", s.file), s.section, s.key
		if game != "" {
			var err error
			if path, err = dolphinGameFile(home, game); err != nil {
				return err
			}
			section, key = s.gameSection, s.gameKey
		}
		err := editINI(path, func(f *ini.File) {
			if value == "" {
				f.DeleteFunc(section, func(k string) bool { return k == key })
				return
			}
			f.Set(section, key, value)
		})
		if err != nil {
			return err
		}
	}
	return nil
}
