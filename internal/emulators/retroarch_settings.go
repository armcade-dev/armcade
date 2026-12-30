package emulators

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/armcade-dev/armcade/internal/config"
)

// retroarchSetting is a setting of RetroArch's own config, one key of it. RetroArch reads it from base.cfg and, over
// it, from the overrides of the core and of the game in config/<Core>/ (retroarchCoreFile), as its menu saves them.
type retroarchSetting struct {
	setting, key string
	def          string // RetroArch's default, in armcade's values; "" when it has none of them
	values       map[string]string
	own          *config.Spec // for a setting only RetroArch has; nil for one of the vocabulary
}

var retroarchSettings = []retroarchSetting{
	// enum aspect_ratio (gfx/video_defines.h): the core's own is 22, the whole screen 24.
	{config.AspectRatio, "aspect_ratio_index", "auto",
		map[string]string{"auto": "22", "4:3": "0", "16:9": "1", "stretch": "24"}, nil},
	{"integer_scale", "video_scale_integer", "off", retroarchOnOff, &config.Spec{
		Key: "integer_scale", Kind: config.KindEnum, Options: []string{"on", "off"},
		Help: "enlarge the picture by whole multiples only, so every pixel is the same size; it may leave a border",
	}},
	{"smoothing", "video_smooth", "off", retroarchOnOff, &config.Spec{
		Key: "smoothing", Kind: config.KindEnum, Options: []string{"on", "off"},
		Help: "blur the edges between pixels when the picture is enlarged; a filter (video_shader) may do its own",
	}},
	// Left on, unlike the other emulators': RetroArch adjusts the audio to the screen's pace, which it has from VSync.
	{config.VSync, "video_vsync", "on", retroarchOnOff, nil},
	// enum retro_language (libretro.h). Without it RetroArch takes the system's.
	{"menu_language", "user_language", "", map[string]string{
		"en-US": "0", "ja": "1", "fr-FR": "2", "es-ES": "3", "de-DE": "4", "it-IT": "5", "nl-NL": "6", "pt-BR": "7",
		"pt-PT": "8", "ru-RU": "9", "ko-KR": "10", "zh-TW": "11", "zh-CN": "12", "pl-PL": "14", "en-GB": "30",
	}, &config.Spec{
		Key: "menu_language", Kind: config.KindEnum, Options: config.Languages,
		Help: "language of RetroArch's menu, and of the cores and games that follow it",
	}},
}

var retroarchOnOff = map[string]string{"on": "true", "off": "false"}

// retroarchOwnSettings declares them: RetroArch reads any of its keys at every level, though vsync is offered for all
// of it alone.
func retroarchOwnSettings() []config.Setting {
	out := make([]config.Setting, len(retroarchSettings))
	for i, s := range retroarchSettings {
		var spec config.Spec
		if s.own != nil {
			spec = *s.own
		} else {
			spec = vocabulary(s.setting)
		}
		if s.setting != config.VSync {
			spec.Scopes = []config.Scope{config.ScopeEmulator, config.ScopeCore, config.ScopeGame}
		}
		spec.Options = optionsIn(spec.Options, s.values)
		spec.Default = s.def
		out[i] = config.Setting{Spec: spec, Native: "retroarch.cfg " + s.key}
	}
	return out
}

// retroarchCoreFile is the file of at's level that RetroArch keeps in its config folder with ext (.cfg, its
// overrides; .opt, core options; .slangp, shaders): <Core>/<Core><ext>, or a game's <Core>/<game><ext>. <Core> is
// the name the core gives itself (retroarchLibrary), <game> the name of the file RetroArch is handed, without its
// extension.
func retroarchCoreFile(home Home, at Place, ext string) (string, error) {
	library, err := retroarchLibrary(home, at.Core)
	if err != nil {
		return "", err
	}
	name := library
	if at.Path != "" {
		name = strings.TrimSuffix(filepath.Base(at.Path), filepath.Ext(at.Path))
	}
	return filepath.Join(retroarchConfigDir(home), library, name+ext), nil
}

func retroarchConfigDir(home Home) string {
	return filepath.Join(retroarchRoot(home), retroarchFolders["rgui_config_directory"])
}

// retroarchSettingsFile is where RetroArch keeps its own settings at at's level.
func retroarchSettingsFile(home Home, at Place) (string, error) {
	if at.Core == "" {
		return retroarchBaseCfg(home), nil
	}
	return retroarchCoreFile(home, at, ".cfg")
}

// addRetroarchDefaults gives base.cfg the keys it lacks: a core's or a game's override of a key that is not there has
// no value to go back to when RetroArch exits, which then saves it in base.cfg, for every core. The language needs
// none: RetroArch asks the system for it again.
func addRetroarchDefaults(base *retroarchCfg) {
	for _, s := range retroarchSettings {
		if _, ok := base.get(s.key); !ok && s.def != "" {
			base.set(s.key, s.values[s.def])
		}
	}
}

func readRetroarchSettings(home Home, at Place, values map[string]string) error {
	path, err := retroarchSettingsFile(home, at)
	if err != nil {
		return err
	}
	f, err := readRetroarchCfg(path)
	if err != nil {
		return err
	}
	for _, s := range retroarchSettings {
		if raw, ok := f.get(s.key); ok {
			readOption(values, s.setting, raw, s.values)
		}
	}
	return nil
}

func applyRetroarchSettings(home Home, at Place, values map[string]string) error {
	for _, s := range retroarchSettings {
		value, ok := values[s.setting]
		if !ok {
			continue
		}
		path, err := retroarchSettingsFile(home, at)
		if err != nil {
			return err
		}
		if at.Core == "" {
			if err := seedRetroarchBase(home); err != nil {
				return err
			}
		}
		err = editRetroarchCfg(path, func(f *retroarchCfg) {
			if value == "" {
				f.delete(s.key)
			} else {
				f.set(s.key, s.values[value])
			}
		})
		if err != nil {
			return err
		}
		if at.Core != "" {
			if err := removeEmpty(path); err != nil {
				return err
			}
		}
	}
	return nil
}

// removeEmpty removes the file at path when nothing is left in it.
func removeEmpty(path string) error {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil || info.Size() > 0 {
		return err
	}
	return os.Remove(path)
}
