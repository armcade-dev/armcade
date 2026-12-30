package settings

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
)

// vsyncOf says, for each emulator with a VSync, the lines its config holds for on and off, and its own default.
var vsyncOf = map[string]struct{ on, off, def string }{
	"eden":        {"use_vsync\\default=false\nuse_vsync=2\n", "use_vsync\\default=false\nuse_vsync=0\n", "on"},
	"azahar":      {"use_vsync\\default=false\nuse_vsync=true\n", "use_vsync\\default=false\nuse_vsync=false\n", "on"},
	"dolphin":     {"[Hardware]\nVSync=True\n", "[Hardware]\nVSync=False\n", "off"},
	"duckstation": {"[Display]\nVSync=true\n", "[Display]\nVSync=false\n", "off"},
	"pcsx2":       {"VsyncEnable=true\n", "VsyncEnable=false\n", "off"},
	"armsx2":      {"VsyncEnable=true\n", "VsyncEnable=false\n", "off"},
	"ppsspp":      {"[Graphics]\nVerticalSync=True\n", "[Graphics]\nVerticalSync=False\n", "on"},
	"melonds":     {"[Screen]\nVSync = true\n", "[Screen]\nVSync = false\n", "off"},
	"rpcs3":       {"VSync Mode: Full\n", "VSync Mode: Disabled\n", "off"},
	"retroarch":   {"video_vsync = \"true\"\n", "video_vsync = \"false\"\n", "on"},
}

// written returns the text of every file under home.
func written(t *testing.T, home emulators.Home) string {
	t.Helper()
	var all strings.Builder
	for _, root := range []string{home.Config, home.Data} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := os.ReadFile(path)
			all.Write(data)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return all.String()
}

func newHome(t *testing.T) emulators.Home {
	t.Helper()
	return emulators.Home{Config: t.TempDir(), Data: t.TempDir()}
}

func TestVSyncIsEachEmulatorsOwnKey(t *testing.T) {
	for id, want := range vsyncOf {
		t.Run(id, func(t *testing.T) {
			home, target := newHome(t), config.EmulatorTarget(id)
			for value, lines := range map[string]string{"on": want.on, "off": want.off} {
				if v, err := Set(home, target, config.VSync, value); err != nil || v.Value != value {
					t.Fatalf("set %s: %+v, %v", value, v, err)
				}
				if got := written(t, home); !strings.Contains(got, lines) {
					t.Errorf("%s: got\n%s\nwant\n%s", value, got, lines)
				}
			}
			if err := Unset(home, target, config.VSync); err != nil {
				t.Fatal(err)
			}
			if v, err := Get(home, target, config.VSync); err != nil || v.Value != "" || v.Stored != "" {
				t.Errorf("unset: %+v, %v", v, err)
			}
			offered, _ := Offered(target)
			i := slices.IndexFunc(offered, func(s config.Setting) bool { return s.Key == config.VSync })
			if offered[i].Default != want.def {
				t.Errorf("default %q, want %q", offered[i].Default, want.def)
			}
		})
	}
}

// It is about how the emulator hands its frames to the screen, not about a game, a system or a core.
func TestVSyncIsTheEmulatorsAlone(t *testing.T) {
	for _, e := range emulators.All() {
		i := slices.IndexFunc(Supported(e), func(s config.Setting) bool { return s.Key == config.VSync })
		if _, has := vsyncOf[e.ID()]; has != (i >= 0) {
			t.Errorf("%s offers vsync: %t, want %t", e.ID(), i >= 0, has)
			continue
		}
		if i >= 0 && !slices.Equal(Supported(e)[i].Scopes, []config.Scope{config.ScopeEmulator}) {
			t.Errorf("%s: vsync at %v", e.ID(), Supported(e)[i].Scopes)
		}
	}
	_, err := Set(newHome(t), config.GameTarget("dolphin", "gc:GALE01"), config.VSync, "on")
	if errs.CodeOf(err) != errs.CodeSettingScope {
		t.Errorf("for a game: got %v, want %s", err, errs.CodeSettingScope)
	}
}

// markDefault rewrites a Qt emulator's config as it does on quitting: a value equal to its default is marked so, even
// one the user chose. Nothing where there is no config.
func markDefault(t *testing.T, path string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	saved := strings.Replace(string(data), "use_vsync\\default=false", "use_vsync\\default=true", 1)
	if err := os.WriteFile(path, []byte(saved), 0o600); err != nil {
		t.Fatal(err)
	}
}

// RetroArch paces its cores by the screen, and keeps it on.
func TestVSyncIsOffOnAFirstInstallWhereItWouldBeOn(t *testing.T) {
	want := map[string]string{"eden": "off", "azahar": "off", "ppsspp": "off"}
	got := map[string]string{}
	for id := range vsyncOf {
		home, target := newHome(t), config.EmulatorTarget(id)
		e, _ := emulators.Find(id)
		if err := SetInstallDefaults(home, e); err != nil {
			t.Fatal(err)
		}
		if v, err := Get(home, target, config.VSync); err != nil {
			t.Fatal(err)
		} else if v.Value != "" {
			got[id] = v.Value
		}
		// Another build's first install, over the config the user set and the emulator saved since.
		if _, err := Set(home, target, config.VSync, "on"); err != nil {
			t.Fatal(err)
		}
		markDefault(t, filepath.Join(home.Config, "eden", "qt-config.ini"))
		markDefault(t, filepath.Join(home.Config, "azahar-emu", "qt-config.ini"))
		if err := SetInstallDefaults(home, e); err != nil {
			t.Fatal(err)
		}
		if v, _ := Get(home, target, config.VSync); v.Value != "on" {
			t.Errorf("%s: a user's on became %q", id, v.Value)
		}
	}
	if !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// PPSSPP writes every key into a game's file when the game stops: one that cannot be set for a game is not the game's.
func TestAGameWithOnlyTheEmulatorsKeysHasNoSettingsOfItsOwn(t *testing.T) {
	home, game := newHome(t), config.GameTarget("ppsspp", "psp:ULUS10041")
	file := filepath.Join(home.Config, "ppsspp", "PSP", "SYSTEM", "ULUS10041_ppsspp.ini")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string]bool{
		"[Graphics]\nInternalResolution = 0\nVerticalSync = False\n":  false,
		"[Graphics]\nInternalResolution = 2\nVerticalSync = False\n":  true,
		"[Graphics]\nInternalResolution = 99\nVerticalSync = False\n": true, // stored, with no value of armcade's
	} {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if own, err := Own(home, game); err != nil || own != want {
			t.Errorf("%q: own %t, %v; want %t", text, own, err, want)
		}
	}
}
