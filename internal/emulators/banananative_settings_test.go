package emulators

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/systems"
)

const bananaWorld = "switch2:0400C3F00006E000"

func TestBananaNativeSettingsEditTheLaunchersFileInPlace(t *testing.T) {
	home := Home{Config: t.TempDir()}
	own := filepath.Join(home.Config, "banananative", "settings.env")
	// as the launcher writes it: every option switched off, explained below its line
	writeFile(t, own, "# How to use: each setting is one line NAME=VALUE.\n#DM_OPMODE=handheld\n"+
		"#   handheld = the console in hand, docked = on a TV\n#NX_FPS_CAP=30\nNX_OVERLAY=1   # mine\n")
	if got, _ := (BananaNative{}).ReadSettings(home, Place{}); len(got) != 0 {
		t.Errorf("a file with every option off read as %v, want unset", got)
	}
	if err := (BananaNative{}).ApplySettings(home, Place{}, map[string]string{config.ConsoleMode: "docked",
		config.Language: "es-ES", "fps_limit": "auto"}); err != nil {
		t.Fatal(err)
	}
	want := "# How to use: each setting is one line NAME=VALUE.\nDM_OPMODE=docked\n" +
		"#   handheld = the console in hand, docked = on a TV\nNX_FPS_CAP=0\nNX_OVERLAY=1   # mine\nDM_LANG=es\n"
	if data, _ := os.ReadFile(own); string(data) != want {
		t.Errorf("settings.env:\n%s\nwant\n%s", data, want)
	}
	got, _ := (BananaNative{}).ReadSettings(home, Place{})
	if want := map[string]string{config.ConsoleMode: "docked", config.Language: "es-ES", "fps_limit": "auto"}; !reflect.DeepEqual(got, want) {
		t.Errorf("read back %v, want %v", got, want)
	}

	if err := (BananaNative{}).ApplySettings(home, Place{}, map[string]string{config.ConsoleMode: ""}); err != nil {
		t.Fatal(err)
	}
	want = "# How to use: each setting is one line NAME=VALUE.\n#DM_OPMODE=docked\n" +
		"#   handheld = the console in hand, docked = on a TV\nNX_FPS_CAP=0\nNX_OVERLAY=1   # mine\nDM_LANG=es\n"
	if data, _ := os.ReadFile(own); string(data) != want {
		t.Errorf("settings.env after a reset:\n%s\nwant\n%s", data, want)
	}
}

func TestBananaNativeKeepsAGamesSettingsInItsOwnFile(t *testing.T) {
	home := Home{Config: t.TempDir()}
	dir := filepath.Join(home.Config, "banananative")
	if err := (BananaNative{}).ApplySettings(home, Place{Game: bananaWorld}, map[string]string{"fps_limit": ""}); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("a reset of nothing wrote %v", entries)
	}
	writeFile(t, filepath.Join(dir, "0400C3F00006E000.env"), "DM_VK_PSO_ASYNC=2\n")
	if err := (BananaNative{}).ApplySettings(home, Place{Game: bananaWorld}, map[string]string{"fps_limit": "30"}); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "0400C3F00006E000.env")); string(data) != "DM_VK_PSO_ASYNC=2\nNX_FPS_CAP=30\n" {
		t.Errorf("the game's file:\n%s", data)
	}
	game, _ := (BananaNative{}).ReadSettings(home, Place{Game: bananaWorld})
	emulator, _ := (BananaNative{}).ReadSettings(home, Place{})
	if !reflect.DeepEqual(game, map[string]string{"fps_limit": "30"}) || len(emulator) != 0 {
		t.Errorf("read the game's %v and every game's %v", game, emulator)
	}
	if _, err := (BananaNative{}).ReadSettings(home, Place{Game: "switch2:"}); err == nil {
		t.Error("a game without a title ID has a settings file")
	}
}

// The launcher takes a variable's first line, and the host a mode by its name or its number.
func TestBananaNativeReadsWhatTheLauncherWouldTake(t *testing.T) {
	home := Home{Config: t.TempDir()}
	own := filepath.Join(home.Config, "banananative", "settings.env")
	writeFile(t, own, " NX_FPS_CAP = 45  # smooth\nNX_FPS_CAP=60\nDM_OPMODE=docked\nDM_LANG=tlh\n")
	got, _ := (BananaNative{}).ReadSettings(home, Place{})
	want := map[string]string{"fps_limit": "45", config.ConsoleMode: "docked",
		config.StoredKey(config.Language): "tlh"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("read %v, want %v", got, want)
	}
	if err := (BananaNative{}).ApplySettings(home, Place{}, map[string]string{"fps_limit": "30"}); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(own); string(data) != "NX_FPS_CAP=30\n#NX_FPS_CAP=60\nDM_OPMODE=docked\nDM_LANG=tlh\n" {
		t.Errorf("settings.env:\n%s", data)
	}
}

func TestBananaNativeReadsAConsoleModeByItsNumber(t *testing.T) {
	home := Home{Config: t.TempDir()}
	for stored, want := range map[string]string{"0": "handheld", "1": "docked"} {
		writeFile(t, filepath.Join(home.Config, "banananative", "settings.env"), "DM_OPMODE="+stored+"\n")
		if got, _ := (BananaNative{}).ReadSettings(home, Place{}); got[config.ConsoleMode] != want {
			t.Errorf("DM_OPMODE=%s read as %v, want %s", stored, got, want)
		}
	}
}

func TestBananaNativeDeclaresItsSettings(t *testing.T) {
	settings := (BananaNative{}).Settings()
	got := make([]string, 0, len(settings))
	for _, s := range settings {
		system := ""
		if len(s.Systems) > 0 {
			system = string(s.Systems[0])
		}
		got = append(got, s.Key+" "+system+" "+s.Default)
		for _, o := range bananaOptions {
			for _, option := range s.Options {
				if _, ok := o.values[option]; o.setting == s.Key && !ok {
					t.Errorf("%s offers %s, which it has no value for", s.Key, option)
				}
			}
		}
	}
	want := []string{"language  en-US", "console_mode switch handheld", "console_mode switch2 handheld",
		"fps_limit switch auto", "fps_limit switch2 auto"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("settings, systems and defaults %q, want %q", got, want)
	}
}

// The launcher reads a console's file between every game's and the game's own.
func TestBananaNativeSetsEachConsoleApart(t *testing.T) {
	home := Home{Config: t.TempDir(), User: t.TempDir()}
	dir := filepath.Join(home.Config, "banananative")
	const wonder = "switch:010015100B514000"
	sw, sw2 := Place{System: systems.SwitchID}, Place{System: systems.Switch2ID}
	writeFile(t, filepath.Join(dir, "settings.env"), "NX_FPS_CAP=60\n") // by hand: every game's
	if err := (BananaNative{}).ApplySettings(home, sw, map[string]string{config.ConsoleMode: "docked",
		config.Language: "es-ES"}); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{"settings.env": "NX_FPS_CAP=60\nDM_LANG=es\n", "switch.env": "DM_OPMODE=docked\n",
		"switch2.env": ""}
	for name, want := range files {
		if data, _ := os.ReadFile(filepath.Join(dir, name)); string(data) != want {
			t.Errorf("%s:\n%s\nwant\n%s", name, data, want)
		}
	}
	one, _ := (BananaNative{}).ReadSettings(home, sw)
	two, _ := (BananaNative{}).ReadSettings(home, sw2)
	wantOne := map[string]string{config.ConsoleMode: "docked", config.Language: "es-ES", "fps_limit": "60"}
	wantTwo := map[string]string{config.Language: "es-ES", "fps_limit": "60"}
	if !reflect.DeepEqual(one, wantOne) || !reflect.DeepEqual(two, wantTwo) {
		t.Errorf("read the Switch's %v and the Switch 2's %v", one, two)
	}

	// the launcher puts its environment over all its files: a setting handed over would hide the game's own
	env := (BananaNative{}).Command(LaunchRequest{Executable: "/b/AppRun", Home: home, Identity: wonder}).Env
	if want := []string{"APPDIR=/b", "APPIMAGE=/b/AppRun"}; !reflect.DeepEqual(env, want) {
		t.Errorf("a Switch game starts with %v, want %v", env, want)
	}
	if err := (BananaNative{}).ApplySettings(home, Place{Game: wonder, System: systems.SwitchID},
		map[string]string{config.ConsoleMode: "handheld"}); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "010015100B514000.env")); string(data) != "DM_OPMODE=handheld\n" {
		t.Errorf("the game's file:\n%s", data)
	}
	if err := (BananaNative{}).ApplySettings(home, sw, map[string]string{config.ConsoleMode: ""}); err != nil {
		t.Fatal(err)
	}
	if one, _ := (BananaNative{}).ReadSettings(home, sw); one[config.ConsoleMode] != "" {
		t.Errorf("a reset left the Switch's mode at %q", one[config.ConsoleMode])
	}
}

// Every game's file applies to a console that sets nothing: its default then has to be written to apply.
func TestBananaNativeResetsAConsoleOverWhatEveryGameHas(t *testing.T) {
	home := Home{Config: t.TempDir()}
	dir := filepath.Join(home.Config, "banananative")
	writeFile(t, filepath.Join(dir, "settings.env"), "DM_OPMODE=docked\n")
	at := Place{System: systems.SwitchID}
	if err := (BananaNative{}).ApplySettings(home, at, map[string]string{config.ConsoleMode: "", "fps_limit": ""}); err != nil {
		t.Fatal(err)
	}
	if got, _ := (BananaNative{}).ReadSettings(home, at); got[config.ConsoleMode] != "handheld" {
		t.Errorf("a reset left the Switch's mode at %q, want the default", got[config.ConsoleMode])
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "switch.env")); string(data) != "DM_OPMODE=handheld\n" {
		t.Errorf("switch.env:\n%s", data) // nothing every game has a limit for: no line
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "settings.env")); string(data) != "DM_OPMODE=docked\n" {
		t.Errorf("every game's file changed:\n%s", data)
	}
}
