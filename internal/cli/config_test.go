package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/ini"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

func configValue(t *testing.T, r result) config.Value {
	t.Helper()
	if r.code != ExitOK {
		t.Fatalf("code %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr)
	}
	var v config.Value
	if err := json.Unmarshal(decode(t, r.stdout).Data, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestConfigSetGetUnset(t *testing.T) {
	dirs := testDirs(t)
	runIn(t, dirs, "config", "set", "--emulator", "eden", "updates.dir", "/sd/updates")
	v := configValue(t, runIn(t, dirs, "--json", "config", "get", "--emulator", "eden", "updates.dir"))
	if v.Value != "/sd/updates" {
		t.Errorf("eden: %+v", v)
	}
	v = configValue(t, runIn(t, dirs, "--json", "config", "unset", "--emulator", "eden", "updates.dir"))
	if v.Value != "" {
		t.Errorf("after unset: %+v", v)
	}
}

func TestConfigErrors(t *testing.T) {
	tests := map[string]struct {
		args []string
		code errs.Code
	}{
		"unknown key":      {[]string{"config", "get", "--emulator", "eden", "nope"}, errs.CodeNotFound},
		"unknown emulator": {[]string{"config", "get", "--emulator", "cemu", "language"}, errs.CodeNotFound},
		"no emulator":      {[]string{"config", "get", "language"}, errs.CodeUsage},
		"invalid value":    {[]string{"config", "set", "--emulator", "eden", "updates.dir", ""}, errs.CodeSettingInvalid},
		"missing value":    {[]string{"config", "set", "--emulator", "eden", "updates.dir"}, errs.CodeUsage},
	}
	for name, tt := range tests {
		r := armcade(t, append([]string{"--json"}, tt.args...)...)
		if d := decode(t, r.stdout); d.Error == nil || d.Error.Code != tt.code {
			t.Errorf("%s: got code %d, envelope %+v; want %s", name, r.code, d, tt.code)
		}
	}
}

func TestConfigSpecsText(t *testing.T) {
	if r := armcade(t, "config", "specs", "--emulator", "eden"); r.code != ExitOK || r.stdout == "" {
		t.Errorf("got code %d, stdout %q", r.code, r.stdout)
	}
}

func TestConfigUpdatesDirReachesEden(t *testing.T) {
	dirs := testDirs(t)
	installEden(t, dirs)
	eden := filepath.Join(dirs.UserConfig, "eden", "qt-config.ini")
	steps := []struct {
		args []string
		want string
	}{
		{[]string{"config", "set", "--emulator", "eden", "updates.dir", "/sd/updates"}, `Paths\external_content_dirs\1\path="/sd/updates"`},
		{[]string{"config", "unset", "--emulator", "eden", "updates.dir"}, `Paths\external_content_dirs\size=0`},
	}
	for _, s := range steps {
		if r := runIn(t, dirs, s.args...); r.code != ExitOK {
			t.Fatalf("%v: code %d, stderr %q", s.args, r.code, r.stderr)
		}
		if got, _ := os.ReadFile(eden); !strings.Contains(string(got), s.want) {
			t.Errorf("after %v: Eden's config\n%s\nlacks %s", s.args, got, s.want)
		}
	}
}

// installEden installs the test binary as Eden.
func installEden(t *testing.T, dirs paths.Dirs) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if r := runIn(t, dirs, "emulators", "install", "eden", "--from", self); r.code != ExitOK {
		t.Fatalf("install: %q", r.stderr)
	}
}

func TestConfigSharesEdensOwnConfig(t *testing.T) {
	dirs := testDirs(t)
	installEden(t, dirs)
	eden := filepath.Join(dirs.UserConfig, "eden", "qt-config.ini")
	chosenInEden := "[Renderer]\nresolution_setup\\default=false\nresolution_setup=7\n"
	write(t, eden, chosenInEden)

	runIn(t, dirs, "config", "set", "--emulator", "eden", "updates.dir", "/sd/updates")
	if got, _ := os.ReadFile(eden); !strings.Contains(string(got), chosenInEden) {
		t.Errorf("render scale chosen in Eden lost:\n%s", got)
	}
	if v := configValue(t, runIn(t, dirs, "--json", "config", "get", "--emulator", "eden", "render_scale")); v.Value != "3" {
		t.Errorf("config get shows %q, want what was chosen in Eden (3)", v.Value)
	}
	runIn(t, dirs, "config", "set", "--emulator", "eden", "render_scale", "2")
	runIn(t, dirs, "config", "unset", "--emulator", "eden", "render_scale")
	if got, _ := os.ReadFile(eden); strings.Contains(string(got), "resolution_setup") {
		t.Errorf("unset should give Eden its default back:\n%s", got)
	}
}

func TestConfigSpecsOfAnEmulator(t *testing.T) {
	dirs := testDirs(t)
	runIn(t, dirs, "config", "set", "--emulator", "eden", "language", "ja")
	var out specsOutput
	if err := json.Unmarshal(decode(t, runIn(t, dirs, "--json", "config", "specs", "--emulator", "eden").stdout).Data,
		&out); err != nil {
		t.Fatal(err)
	}
	eden := out.Settings
	i := slices.IndexFunc(eden, func(s specValue) bool { return s.Key == config.Language })
	if out.Emulator != "eden" || i < 0 || eden[i].Default != "en-US" || eden[i].Native == "" ||
		len(eden[i].Options) != len(config.Languages) || eden[i].Value != "ja" {
		t.Errorf("eden's language: %+v", eden)
	}
}

func TestConfigIsSharedByEveryBuildOfAnEmulator(t *testing.T) {
	dirs := testDirs(t)
	runIn(t, dirs, "config", "set", "--emulator", "eden-nightly-gcc", "language", "es-ES")
	if v := configValue(t, runIn(t, dirs, "--json", "config", "get", "--emulator", "eden", "language")); v.Value != "es-ES" {
		t.Errorf("eden reads %q, want what eden-nightly-gcc set: both are Eden", v.Value)
	}
}

func TestConfigOfAGame(t *testing.T) {
	dirs := testDirs(t)
	roms := gameDir(t)
	mk8 := filepath.Join(roms, "Mario Kart 8 Deluxe (Europe).nsp")
	runIn(t, dirs, "config", "set", "--emulator", "eden", "language", "es-ES")
	steps := []struct {
		args  []string
		value string
		from  config.Scope
	}{
		{[]string{"get", "language"}, "es-ES", config.ScopeEmulator},
		{[]string{"set", "language", "ja"}, "ja", config.ScopeGame},
		{[]string{"get", "language"}, "ja", config.ScopeGame},
		{[]string{"unset", "language"}, "es-ES", config.ScopeEmulator},
	}
	for _, s := range steps {
		args := append([]string{"--json", "config", s.args[0], "--emulator", "eden", "--game", mk8}, s.args[1:]...)
		if v := configValue(t, runIn(t, dirs, args...)); v.Value != s.value || v.From != s.from {
			t.Errorf("%v: got %+v, want %s from %s", s.args, v, s.value, s.from)
		}
	}
	if v := configValue(t, runIn(t, dirs, "--json", "config", "get", "--emulator", "eden", "language")); v.Value != "es-ES" {
		t.Errorf("the game's setting changed the emulator's: %+v", v)
	}
	game := filepath.Join(dirs.UserConfig, "eden", "custom", "0100152000022000.ini")
	if _, err := os.Stat(game); err != nil {
		t.Errorf("Eden's file for the game: %v", err)
	}
}

func TestConfigOfAGameErrors(t *testing.T) {
	roms := gameDir(t)
	mk8 := filepath.Join(roms, "Mario Kart 8 Deluxe (Europe).nsp")
	unnamed := filepath.Join(roms, "Homebrew.nsp")
	write(t, unnamed, string(systemstest.NSP("abc.nca")))
	tests := map[string]struct {
		args []string
		code errs.Code
	}{
		"no identity":       {[]string{"get", "--game", unnamed, "language"}, errs.CodeGameUnidentified},
		"not for a game":    {[]string{"set", "--game", mk8, "updates.dir", "/sd"}, errs.CodeSettingScope},
		"not a game":        {[]string{"get", "--game", filepath.Join(roms, "notes.txt"), "language"}, errs.CodeGameUnknown},
		"no such game file": {[]string{"get", "--game", filepath.Join(roms, "nope.nsp"), "language"}, errs.CodeGameMissing},
	}
	for name, tt := range tests {
		args := append([]string{"--json", "config", tt.args[0], "--emulator", "eden"}, tt.args[1:]...)
		if d := decode(t, armcade(t, args...).stdout); d.Error == nil || d.Error.Code != tt.code {
			t.Errorf("%s: got %+v, want %s", name, d, tt.code)
		}
	}
}

func TestConfigOfAGameCubeGame(t *testing.T) {
	dirs := testDirs(t)
	melee := filepath.Join(t.TempDir(), "Super Smash Bros. Melee (USA).rvz")
	write(t, melee, string(systemstest.RVZ("RVZ\x01", systemstest.Disc("GALE01", false))))
	v := configValue(t, runIn(t, dirs, "--json", "config", "set", "--emulator", "dolphin", "--game", melee,
		"render_scale", "2"))
	if v.Value != "2" || v.From != config.ScopeGame {
		t.Errorf("got %+v", v)
	}
	if _, err := os.Stat(filepath.Join(dirs.UserData, "dolphin-emu", "GameSettings", "GALE01.ini")); err != nil {
		t.Errorf("Dolphin's file for the game: %v", err)
	}
}

func TestConfigLanguagePerSystemInDolphin(t *testing.T) {
	dirs := testDirs(t)
	cfg := func(args ...string) result {
		t.Helper()
		return runIn(t, dirs, append([]string{"--json", "config"}, args...)...)
	}
	for system, language := range map[string]string{"gc": "es-ES", "wii": "ja"} {
		on := []string{"--emulator", "dolphin", "--system", system, "language"}
		cfg(append(append([]string{"set"}, on...), language)...)
		if v := configValue(t, cfg(append([]string{"get"}, on...)...)); v.Value != language || v.From != config.ScopeSystem {
			t.Errorf("%s: %+v, want its own %s", system, v, language)
		}
	}
	ini, _ := os.ReadFile(filepath.Join(dirs.UserConfig, "dolphin-emu", "Dolphin.ini"))
	if !strings.Contains(string(ini), "SelectedLanguage=3") {
		t.Errorf("GameCube's language in Dolphin.ini:\n%s", ini)
	}
	sys, err := os.ReadFile(filepath.Join(dirs.UserData, "dolphin-emu", "Wii", "shared2", "sys", "SYSCONF"))
	if err != nil || len(sys) != 0x4000 {
		t.Errorf("the Wii's SYSCONF: %d bytes, %v", len(sys), err)
	}

	// Each level has what Dolphin keeps there: the languages are its systems', the rest its own.
	for _, tt := range []struct {
		args []string
		code errs.Code
	}{
		{[]string{"get", "--emulator", "dolphin", "language"}, errs.CodeSettingScope},
		{[]string{"get", "--emulator", "dolphin", "--system", "wii", "render_scale"}, errs.CodeSettingScope},
		{[]string{"set", "--emulator", "dolphin", "--system", "gc", "language", "ja"}, errs.CodeSettingInvalid},
	} {
		if d := decode(t, cfg(tt.args...).stdout); d.Error == nil || d.Error.Code != tt.code {
			t.Errorf("%v: %+v, want %s", tt.args, d.Error, tt.code)
		}
	}
	keys := func(args ...string) []string {
		var specs specsOutput
		if err := jsonData(t, cfg(append([]string{"specs", "--emulator", "dolphin"}, args...)...), &specs); err != nil {
			t.Fatal(err)
		}
		out := make([]string, len(specs.Settings))
		for i, s := range specs.Settings {
			out[i] = s.Key
		}
		return out
	}
	if got := keys(); slices.Contains(got, "language") || !slices.Contains(got, "render_scale") {
		t.Errorf("Dolphin's: %v", got)
	}
	if got := keys("--system", "gc"); !slices.Equal(got, []string{"language"}) {
		t.Errorf("the GameCube's: %v", got)
	}
	if got := keys("--system", "wii"); !slices.Equal(got, []string{"wii_controller", "language"}) {
		t.Errorf("the Wii's: %v", got)
	}
}

// What RetroArch reads at three levels applies from the narrowest that sets it, which from tells.
func TestConfigLevelsOfRetroArch(t *testing.T) {
	dirs := shaderDirs(t)
	smw := filepath.Join(t.TempDir(), "Super Mario World (Europe).sfc")
	write(t, smw, string(make([]byte, 0x8000)))
	emulator := []string{"--emulator", "retroarch"}
	core := []string{"--emulator", "retroarch", "--core", "snes9x"}
	game := []string{"--emulator", "retroarch", "--game", smw}
	for _, setting := range []struct{ key, wide, middle, narrow string }{
		{"aspect_ratio", "4:3", "16:9", "stretch"},
		{"menu_language", "es-ES", "ja", "de-DE"},
		{"video_shader", "handheld/dot.slangp", "crt/zfast-crt.slangp", "off"},
	} {
		run := func(verb string, at []string, value ...string) config.Value {
			t.Helper()
			args := append(append([]string{"--json", "config", verb}, at...), setting.key)
			return configValue(t, runIn(t, dirs, append(args, value...)...))
		}
		run("set", emulator, setting.wide)
		check := func(want string, from config.Scope) {
			t.Helper()
			if v := run("get", game); v.Value != want || v.From != from {
				t.Errorf("the game's %s: %+v, want %s from %s", setting.key, v, want, from)
			}
		}
		check(setting.wide, config.ScopeEmulator)
		run("set", core, setting.middle)
		check(setting.middle, config.ScopeCore)
		run("set", game, setting.narrow)
		check(setting.narrow, config.ScopeGame)
		run("unset", core)
		check(setting.narrow, config.ScopeGame)
		run("unset", game)
		check(setting.wide, config.ScopeEmulator)
	}
	left, _ := filepath.Glob(filepath.Join(dirs.UserConfig, "retroarch", "config", "Snes9x", "*"))
	if len(left) != 0 {
		t.Errorf("files left with nothing set: %v", left)
	}
}

func TestConfigLanguageOfAGameCubeGame(t *testing.T) {
	dirs := testDirs(t)
	melee := filepath.Join(t.TempDir(), "Melee.iso")
	write(t, melee, string(systemstest.Disc("GALE01", false)))
	v := configValue(t, runIn(t, dirs, "--json", "config", "set", "--emulator", "dolphin", "--game", melee,
		"language", "de-DE"))
	if v.Value != "de-DE" || v.From != config.ScopeGame {
		t.Errorf("got %+v", v)
	}
	game, _ := os.ReadFile(filepath.Join(dirs.UserData, "dolphin-emu", "GameSettings", "GALE01.ini"))
	if !strings.Contains(string(game), "[Core]\nGameCubeLanguage=1") {
		t.Errorf("the game's file:\n%s", game)
	}
	r := runIn(t, dirs, "--json", "config", "get", "--emulator", "dolphin", "--system", "wii", "--game", melee, "language")
	if d := decode(t, r.stdout); d.Error == nil || d.Error.Code != errs.CodeUsage {
		t.Errorf("--system wii for a GameCube game: %+v", d)
	}
}

// RetroArch runs no system itself: its settings are held once, for all its cores.
func TestConfigOfRetroArch(t *testing.T) {
	dirs := testDirs(t)
	get := func(args ...string) config.Value {
		t.Helper()
		return configValue(t, runIn(t, dirs, append([]string{"--json", "config"}, args...)...))
	}
	if v := get("get", "--emulator", "retroarch", "controller"); v.Value != "" {
		t.Errorf("before: %+v", v)
	}
	if v := get("set", "--emulator", "retroarch", "controller", "steam"); v.Value != "steam" {
		t.Errorf("set: %+v", v)
	}
	var out specsOutput
	r := runIn(t, dirs, "--json", "config", "specs", "--emulator", "retroarch")
	if err := json.Unmarshal(decode(t, r.stdout).Data, &out); err != nil {
		t.Fatal(err)
	}
	if out.Settings[0].Key != config.Controller || out.Settings[0].Value != "steam" ||
		slices.ContainsFunc(out.Settings, func(s specValue) bool { return len(s.Cores) > 0 }) {
		t.Errorf("specs: %+v", out.Settings)
	}
	if v := get("unset", "--emulator", "retroarch", "controller"); v.Value != "" {
		t.Errorf("unset: %+v", v)
	}
	r = runIn(t, dirs, "--json", "config", "get", "--emulator", "retroarch", "--system", "snes", "controller")
	if d := decode(t, r.stdout); d.Error == nil {
		t.Errorf("a system of RetroArch's: %+v", d)
	}
}

// A game RetroArch runs through a core is RetroArch's: it has the settings RetroArch keeps per game, on the core it
// runs on, not "RetroArch does not run it" (emulator_unsupported).
func TestConfigOfARetroArchGame(t *testing.T) {
	dirs := testDirs(t)
	halo := filepath.Join(t.TempDir(), "Halo (USA).iso")
	write(t, halo, string(systemstest.XboxDisc(0x4D530004, "Halo")))
	var out specsOutput
	r := runIn(t, dirs, "--json", "config", "specs", "--emulator", "retroarch", "--game", halo)
	if err := json.Unmarshal(decode(t, r.stdout).Data, &out); err != nil {
		t.Fatalf("specs: %v: %s", err, r.stdout)
	}
	from := map[string]config.Scope{}
	for _, s := range out.Settings {
		from[s.Key] = s.From
	}
	if from["screen_format"] != config.ScopeCore || from[config.VideoShader] != config.ScopeEmulator {
		t.Errorf("specs: %v, want its core's and RetroArch's", from)
	}
	r = runIn(t, dirs, "--json", "config", "get", "--emulator", "retroarch", "--game", halo, "controller")
	if d := decode(t, r.stdout); d.Error == nil || d.Error.Code != errs.CodeSettingScope {
		t.Errorf("controller for the game: %+v, want %s", d.Error, errs.CodeSettingScope)
	}
	// A game of a system no core runs is still none of RetroArch's.
	mk8 := filepath.Join(t.TempDir(), "Mario Kart 8 Deluxe.nsp")
	write(t, mk8, string(systemstest.SwitchGame("0100152000022000")))
	r = runIn(t, dirs, "--json", "config", "specs", "--emulator", "retroarch", "--game", mk8)
	if d := decode(t, r.stdout); d.Error == nil || d.Error.Code != errs.CodeEmulatorUnsupported {
		t.Errorf("a Switch game: %+v, want %s", d.Error, errs.CodeEmulatorUnsupported)
	}
}

// A core is a third dimension of where a setting is, after the emulator and the system: a frontend's core has
// settings of its own, which only it takes.
func TestConfigOfARetroArchCore(t *testing.T) {
	dirs := testDirs(t)
	core := []string{"--emulator", "retroarch", "--core", "swanstation"}
	run := func(args ...string) result {
		t.Helper()
		return runIn(t, dirs, append(append([]string{"--json", "config"}, args...), core...)...)
	}
	if v := configValue(t, run("set", "widescreen", "on")); v.Value != "on" {
		t.Errorf("set: %+v", v)
	}
	var out specsOutput
	if err := json.Unmarshal(decode(t, run("specs").stdout).Data, &out); err != nil {
		t.Fatal(err)
	}
	if out.Core != "swanstation" || out.Settings[1].Key != config.Widescreen ||
		out.Settings[1].Value != "on" {
		t.Errorf("specs: %+v", out)
	}
	if v := configValue(t, runIn(t, dirs, "--json", "config", "get", "--emulator", "retroarch", "--core", "swanstation",
		"--system", "psx", "widescreen")); v.Value != "on" {
		t.Errorf("on the core's system: %+v", v)
	}
	for _, tt := range []struct {
		args []string
		code errs.Code
	}{
		{[]string{"get", "controller"}, errs.CodeSettingScope},             // RetroArch's own
		{[]string{"get", "color_correction"}, errs.CodeSettingUnsupported}, // other cores'
		{[]string{"get", "--system", "snes", "widescreen"}, errs.CodeEmulatorUnsupported},
	} {
		if d := decode(t, run(tt.args...).stdout); d.Error == nil || d.Error.Code != tt.code {
			t.Errorf("%v: got %+v, want %s", tt.args, d.Error, tt.code)
		}
	}
	r := runIn(t, dirs, "--json", "config", "specs", "--emulator", "eden", "--core", "swanstation")
	if d := decode(t, r.stdout); d.Error == nil || d.Error.Code != errs.CodeUsage {
		t.Errorf("a core of an emulator that loads none: %+v", d.Error)
	}
}

// shaderDirs is armcade's folders with two slang presets installed and the .info of Snes9x.
func shaderDirs(t *testing.T) paths.Dirs {
	t.Helper()
	dirs := testDirs(t)
	data := filepath.Join(dirs.UserData, "retroarch")
	write(t, filepath.Join(data, "info", "snes9x_libretro.info"), "corename = \"Snes9x\"\n")
	write(t, filepath.Join(data, "shaders", "crt", "zfast-crt.slangp"), "shaders = \"1\"\n")
	write(t, filepath.Join(data, "shaders", "handheld", "dot.slangp"), "shaders = \"1\"\n")
	return dirs
}

// The shader is a setting of any core, and of a game over its core's: a game takes it by its file, so one without
// identity (a SNES cartridge) has it too.
func TestConfigVideoShaderOfACoreAndAGame(t *testing.T) {
	dirs := shaderDirs(t)
	smw := filepath.Join(t.TempDir(), "Super Mario World (Europe).sfc")
	write(t, smw, string(make([]byte, 0x8000)))
	core := []string{"--emulator", "retroarch", "--core", "snes9x"}
	game := []string{"--emulator", "retroarch", "--game", smw}
	run := func(args ...string) config.Value {
		t.Helper()
		return configValue(t, runIn(t, dirs, append([]string{"--json", "config"}, args...)...))
	}
	if v := run(append(core, "get", "video_shader")...); v.Value != "" || v.Stored != "" {
		t.Errorf("before: %+v", v)
	}
	if v := run(append(core, "set", "video_shader", "crt/zfast-crt.slangp")...); v.Value != "crt/zfast-crt.slangp" {
		t.Errorf("the core's: %+v", v)
	}
	if v := run(append(game, "get", "video_shader")...); v.Value != "crt/zfast-crt.slangp" || v.From != config.ScopeCore {
		t.Errorf("the game takes its core's: %+v", v)
	}
	if v := run(append(game, "set", "video_shader", "off")...); v.Value != "off" || v.From != config.ScopeGame {
		t.Errorf("the game's own: %+v", v)
	}
	preset := filepath.Join(dirs.UserConfig, "retroarch", "config", "Snes9x", "Super Mario World (Europe).slangp")
	if data, err := os.ReadFile(preset); err != nil || !strings.Contains(string(data), "stock.slang") {
		t.Errorf("%s: %q, %v", preset, data, err)
	}
	if v := run(append(core, "get", "video_shader")...); v.Value != "crt/zfast-crt.slangp" {
		t.Errorf("the core's, after the game's: %+v", v)
	}
	// What RetroArch's menu saved for the game is not armcade's value: it is told by its file.
	write(t, preset, "shaders = \"2\"\n")
	var out specsOutput
	r := runIn(t, dirs, append([]string{"--json", "config", "specs"}, game...)...)
	if err := json.Unmarshal(decode(t, r.stdout).Data, &out); err != nil {
		t.Fatalf("specs: %v: %s", err, r.stdout)
	}
	if out.Settings[0].Key != config.VideoShader || out.Settings[0].Value != "" ||
		out.Settings[0].Stored != filepath.Base(preset) || out.Settings[0].From != config.ScopeGame {
		t.Errorf("specs of the game: %+v", out.Settings)
	}
	if v := run(append(game, "unset", "video_shader")...); v.Value != "crt/zfast-crt.slangp" || v.From != config.ScopeCore {
		t.Errorf("after unset, its core's again: %+v", v)
	}
	// The game's core is the one it runs on: naming it changes nothing, another is refused.
	if v := run(append(game, "--core", "snes9x", "get", "video_shader")...); v.Value != "crt/zfast-crt.slangp" {
		t.Errorf("with its own core named: %+v", v)
	}
	for name, tt := range map[string]struct {
		args []string
		code errs.Code
	}{
		"another core than the game's": {append(game, "--core", "bsnes", "get", "video_shader"), errs.CodeUsage},
		"a preset not installed":       {append(core, "set", "video_shader", "crt/gone.slangp"), errs.CodeSettingInvalid},
		"a path out of the presets":    {append(core, "set", "video_shader", "../info/snes9x_libretro.info"), errs.CodeSettingInvalid},
		"a core without .info":         {[]string{"--emulator", "retroarch", "--core", "bsnes", "set", "video_shader", "off"}, errs.CodeCoreMissing},
	} {
		r := runIn(t, dirs, append([]string{"--json", "config"}, tt.args...)...)
		d := decode(t, r.stdout)
		if d.Error == nil || d.Error.Code != tt.code {
			t.Errorf("%s: %+v, want %s", name, d.Error, tt.code)
		} else if _, has := d.Error.Params["options"]; has {
			t.Errorf("%s: a preset's options are not the error's: %+v", name, d.Error.Params)
		}
	}
}

func TestConfigOptions(t *testing.T) {
	dirs := shaderDirs(t)
	var out optionsOutput
	r := runIn(t, dirs, "--json", "config", "options", "video_shader", "--emulator", "retroarch", "--core", "snes9x")
	if err := json.Unmarshal(decode(t, r.stdout).Data, &out); err != nil {
		t.Fatalf("%v: %s", err, r.stdout)
	}
	want := []emulators.Preset{{Value: "crt/zfast-crt.slangp", Recommended: true}, {Value: "handheld/dot.slangp"}}
	if out.Emulator != "retroarch" || out.Key != config.VideoShader || !slices.Equal(out.Options, want) {
		t.Errorf("options: %+v, want %+v", out, want)
	}
	// Which are recommended depends on the core's systems: none for a core of 3D games, nor without a core.
	for _, args := range [][]string{{"--core", "swanstation"}, nil} {
		r := runIn(t, dirs, append([]string{"--json", "config", "options", "video_shader", "--emulator", "retroarch"}, args...)...)
		if strings.Contains(r.stdout, "recommended") || !strings.Contains(r.stdout, "crt/zfast-crt.slangp") {
			t.Errorf("options %v: %s", args, r.stdout)
		}
	}
	// Before RetroArch's resources are installed: none, as a list.
	if r := armcade(t, "--json", "config", "options", "video_shader", "--emulator", "retroarch"); !strings.Contains(
		r.stdout, `"options":[]`) {
		t.Errorf("without shaders: %s", r.stdout)
	}
	if r := runIn(t, dirs, "config", "options", "video_shader", "--emulator", "retroarch"); !strings.Contains(
		r.stdout, "crt/zfast-crt.slangp") {
		t.Errorf("as text: %q", r.stdout)
	}
	for name, tt := range map[string]struct {
		args []string
		code errs.Code
	}{
		"an enum":             {[]string{"render_scale", "--emulator", "eden"}, errs.CodeSettingUnsupported},
		"an emulator without": {[]string{"video_shader", "--emulator", "eden"}, errs.CodeSettingUnsupported},
		"an unknown key":      {[]string{"nope", "--emulator", "retroarch"}, errs.CodeNotFound},
		"an unknown emulator": {[]string{"video_shader", "--emulator", "cemu"}, errs.CodeNotFound},
		"no emulator":         {[]string{"video_shader"}, errs.CodeUsage},
	} {
		r := runIn(t, dirs, append([]string{"--json", "config", "options"}, tt.args...)...)
		if d := decode(t, r.stdout); d.Error == nil || d.Error.Code != tt.code {
			t.Errorf("%s: %+v, want %s", name, d.Error, tt.code)
		}
	}
}

// Each installation of an emulator keeps its own config: --emulator with a build's ID is that build's, with the
// emulator's name its active build's.
func TestConfigGoesToTheBuildNamed(t *testing.T) {
	env := testEnv(testDirs(t))
	flatpak := withFlatpak(t, env, "dolphin-flatpak", "dolphin", "org.DolphinEmu.dolphin-emu")
	base := env.home()
	scale := func(home emulators.Home) string {
		t.Helper()
		data, _ := os.ReadFile(filepath.Join(home.Config, "dolphin-emu", "GFX.ini"))
		v, _ := ini.Parse(data).Get("Settings", "InternalResolution")
		return v
	}
	set := func(emulator, value string) {
		t.Helper()
		if r := runEnv(t, env, nil, "config", "set", "--emulator", emulator, "render_scale", value); r.code != ExitOK {
			t.Fatalf("set --emulator %s: code %d, stderr %q", emulator, r.code, r.stderr)
		}
	}
	set("dolphin", "2") // only the Flatpak is installed: it is Dolphin's active build
	if scale(flatpak) != "2" || scale(base) != "" {
		t.Errorf("--emulator dolphin with the Flatpak alone: Flatpak %q, armcade %q", scale(flatpak), scale(base))
	}
	self, err := os.Executable() // an ELF for this machine's architecture
	if err != nil {
		t.Fatal(err)
	}
	if r := runEnv(t, env, nil, "emulators", "install", "dolphin", "--from", self, "--version", "2512"); r.code != ExitOK {
		t.Fatalf("install: code %d, stderr %q", r.code, r.stderr)
	}
	set("dolphin-flatpak", "3")
	set("dolphin", "4") // armcade's build is the active one now
	if scale(flatpak) != "3" || scale(base) != "4" {
		t.Errorf("Flatpak %q, want 3; armcade %q, want 4", scale(flatpak), scale(base))
	}
}
