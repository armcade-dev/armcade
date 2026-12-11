package emulators

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/toml"
)

func melondsFile(home Home) string { return filepath.Join(home.Config, "melonDS", "melonDS.toml") }

func TestMelonDSStartsTheGameFullscreen(t *testing.T) {
	cmd := MelonDS{}.Command(LaunchRequest{Executable: "/e/melonDS", Game: "/g/Mario Kart DS.zip"})
	if want := []string{"/e/melonDS", "-f", "/g/Mario Kart DS.zip"}; !slices.Equal(cmd.Args, want) || len(cmd.Env) != 0 {
		t.Errorf("command %+v", cmd)
	}
}

// melondsSaveLines are the [Instance0] lines Prepare writes for home.
func melondsSaveLines(home Home) string {
	return "SaveFilePath = " + toml.Quote(filepath.Join(home.Data, "melonDS", "saves")) + "\n" +
		"SavestatePath = " + toml.Quote(filepath.Join(home.Data, "melonDS", "savestates")) + "\n"
}

func TestMelonDSPrepareCreatesAndPinsItsConfig(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	if err := (MelonDS{}).Prepare(home); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(melondsFile(home))
	want := "PauseLostFocus = false\n[Screen]\nUseGL = true\n\n[Instance0]\n" + melondsSaveLines(home)
	if string(data) != want {
		t.Errorf("config %q, want %q", data, want)
	}
	for _, dir := range []string{"saves", "savestates"} {
		if info, err := os.Stat(filepath.Join(home.Data, "melonDS", dir)); err != nil || !info.IsDir() {
			t.Errorf("%s folder: %v", dir, err)
		}
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(melondsFile(home), old, old); err != nil {
		t.Fatal(err)
	}
	if err := (MelonDS{}).Prepare(home); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(melondsFile(home)); !info.ModTime().Equal(old) {
		t.Errorf("second Prepare rewrote the file: %v", info.ModTime())
	}
}

func TestMelonDSPrepareKeepsWhatMelonDSWrote(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	before := "[Screen]\nUseGL = false\nVSync = false\n\n[3D]\nRenderer = 0\n\n[Instance0]\nJoystickID = 3\n\n" +
		"[Instance0.Joystick]\nHK_Lid = -1\n\n[Instance0.DLDI]\nRecentROM = []\n"
	writeFile(t, melondsFile(home), before)
	if err := (MelonDS{}).Prepare(home); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(melondsFile(home))
	want := "PauseLostFocus = false\n" + strings.NewReplacer(
		"UseGL = false", "UseGL = true", "JoystickID = 3\n", "JoystickID = 3\n"+melondsSaveLines(home)).Replace(before)
	if string(data) != want {
		t.Errorf("config %q, want %q", data, want)
	}
}

func TestMelonDSPrepareKeepsSaveFoldersSetElsewhere(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	before := "[Instance0]\nSaveFilePath = \"/home/u/Emulation/saves/melonds\"\nSavestatePath = \"\"\n"
	writeFile(t, melondsFile(home), before)
	if err := (MelonDS{}).Prepare(home); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(melondsFile(home))
	states := "SavestatePath = " + toml.Quote(filepath.Join(home.Data, "melonDS", "savestates"))
	if !strings.Contains(string(data), "SaveFilePath = \"/home/u/Emulation/saves/melonds\"\n") ||
		!strings.Contains(string(data), states+"\n") {
		t.Errorf("config %q: want the user's saves folder kept and the empty savestates one set", data)
	}
	if _, err := os.Stat(filepath.Join(home.Data, "melonDS", "saves")); err == nil {
		t.Error("created armcade's saves folder, which melonDS does not use")
	}
}

func TestMelonDSSettings(t *testing.T) {
	cases := []struct{ key, option, line string }{
		{config.Controller, "steam", "JoystickID = 0"},
		{config.Language, "de-DE", "Language = 3"},
		{config.RenderScale, "4", "ScaleFactor = 4"},
		{"renderer", "compute", "Renderer = 2"},
		{"screen_layout", "hybrid", "ScreenLayout = 3"},
	}
	for _, c := range cases {
		t.Run(c.key, func(t *testing.T) {
			home := Home{Config: t.TempDir()}
			if err := (MelonDS{}).ApplySettings(home, Place{}, map[string]string{c.key: c.option}); err != nil {
				t.Fatal(err)
			}
			data, _ := os.ReadFile(melondsFile(home))
			if !strings.Contains(string(data), c.line+"\n") {
				t.Errorf("config lacks %q:\n%s", c.line, data)
			}
			got, err := (MelonDS{}).ReadSettings(home, Place{})
			if err != nil || got[c.key] != c.option {
				t.Errorf("read %v, %v; want %s", got, err, c.option)
			}
			if err := (MelonDS{}).ApplySettings(home, Place{}, map[string]string{c.key: ""}); err != nil {
				t.Fatal(err)
			}
			data, _ = os.ReadFile(melondsFile(home))
			if strings.Contains(string(data), c.line) {
				t.Errorf("unset left %q:\n%s", c.line, data)
			}
			if got, _ := (MelonDS{}).ReadSettings(home, Place{}); got[c.key] != "" {
				t.Errorf("unset reads %v", got)
			}
		})
	}
}

func TestMelonDSControllerUnsetKeepsUserHotkeys(t *testing.T) {
	home := Home{Config: t.TempDir()}
	if err := (MelonDS{}).ApplySettings(home, Place{}, map[string]string{config.Controller: "steam"}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(melondsFile(home))
	for _, want := range []string{"[Instance0.Joystick]", "A = 1", "B = 0", "Up = 257", "Left = 264", "Start = 7"} {
		if !strings.Contains(string(data), want+"\n") {
			t.Errorf("config lacks %q:\n%s", want, data)
		}
	}
	f := string(data) + "HK_Pause = 9\n"
	writeFile(t, melondsFile(home), f)
	if err := (MelonDS{}).ApplySettings(home, Place{}, map[string]string{config.Controller: ""}); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(melondsFile(home))
	if !strings.Contains(string(data), "HK_Pause = 9\n") || strings.Contains(string(data), "A = 1") ||
		strings.Contains(string(data), "JoystickID") {
		t.Errorf("after unset:\n%s", data)
	}
}

func TestMelonDSHasNoGameSettings(t *testing.T) {
	home := Home{Config: t.TempDir()}
	at := Place{Game: "nds:AMCP"}
	if _, err := (MelonDS{}).ReadSettings(home, at); err == nil {
		t.Error("ReadSettings for a game succeeded")
	}
	if err := (MelonDS{}).ApplySettings(home, at, map[string]string{config.RenderScale: "2"}); err == nil {
		t.Error("ApplySettings for a game succeeded")
	}
	for _, s := range (MelonDS{}).Settings() {
		if !slices.Equal(s.Scopes, []config.Scope{config.ScopeEmulator}) {
			t.Errorf("%s scopes %v", s.Key, s.Scopes)
		}
	}
}

// TestMelonDSEditsARealConfig edits a config melonDS wrote (on the Retroid Pocket Duo, its pad already Steam's):
// Prepare and every setting change only their own lines, and unsetting the pad removes only what armcade wrote.
func TestMelonDSEditsARealConfig(t *testing.T) {
	shipped, err := os.ReadFile(filepath.Join("testdata", "melonDS.toml"))
	if err != nil {
		t.Fatal(err)
	}
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	writeFile(t, melondsFile(home), string(shipped))
	if err := (MelonDS{}).Prepare(home); err != nil {
		t.Fatal(err)
	}
	values := map[string]string{config.Controller: "steam", config.Language: "es-ES", config.RenderScale: "2",
		"renderer": "opengl", "screen_layout": "hybrid"}
	if err := (MelonDS{}).ApplySettings(home, Place{}, values); err != nil {
		t.Fatal(err)
	}
	saves := strings.Split(strings.TrimSuffix(melondsSaveLines(home), "\n"), "\n")
	want := strings.NewReplacer(
		"UseGL = false\n", "UseGL = true\n",
		`SaveFilePath = ""`, saves[0],
		`SavestatePath = ""`, saves[1],
		"Language = 1\n", "Language = 5\n",
		"ScaleFactor = 5\n", "ScaleFactor = 2\n",
		"Renderer = 2\n", "Renderer = 1\n",
		"ScreenLayout = 2\n", "ScreenLayout = 3\n",
	).Replace(string(shipped))
	data, _ := os.ReadFile(melondsFile(home))
	if string(data) != want {
		t.Fatalf("after settings:\n%s", lineDiff(want, string(data)))
	}

	if err := (MelonDS{}).ApplySettings(home, Place{}, map[string]string{config.Controller: ""}); err != nil {
		t.Fatal(err)
	}
	var unset []string
	table := ""
	for _, l := range strings.SplitAfter(want, "\n") {
		if strings.HasPrefix(l, "[") {
			table = strings.TrimSpace(l)
		}
		key, _, _ := strings.Cut(l, " = ")
		_, pad := melondsPadButtons[key]
		if table == "[Instance0]" && key == "JoystickID" || table == "[Instance0.Joystick]" && pad {
			continue
		}
		unset = append(unset, l)
	}
	data, _ = os.ReadFile(melondsFile(home))
	if want := strings.Join(unset, ""); string(data) != want {
		t.Fatalf("after unsetting the pad:\n%s", lineDiff(want, string(data)))
	}
}

// lineDiff lists the lines where got and want differ, for a readable failure.
func lineDiff(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	var out []string
	for i := range max(len(w), len(g)) {
		var wl, gl string
		if i < len(w) {
			wl = w[i]
		}
		if i < len(g) {
			gl = g[i]
		}
		if wl != gl {
			out = append(out, fmt.Sprintf("line %d: want %q, got %q", i+1, wl, gl))
		}
	}
	return strings.Join(out, "\n")
}
