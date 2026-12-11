package emulators

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/armcade-dev/armcade/internal/toml"
)

// MelonDS is the Nintendo DS emulator (https://melonds.kuribo64.net). It keeps one TOML file for all games:
// ~/.config/melonDS/melonDS.toml.
type MelonDS struct{}

func (MelonDS) ID() string { return "melonds" }

func (MelonDS) Name() string { return "melonDS" }

func (MelonDS) Systems() []systems.ID { return []systems.ID{systems.NDSID} }

// Command starts the game fullscreen (-f).
func (MelonDS) Command(r LaunchRequest) Command {
	return Command{Args: []string{r.Executable, "-f", r.Game}}
}

// OpenCommand opens melonDS's window.
func (MelonDS) OpenCommand(r LaunchRequest) Command {
	return Command{Args: []string{r.Executable}, Env: qtScale(r)}
}

func melondsTOML(home Home) string { return filepath.Join(home.Config, "melonDS", "melonDS.toml") }

// Prepare pins what a game launched from Steam needs: UseGL, because the DRM lease and the GL scaling need it, and
// PauseLostFocus off, because Steam's overlay takes the focus and a paused game would wait for it. melonDS loads a
// file with only these keys as is, taking its defaults for the rest. It also points saves and savestates at
// melonDS's own data folder when they are not set: by default melonDS writes them next to the ROM, so moving a game
// (games move) would leave them behind. A folder set by the user or another tool stays.
func (MelonDS) Prepare(home Home) error {
	data, err := os.ReadFile(melondsTOML(home))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	current := toml.Parse(data)
	folders := map[string]string{} // key -> folder armcade sets
	for key, dir := range map[string]string{"SaveFilePath": "saves", "SavestatePath": "savestates"} {
		if raw, _ := current.Get("Instance0", key); raw == "" || raw == `""` {
			folders[key] = filepath.Join(home.Data, "melonDS", dir)
		}
	}
	for _, dir := range folders {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return editTOML(melondsTOML(home), func(f *toml.File) {
		f.Set("Screen", "UseGL", "true")
		f.Set("", "PauseLostFocus", "false")
		for _, key := range slices.Sorted(maps.Keys(folders)) {
			f.Set("Instance0", key, toml.Quote(folders[key]))
		}
	})
}

// melondsPadButtons are the buttons of [Instance0.Joystick] on Steam's virtual Xbox 360 pad, by SDL joystick
// index (the d-pad on hat 0, as melonDS stores hats). Nintendo layout by position, as Eden's: the DS A is the east
// button. Unverified on hardware.
var melondsPadButtons = map[string]string{
	"A": "1", "B": "0", "X": "3", "Y": "2", "L": "4", "R": "5", "Select": "6", "Start": "7",
	"Up": "257", "Right": "258", "Down": "260", "Left": "264",
}

const melondsJoystick = "Instance0.Joystick"

// melondsEnum is a setting stored as one number of the TOML file.
type melondsEnum struct {
	key, table, name string
	values           map[string]string // option -> stored
	spec             config.Spec
	native           string // a note for people
}

var melondsEnums = func() []melondsEnum {
	language := vocabulary(config.Language)
	language.Options = []string{"ja", "en-US", "fr-FR", "de-DE", "it-IT", "es-ES", "zh-CN"}
	language.Default = "en-US"
	scale := vocabulary(config.RenderScale)
	scale.Options = slices.DeleteFunc(slices.Clone(scale.Options), func(o string) bool {
		n, err := strconv.Atoi(o)
		return err != nil || n < 1 || n > 16
	})
	scale.Default = "1"
	scales := make(map[string]string, len(scale.Options))
	for _, o := range scale.Options {
		scales[o] = o
	}
	own := func(key, help, def string, options ...string) config.Spec {
		return config.Spec{Key: key, Kind: config.KindEnum, Options: options, Default: def, Help: help}
	}
	return []melondsEnum{
		{config.Language, "Instance0.Firmware", "Language", map[string]string{
			"ja": "0", "en-US": "1", "fr-FR": "2", "de-DE": "3", "it-IT": "4", "es-ES": "5", "zh-CN": "6"},
			language, ""},
		{config.RenderScale, "3D.GL", "ScaleFactor", scales, scale, "used by the opengl and compute renderers"},
		{"renderer", "3D", "Renderer", map[string]string{"software": "0", "opengl": "1", "compute": "2"},
			own("renderer", "how 3D is drawn: software is the most accurate; opengl and compute draw at render_scale",
				"software", "software", "opengl", "compute"), ""},
		{"screen_layout", "Instance0.Window0", "ScreenLayout", map[string]string{
			"natural": "0", "vertical": "1", "horizontal": "2", "hybrid": "3"},
			own("screen_layout",
				"where the two DS screens go on one display; with a second panel the bottom screen goes there",
				"natural", "natural", "vertical", "horizontal", "hybrid"), ""},
	}
}()

// Settings: player 1's pad, the firmware language, the 3D renderer and its scale, and the screen layout. melonDS
// has one config for all games, so none is per game.
func (MelonDS) Settings() []config.Setting {
	pad := vocabulary(config.Controller)
	settings := make([]config.Setting, 0, 1+len(melondsEnums))
	settings = append(settings,
		config.Setting{Spec: pad, Native: "melonDS.toml [Instance0] JoystickID, [Instance0.Joystick]"})
	for _, e := range melondsEnums {
		native := "melonDS.toml [" + e.table + "] " + e.name
		if e.native != "" {
			native += ": " + e.native
		}
		settings = append(settings, config.Setting{Spec: e.spec, Native: native})
	}
	for i := range settings {
		settings[i].Scopes = []config.Scope{config.ScopeEmulator}
	}
	return settings
}

func melondsNoGame(at Place) error {
	if at.Game != "" {
		return fmt.Errorf("melonds has no per-game settings: %q", at.Game)
	}
	return nil
}

// ReadSettings reads melonDS.toml. The pad reads as steam only when every button is Steam's map.
func (MelonDS) ReadSettings(home Home, at Place) (map[string]string, error) {
	if err := melondsNoGame(at); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(melondsTOML(home))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	f := toml.Parse(data)
	values := map[string]string{}
	if id, _ := f.Get("Instance0", "JoystickID"); id == "0" && melondsPadIsSteam(f) {
		values[config.Controller] = "steam"
	}
	for _, e := range melondsEnums {
		if raw, ok := f.Get(e.table, e.name); ok {
			readOption(values, e.key, raw, e.values)
		}
	}
	return values, nil
}

func melondsPadIsSteam(f *toml.File) bool {
	for button, want := range melondsPadButtons {
		if got, ok := f.Get(melondsJoystick, button); !ok || got != want {
			return false
		}
	}
	return true
}

// ApplySettings writes melonDS.toml; an empty value removes the key, so melonDS's default applies. Unsetting the
// pad removes only the keys armcade wrote: the user's hotkeys stay.
func (MelonDS) ApplySettings(home Home, at Place, values map[string]string) error {
	if err := melondsNoGame(at); err != nil {
		return err
	}
	return editTOML(melondsTOML(home), func(f *toml.File) {
		if pad, ok := values[config.Controller]; ok {
			if pad == "" {
				f.Delete("Instance0", "JoystickID")
				for button := range melondsPadButtons {
					f.Delete(melondsJoystick, button)
				}
			} else {
				f.Set("Instance0", "JoystickID", "0")
				for _, button := range slices.Sorted(maps.Keys(melondsPadButtons)) {
					f.Set(melondsJoystick, button, melondsPadButtons[button])
				}
			}
		}
		for _, e := range melondsEnums {
			if option, ok := values[e.key]; ok {
				if option == "" {
					f.Delete(e.table, e.name)
				} else {
					f.Set(e.table, e.name, e.values[option])
				}
			}
		}
	})
}
