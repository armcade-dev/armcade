package emulators

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/ini"
)

func TestDuckStationRunsUnattendedInItsOwnDataFolder(t *testing.T) {
	cmd := DuckStation{}.Command(LaunchRequest{Executable: "/e/ds.AppImage", Game: "/g/Crash.cue"})
	if want := []string{"/e/ds.AppImage", "-batch", "-nogui", "-fullscreen", "--", "/g/Crash.cue"}; !slices.Equal(cmd.Args, want) ||
		!slices.Equal(cmd.Env, []string{"XDG_CONFIG_HOME="}) {
		t.Errorf("command %+v", cmd)
	}
	if bios := (DuckStation{}).BIOSCommand(LaunchRequest{Executable: "/e/ds.AppImage"}); bios.Args[len(bios.Args)-1] != "-bios" {
		t.Errorf("bios command %+v", bios)
	}
	home := Home{Data: t.TempDir()}
	if err := (DuckStation{}).Prepare(home); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(home.Data, "duckstation", "settings.ini"))
	for _, want := range []string{"SetupWizardIncomplete=false", "NoDesktopFile=true", "ConfirmPowerOff=false",
		"[AutoUpdater]\nCheckAtStartup=false"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("settings.ini lacks %q:\n%s", want, data)
		}
	}
}

// The Flatpak's sandbox sets XDG_CONFIG_HOME, so its DuckStation keeps everything in its config folder.
func TestDuckStationFlatpakKeepsItsDataInItsConfigFolder(t *testing.T) {
	bios := filepath.Join(t.TempDir(), "scph5502.bin")
	writeFile(t, bios, strings.Repeat("\x00", 512<<10))
	for name, home := range map[string]Home{
		"armcade's": {Config: t.TempDir(), Data: t.TempDir()},
		"Flatpak":   {Config: t.TempDir(), Data: t.TempDir(), Install: catalog.InstallTypeFlatpak},
	} {
		root := filepath.Join(home.Data, "duckstation")
		if home.Install == catalog.InstallTypeFlatpak {
			root = filepath.Join(home.Config, "duckstation")
		}
		if err := (DuckStation{}).Prepare(home); err != nil {
			t.Fatal(err)
		}
		if err := (DuckStation{}).InstallSystemFile(home, "bios", bios); err != nil {
			t.Fatal(err)
		}
		if err := (DuckStation{}).ApplySettings(home, Place{Game: "psx:SCUS-94426"},
			map[string]string{config.RenderScale: "4"}); err != nil {
			t.Fatal(err)
		}
		for _, file := range []string{"settings.ini", "bios/scph5502.bin", "gamesettings/SCUS-94426.ini"} {
			if _, err := os.Stat(filepath.Join(root, file)); err != nil {
				t.Errorf("%s DuckStation: %s not in %s: %v", name, file, root, err)
			}
		}
	}
}

func TestDuckStationInstallsBIOSesOfThePlayStationsSize(t *testing.T) {
	home := Home{Data: t.TempDir()}
	dumps := t.TempDir()
	bios := filepath.Join(dumps, "scph5502.bin")
	writeFile(t, bios, strings.Repeat("\x00", 512<<10))
	if err := (DuckStation{}).InstallSystemFile(home, "bios", bios); err != nil {
		t.Fatal(err)
	}
	if got, _ := (DuckStation{}).InstalledSystemFiles(home); got["bios"] != filepath.Join(home.Data, "duckstation", "bios", "scph5502.bin") {
		t.Errorf("installed %v", got)
	}
	notes := filepath.Join(dumps, "notes.txt")
	writeFile(t, notes, "hi")
	if err := (DuckStation{}).InstallSystemFile(home, "bios", notes); errs.CodeOf(err) != errs.CodeInvalidFile {
		t.Errorf("a file that is not a BIOS: %v", err)
	}
}

func TestDuckStationBIOSGoesToItsSearchDirectory(t *testing.T) {
	bios := filepath.Join(t.TempDir(), "scph5502.bin")
	writeFile(t, bios, strings.Repeat("\x00", 512<<10))
	shared := filepath.Join(t.TempDir(), "Emulation", "bios")
	for setting, want := range map[string]func(Home) string{
		shared:     func(Home) string { return shared },
		"firmware": func(h Home) string { return filepath.Join(h.Data, "duckstation", "firmware") },
		"":         func(h Home) string { return filepath.Join(h.Data, "duckstation", "bios") },
	} {
		home := Home{Data: t.TempDir()}
		writeFile(t, filepath.Join(home.Data, "duckstation", "settings.ini"), "[BIOS]\nSearchDirectory = "+setting+"\n")
		if err := (DuckStation{}).InstallSystemFile(home, "bios", bios); err != nil {
			t.Fatal(err)
		}
		dir := want(home)
		if got, _ := (DuckStation{}).InstalledSystemFiles(home); got["bios"] != filepath.Join(dir, "scph5502.bin") {
			t.Errorf("SearchDirectory %q: installed %v, want it in %s", setting, got, dir)
		}
	}
}

func TestDuckStationSettingsForItselfAndAGame(t *testing.T) {
	home := Home{Data: t.TempDir()}
	const crash = "psx:SCUS-94426"
	if err := (DuckStation{}).ApplySettings(home, Place{}, map[string]string{config.Controller: "steam",
		config.RenderScale: "5"}); err != nil {
		t.Fatal(err)
	}
	if err := (DuckStation{}).ApplySettings(home, Place{Game: crash}, map[string]string{config.RenderScale: "16"}); err != nil {
		t.Fatal(err)
	}
	game, _ := os.ReadFile(filepath.Join(home.Data, "duckstation", "gamesettings", "SCUS-94426.ini"))
	if string(game) != "[GPU]\nResolutionScale=16\n" {
		t.Errorf("game file:\n%s", game)
	}
	own, _ := DuckStation{}.ReadSettings(home, Place{})
	g, _ := DuckStation{}.ReadSettings(home, Place{Game: crash})
	if own[config.Controller] != "steam" || own[config.RenderScale] != "5" || g[config.RenderScale] != "16" {
		t.Errorf("read back %v and %v", own, g)
	}
	if _, err := (DuckStation{}).ReadSettings(home, Place{Game: "psx:../../x"}); err == nil {
		t.Error("a game that is not a PlayStation serial read a file")
	}
}

func TestDuckStationAspectRatioIsItsName(t *testing.T) {
	home := Home{Data: t.TempDir()}
	const crash = "psx:SCUS-94426"
	if err := (DuckStation{}).ApplySettings(home, Place{}, map[string]string{config.AspectRatio: "stretch"}); err != nil {
		t.Fatal(err)
	}
	if err := (DuckStation{}).ApplySettings(home, Place{Game: crash}, map[string]string{config.AspectRatio: "auto"}); err != nil {
		t.Fatal(err)
	}
	own, _ := os.ReadFile(filepath.Join(home.Data, "duckstation", "settings.ini"))
	game, _ := os.ReadFile(filepath.Join(home.Data, "duckstation", "gamesettings", "SCUS-94426.ini"))
	if !strings.Contains(string(own), "[Display]\nAspectRatio=Stretch To Fill\n") ||
		string(game) != "[Display]\nAspectRatio=Auto (Game Native)\n" {
		t.Errorf("settings.ini:\n%s\ngame file:\n%s", own, game)
	}
	o, _ := DuckStation{}.ReadSettings(home, Place{})
	g, _ := DuckStation{}.ReadSettings(home, Place{Game: crash})
	if o[config.AspectRatio] != "stretch" || g[config.AspectRatio] != "auto" {
		t.Errorf("read back %v and %v", o, g)
	}
}

func TestDuckStationValuesArmcadeHasNoneForReadAsTheyAre(t *testing.T) {
	home := Home{Data: t.TempDir()}
	path := filepath.Join(home.Data, "duckstation", "settings.ini")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[GPU]\nResolutionScale=0\n[Display]\nAspectRatio=PAR 1:1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, _ := DuckStation{}.ReadSettings(home, Place{})
	want := map[string]string{config.StoredKey(config.RenderScale): "0", config.StoredKey(config.AspectRatio): "PAR 1:1"}
	if !maps.Equal(got, want) {
		t.Errorf("read %v, want %v", got, want)
	}
}

func TestDuckStationWidescreenIsItsHack(t *testing.T) {
	home := Home{Data: t.TempDir()}
	const crash = "psx:SCUS-94426"
	if err := (DuckStation{}).ApplySettings(home, Place{Game: crash}, map[string]string{config.Widescreen: "on"}); err != nil {
		t.Fatal(err)
	}
	game, _ := os.ReadFile(filepath.Join(home.Data, "duckstation", "gamesettings", "SCUS-94426.ini"))
	if string(game) != "[GPU]\nWidescreenHack=true\n" {
		t.Errorf("game file:\n%s", game)
	}
	if g, _ := (DuckStation{}).ReadSettings(home, Place{Game: crash}); g[config.Widescreen] != "on" {
		t.Errorf("read back %v", g)
	}
}

func TestDuckStationPrepareBindsTheDiscHotkeysTheUserLeftUnbound(t *testing.T) {
	home := Home{Data: t.TempDir()}
	path := filepath.Join(home.Data, "duckstation", "settings.ini")
	writeFile(t, path, "[Hotkeys]\nSwitchToNextDisc = Keyboard/F8\nFastForward = Keyboard/Tab\n")
	for range 2 { // again changes nothing
		if err := (DuckStation{}).Prepare(home); err != nil {
			t.Fatal(err)
		}
	}
	f, err := ini.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"SwitchToNextDisc":     "Keyboard/F8", // the user's
		"SwitchToPreviousDisc": "SDL-0/Back & SDL-0/LeftStick",
		"FastForward":          "Keyboard/Tab",
	} {
		if got, _ := f.Get("Hotkeys", key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	fresh := Home{Data: t.TempDir()}
	if err := (DuckStation{}).Prepare(fresh); err != nil {
		t.Fatal(err)
	}
	f, _ = ini.Load(filepath.Join(fresh.Data, "duckstation", "settings.ini"))
	if got, _ := f.Get("Hotkeys", "SwitchToNextDisc"); got != "SDL-0/Back & SDL-0/RightStick" {
		t.Errorf("never run: SwitchToNextDisc = %q", got)
	}
}
