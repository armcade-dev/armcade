package emulators

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/armcade-dev/armcade/internal/config"
)

func TestPPSSPPStartsTheGameFullscreenAndQuitsFromItsPauseMenu(t *testing.T) {
	got := PPSSPP{}.Command(LaunchRequest{Executable: "/e/ppsspp.AppImage", Game: "/g/Tactics.cso"}).Args
	want := []string{"/e/ppsspp.AppImage", "--fullscreen", "--pause-menu-exit", "/g/Tactics.cso"}
	if !slices.Equal(got, want) {
		t.Errorf("args %q, want %q", got, want)
	}
}

func TestPPSSPPSettingsForItselfAndAGame(t *testing.T) {
	home := Home{Config: t.TempDir()}
	const tactics = "psp:ULUS10041"
	own := filepath.Join(home.Config, "ppsspp", "PSP", "SYSTEM", "ppsspp.ini")
	writeFile(t, own, "[Graphics]\nInternalResolution = 0\nFrameSkip = 0\n") // as PPSSPP writes it: 0 is auto
	if got, _ := (PPSSPP{}).ReadSettings(home, Place{}); len(got) != 0 {
		t.Errorf("auto read as %v, want unset", got)
	}
	if err := (PPSSPP{}).ApplySettings(home, Place{}, map[string]string{config.RenderScale: "3",
		config.Language: "es-ES"}); err != nil {
		t.Fatal(err)
	}
	if err := (PPSSPP{}).ApplySettings(home, Place{Game: tactics}, map[string]string{config.RenderScale: "2"}); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		own: "[Graphics]\nInternalResolution = 3\nFrameSkip = 0\n\n[SystemParam]\nGameLanguage=3\n",
		filepath.Join(home.Config, "ppsspp", "PSP", "SYSTEM", "ULUS10041_ppsspp.ini"): "[Graphics]\nInternalResolution=2\n",
	}
	for path, want := range files {
		if data, _ := os.ReadFile(path); string(data) != want {
			t.Errorf("%s:\n%s\nwant\n%s", path, data, want)
		}
	}
	emulator, _ := PPSSPP{}.ReadSettings(home, Place{})
	game, _ := PPSSPP{}.ReadSettings(home, Place{Game: tactics})
	if emulator[config.RenderScale] != "3" || emulator[config.Language] != "es-ES" || game[config.RenderScale] != "2" ||
		game[config.Language] != "" {
		t.Errorf("read back %v and %v", emulator, game)
	}
	if err := (PPSSPP{}).ApplySettings(home, Place{Game: tactics}, map[string]string{config.RenderScale: ""}); err != nil {
		t.Fatal(err)
	}
	if game, _ := (PPSSPP{}).ReadSettings(home, Place{Game: tactics}); len(game) != 0 {
		t.Errorf("after reset, the game follows PPSSPP: %v", game)
	}
	if _, err := (PPSSPP{}).ReadSettings(home, Place{Game: "psp:../../x"}); err == nil {
		t.Error("a game that is not a PSP disc ID read a file")
	}
}
