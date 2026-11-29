package emulators

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/ini"
	"github.com/armcade-dev/armcade/internal/state"
)

// Configurable is an emulator whose settings armcade reads and writes in the emulator's own config: that file is
// the only record of them, so what the user changes in the emulator shows as it is.
type Configurable interface {
	// Settings declares what the emulator takes: the vocabulary's keys it supports, with its own values, and keys
	// only it has.
	Settings() []config.Setting
	// ReadSettings returns the value of each setting in the emulator's config, in armcade's values, its default
	// included when the config says it uses it; a setting the config does not hold is left out.
	ReadSettings(userConfig string) (map[string]string, error)
	// ApplySettings writes values, already validated against Settings, into the emulator's config. It touches
	// only the keys in values: a key given empty is reset to the emulator's default.
	ApplySettings(userConfig string, values map[string]string) error
}

// edenContentDirs is the Qt array of folders Eden loads updates and DLC from ([UI] in qt-config.ini). Armcade owns
// it: folders added in Eden's own UI are replaced.
const edenContentDirs = `Paths\external_content_dirs`

// edenEnum is a setting written as one of Eden's enums: values map armcade's values to the enum's indexes
// (src/common/settings_enums.h, checked against v0.2.1).
type edenEnum struct {
	setting, section, key string
	values                map[string]int
	def                   string       // Eden's default, in armcade's values
	own                   *config.Spec // for a setting only Eden has; nil for one of the vocabulary
}

var edenEnums = []edenEnum{
	{config.Language, "System", "language_index", map[string]int{
		"ja": 0, "en-US": 1, "fr-FR": 2, "de-DE": 3, "it-IT": 4, "es-ES": 5, "ko-KR": 7, "nl-NL": 8, "pt-PT": 9,
		"ru-RU": 10, "en-GB": 12, "fr-CA": 13, "es-419": 14, "zh-CN": 15, "zh-TW": 16, "pt-BR": 17, "pl-PL": 18,
		"th-TH": 19,
	}, "en-US", nil},
	{config.Region, "System", "region_index", map[string]int{
		"japan": 0, "usa": 1, "europe": 2, "australia": 3, "china": 4, "korea": 5, "taiwan": 6,
	}, "usa", nil},
	{config.RenderScale, "Renderer", "resolution_setup", map[string]int{ // Res1X … Res8X; fractions left out
		"1": 3, "2": 6, "3": 7, "4": 8, "5": 9, "6": 10, "7": 11, "8": 12,
	}, "1", nil},
	{"console_mode", "System", "use_docked_mode", map[string]int{"handheld": 0, "docked": 1}, "docked", &config.Spec{
		Key: "console_mode", Kind: config.KindEnum, Scopes: []config.Scope{config.Emulator},
		Options: []string{"docked", "handheld"},
		Help:    "run games as on a Switch docked to a TV (higher resolution) or handheld",
	}},
}

const edenConfig = "qt-config.ini"

// Settings: the updates folder and Eden's enums, console_mode being Eden's own.
func (Eden) Settings() []config.Setting {
	updates := vocabulary(config.UpdatesDir)
	out := []config.Setting{{Spec: updates, Native: edenConfig + " [UI] " + edenContentDirs}}
	for _, e := range edenEnums {
		spec := e.spec()
		spec.Options, spec.Default = e.options(), e.def
		out = append(out, config.Setting{Spec: spec, Native: edenConfig + " [" + e.section + "] " + e.key})
	}
	return out
}

// spec returns the setting's spec: Eden's own, or the vocabulary's.
func (e edenEnum) spec() config.Spec {
	if e.own != nil {
		return *e.own
	}
	return vocabulary(e.setting)
}

// options returns the values Eden takes, in the spec's order.
func (e edenEnum) options() []string {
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

// ReadSettings reads Eden's qt-config.ini. Eden marks a value at its default with a "\default=true" companion: it
// reads as Eden's default.
func (Eden) ReadSettings(userConfig string) (map[string]string, error) {
	data, err := os.ReadFile(filepath.Join(userConfig, "eden", edenConfig))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	f := ini.Parse(data)
	values := map[string]string{}
	if size, _ := f.Get("UI", edenContentDirs+`\size`); size != "" && size != "0" {
		if dir, ok := f.Get("UI", edenContentDirs+`\1\path`); ok {
			values[config.UpdatesDir] = qtUnquote(dir)
		}
	}
	for _, e := range edenEnums {
		raw, ok := f.Get(e.section, e.key)
		if def, _ := f.Get(e.section, e.key+`\default`); ok && def == "true" {
			values[e.setting] = e.def // Eden uses its default, whatever is stored
			continue
		}
		index, err := strconv.Atoi(raw)
		if !ok || err != nil {
			continue
		}
		for option, i := range e.values {
			if i == index {
				values[e.setting] = option
			}
		}
	}
	return values, nil
}

// ApplySettings writes values into Eden's qt-config.ini. Eden rewrites its config when it exits, so a change made
// while it runs is lost until the next apply.
func (Eden) ApplySettings(userConfig string, values map[string]string) error {
	path := filepath.Join(userConfig, "eden", edenConfig)
	return editINI(path, func(f *ini.File) {
		if dir, ok := values[config.UpdatesDir]; ok {
			setContentDir(f, dir)
		}
		for _, e := range edenEnums {
			if value, ok := values[e.setting]; ok {
				setQt(f, e, value)
			}
		}
	})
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

// setQt writes one of Eden's enums as its index, with its "\default" companion: Eden ignores a stored value whose
// companion says it is the default. An empty value removes both, so Eden's default applies.
func setQt(f *ini.File, e edenEnum, value string) {
	index, ok := e.values[value]
	if !ok {
		f.DeleteFunc(e.section, func(k string) bool { return k == e.key || k == e.key+`\default` })
		return
	}
	f.Set(e.section, e.key+`\default`, "false")
	f.Set(e.section, e.key, strconv.Itoa(index))
}

// editINI applies edit to the INI file at path (created when missing) and writes it only when it changed.
func editINI(path string, edit func(*ini.File)) error {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	perm := fs.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		perm = info.Mode().Perm()
	}
	f := ini.Parse(data)
	edit(f)
	if out := f.Bytes(); !bytes.Equal(out, data) {
		return state.WriteFile(path, out, perm)
	}
	return nil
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
