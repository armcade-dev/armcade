package emulators

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/systems"
)

func TestRPCS3Command(t *testing.T) {
	cmd := RPCS3{}.Command(LaunchRequest{Executable: "/rpcs3.AppImage", Game: "/roms/ps3/Blur"})
	if want := []string{"/rpcs3.AppImage", "--no-gui", "--fullscreen", "/roms/ps3/Blur"}; !slices.Equal(cmd.Args, want) {
		t.Errorf("got %v, want %v", cmd.Args, want)
	}
	if !slices.Equal(RPCS3{}.Systems(), []systems.ID{systems.PS3ID}) {
		t.Errorf("systems %v", RPCS3{}.Systems())
	}
}

func TestRPCS3PrepareTurnsItsDialogsOff(t *testing.T) {
	home := Home{Config: t.TempDir()}
	path := filepath.Join(home.Config, "rpcs3", "GuiConfigs", "CurrentSettings.ini")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[main_window]\ngeometry=@ByteArray(x)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := (RPCS3{}).Prepare(home); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	for _, want := range []string{"geometry=@ByteArray(x)", "infoBoxEnabledWelcome=false",
		"infoBoxEnabledInstallPUP=false", "confirmationBoxExitGame=false", "confirmationBoxBootGame=false",
		"[Meta]\ncheckUpdateStart=false"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("CurrentSettings.ini lacks %q:\n%s", want, data)
		}
	}
}
