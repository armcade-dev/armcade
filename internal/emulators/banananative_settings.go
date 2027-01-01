package emulators

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/systems"
)

// bananaSettingsFile is the launcher's settings of every game, in ~/.config/<folder>: lines NAME=VALUE the
// launcher exports to the host when it starts a game, the first line of a name winning. A game's own are in
// <TITLE ID>.env beside it, read first, and a console's in <system>.env (switch.env, switch2.env), read between the
// two by a program with consoleFiles. A line starting with '#' is switched off.
const bananaSettingsFile = "settings.env"

// bananaOption is a setting Banana Native or its fork takes as an environment variable of its host.
type bananaOption struct {
	setting, name string
	values        map[string]string // armcade's values to the variable's
	def           string            // what applies with no line, in armcade's values
	perSystem     bool              // set for each console apart: the Switch and the Switch 2 differ in what they can run
	own           *config.Spec      // for a setting no other emulator has; nil for one of the vocabulary
}

// bananaOptions are those of both: the host reads DM_LANG as a console language code (hle_oe.c dm_lang_code) and gives the game the
// nearest one it has; DM_OPMODE as a mode's name, or its number (bananaModes); NX_FPS_CAP is the launcher's, which
// limits the frame rate the way the game's profile says.
var bananaOptions = []bananaOption{
	{config.Language, "DM_LANG", map[string]string{
		"ja": "ja", "en-US": "en-US", "en-GB": "en-GB", "fr-FR": "fr", "fr-CA": "fr-CA", "de-DE": "de", "it-IT": "it",
		"es-ES": "es", "es-419": "es-419", "nl-NL": "nl", "pt-PT": "pt", "pt-BR": "pt-BR", "ru-RU": "ru", "pl-PL": "pl",
		"ko-KR": "ko", "zh-CN": "zh-Hans", "zh-TW": "zh-Hant", "th-TH": "th",
	}, "en-US", false, nil},
	{config.ConsoleMode, "DM_OPMODE", map[string]string{"handheld": "handheld", "docked": "docked"}, "handheld", true, nil},
	{"fps_limit", "NX_FPS_CAP", map[string]string{"auto": "0", "30": "30", "40": "40", "45": "45", "60": "60"}, "auto",
		true,
		&config.Spec{
			Key: "fps_limit", Kind: config.KindEnum, Scopes: []config.Scope{config.ScopeEmulator, config.ScopeGame},
			Options: []string{"auto", "30", "40", "45", "60"},
			Help:    "the most frames a second a game may run at; auto leaves it to the game",
		}},
}

// bananaModes are the numbers the host also takes for a mode: a file written by hand may hold them.
var bananaModes = map[string]string{"0": "handheld", "1": "docked"}

func (o bananaOption) spec() config.Spec {
	if o.own != nil {
		return *o.own
	}
	return vocabulary(o.setting)
}

// options are the settings b takes, in the order they are shown and written.
func (b bananaProgram) options() []bananaOption { return slices.Concat(bananaOptions, b.more) }

// Settings: the games' language, and for each console its mode and a frame rate limit; each also for one game.
func (b bananaProgram) Settings() []config.Setting {
	out := make([]config.Setting, 0, 2*len(b.options()))
	for _, o := range b.options() {
		spec := o.spec()
		spec.Default = o.def
		if !o.perSystem || !b.consoleFiles {
			out = append(out, config.Setting{Spec: spec, Native: bananaSettingsFile + " " + o.name})
			continue
		}
		spec.Scopes = []config.Scope{config.ScopeSystem, config.ScopeGame}
		for _, system := range b.Systems() {
			out = append(out, config.Setting{Spec: spec, Systems: []systems.ID{system},
				Native: string(system) + ".env " + o.name})
		}
	}
	return out
}

// file returns the settings file of game (its identity), or with no game the one of system's games, or of
// every game when system is "" too.
func (b bananaProgram) file(userConfig, game string, system systems.ID) (string, error) {
	dir := filepath.Join(userConfig, b.folder)
	if game == "" && system != "" {
		return filepath.Join(dir, string(system)+".env"), nil
	}
	if game == "" {
		return filepath.Join(dir, bananaSettingsFile), nil
	}
	_, titleID, _ := systems.SplitIdentity(game)
	if len(titleID) != 16 {
		return "", fmt.Errorf("%s: %q is not a Switch title", b.name, game)
	}
	return filepath.Join(dir, strings.ToUpper(titleID)+".env"), nil
}

// bananaLine reads a settings line as the launcher does (AppRun loadenv): what follows a '#' is dropped, and the
// name and the value are trimmed. off is a line switched off with a leading '#', whose name is still told so it
// can be switched on where it is.
func bananaLine(line string) (name, value string, off, ok bool) {
	text := strings.TrimSpace(line)
	if rest, commented := strings.CutPrefix(text, "#"); commented {
		off, text = true, rest
	}
	text, _, _ = strings.Cut(text, "#")
	name, value, ok = strings.Cut(text, "=")
	name = strings.TrimSpace(name)
	if !ok || name == "" || strings.ContainsAny(name, " \t") {
		return "", "", false, false
	}
	return name, strings.TrimSpace(value), off, true
}

// bananaLines returns the file's lines; none for a file that is not there.
func bananaLines(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n"), nil
}

// bananaStored returns the value of each variable in the file at path: its first line, as the launcher takes it.
func bananaStored(path string) (map[string]string, error) {
	lines, err := bananaLines(path)
	if err != nil {
		return nil, err
	}
	stored := map[string]string{}
	for _, line := range lines {
		if name, value, off, ok := bananaLine(line); ok && !off {
			if _, seen := stored[name]; !seen {
				stored[name] = value
			}
		}
	}
	return stored, nil
}

// ReadSettings reads a game's file, or the one of every game with, over it, the one of at's system for what a
// system sets apart: a line of settings.env written by hand applies to a system that sets none.
func (b bananaProgram) ReadSettings(home Home, at Place) (map[string]string, error) {
	path, err := b.file(home.Config, at.Game, "")
	if err != nil {
		return nil, err
	}
	stored, err := bananaStored(path)
	if err != nil {
		return nil, err
	}
	system := map[string]string{}
	if b.consoleFiles && at.Game == "" && at.System != "" {
		path, _ := b.file(home.Config, "", at.System)
		if system, err = bananaStored(path); err != nil {
			return nil, err
		}
	}
	values := map[string]string{}
	for _, o := range b.options() {
		raw, ok := stored[o.name]
		if own, set := system[o.name]; set && o.perSystem {
			raw, ok = own, true
		}
		if mode, number := bananaModes[raw]; number && o.setting == config.ConsoleMode {
			raw = mode
		}
		if ok {
			readOption(values, o.setting, raw, o.values)
		}
	}
	return values, nil
}

// ApplySettings writes values into the settings file, or a game's, as the launcher's own options dialog does
// (launcher.py env_write), so both edit one file: a variable's first line, switched off or not, becomes its value,
// and any later line of it is switched off; one with no line is added. An empty value switches its lines off, so
// the launcher's default, or for a game the value of every game, applies. Other lines stay as they are. What a
// system sets apart goes to the system's own file; there an empty value is written as the default when settings.env
// has one, which would apply otherwise.
func (b bananaProgram) ApplySettings(home Home, at Place, values map[string]string) error {
	common, err := b.file(home.Config, "", "")
	if err != nil {
		return err
	}
	all, err := bananaStored(common)
	if err != nil {
		return err
	}
	shared, system := map[string]string{}, map[string]string{}
	for _, o := range b.options() {
		value, ok := values[o.setting]
		switch {
		case !ok:
		case b.consoleFiles && o.perSystem && at.Game == "" && at.System != "":
			if value == "" && all[o.name] != "" {
				value = o.def
			}
			system[o.name] = o.values[value]
		default:
			shared[o.name] = o.values[value]
		}
	}
	path, err := b.file(home.Config, at.Game, "")
	if err != nil {
		return err
	}
	if err := b.write(path, shared); err != nil {
		return err
	}
	path, _ = b.file(home.Config, "", at.System)
	return b.write(path, system)
}

// write gives each variable of values its value in the file at path, or with "" switches it off.
func (b bananaProgram) write(path string, values map[string]string) error {
	if len(values) == 0 {
		return nil
	}
	lines, err := bananaLines(path)
	if err != nil {
		return err
	}
	for _, o := range b.options() { // in their order, so what is added reads the same each time
		if value, ok := values[o.name]; ok {
			lines = bananaSet(lines, o.name, value)
		}
	}
	if len(lines) == 0 {
		return nil // nothing to switch off in a file that is not there
	}
	return writeAtomic(path, func(w io.Writer) error {
		_, err := io.WriteString(w, strings.Join(lines, "\n")+"\n")
		return err
	})
}

// bananaSet gives the variable name its value in lines, or with "" switches it off.
func bananaSet(lines []string, name, value string) []string {
	written := false
	for i, line := range lines {
		found, _, off, ok := bananaLine(line)
		if !ok || found != name {
			continue
		}
		switch {
		case value != "" && !written:
			lines[i], written = name+"="+value, true
		case !off:
			lines[i] = "#" + strings.TrimLeft(line, " \t")
		}
	}
	if value != "" && !written {
		lines = append(lines, name+"="+value)
	}
	return lines
}
