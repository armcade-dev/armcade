package emulators

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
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

// fakeRPCS3 writes a script that stands in for RPCS3: it records its arguments and QT_QPA_PLATFORM, and, when
// installs is true, writes the firmware's version.txt as RPCS3 does, then exits 143 as RPCS3 does either way.
func fakeRPCS3(t *testing.T, installs bool) (exe, record string) {
	t.Helper()
	dir := t.TempDir()
	exe, record = filepath.Join(dir, "rpcs3"), filepath.Join(dir, "record")
	script := "#!/bin/sh\necho \"$* $QT_QPA_PLATFORM\" > " + record + "\n"
	if installs {
		// RPCS3 extracts the firmware's files with the times the PUP holds: version.txt is dated by its build.
		script += "v=\"$XDG_CONFIG_HOME/rpcs3/dev_flash/vsh/etc\"\nmkdir -p \"$v\" && echo release:04.9300: > \"$v/version.txt\"\n" +
			"touch -d 2026-01-08T11:51:55 \"$v/version.txt\"\n"
	}
	script += "exit 143\n"
	if err := os.WriteFile(exe, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return exe, record
}

func pup(t *testing.T, magic string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "PS3UPDAT.PUP")
	if err := os.WriteFile(path, []byte(magic+"\x00\x00\x00\x01rest"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRPCS3InstallsTheFirmwareHeadless(t *testing.T) {
	home := Home{Config: t.TempDir()}
	exe, record := fakeRPCS3(t, true)
	firmware := pup(t, "SCEUF")
	if err := (RPCS3{}).InstallSystemFileWith(t.Context(), home, exe, "firmware", firmware); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(record); string(got) != "--headless --installfw "+firmware+" offscreen\n" {
		t.Errorf("ran with %q", got)
	}
	installed, err := RPCS3{}.InstalledSystemFiles(home)
	if want := filepath.Join(home.Config, "rpcs3", "dev_flash"); err != nil || installed["firmware"] != want {
		t.Errorf("installed %v, %v; want firmware at %s", installed, err, want)
	}
}

func TestRPCS3FirmwareRefusedIsInvalid(t *testing.T) {
	home := Home{Config: t.TempDir()}
	exe, record := fakeRPCS3(t, false)
	for name, path := range map[string]string{"not a PUP": pup(t, "PK\x03\x04"), "a PUP RPCS3 refuses": pup(t, "SCEUF")} {
		_ = os.Remove(record)
		err := RPCS3{}.InstallSystemFileWith(t.Context(), home, exe, "firmware", path)
		if errs.CodeOf(err) != errs.CodeInvalidFile {
			t.Errorf("%s: got %v, want invalid_file", name, err)
		}
		if _, err := os.Stat(record); (err == nil) != (name == "a PUP RPCS3 refuses") {
			t.Errorf("%s: RPCS3 ran %v", name, err == nil)
		}
	}
	if installed, _ := (RPCS3{}).InstalledSystemFiles(home); len(installed) != 0 {
		t.Errorf("installed %v", installed)
	}
}

func TestRPCS3RefusedOverAnInstalledFirmwareIsInvalid(t *testing.T) {
	home := Home{Config: t.TempDir()}
	installed, _ := fakeRPCS3(t, true)
	if err := (RPCS3{}).InstallSystemFileWith(t.Context(), home, installed, "firmware", pup(t, "SCEUF")); err != nil {
		t.Fatal(err)
	}
	refuses, _ := fakeRPCS3(t, false)
	if err := (RPCS3{}).InstallSystemFileWith(t.Context(), home, refuses, "firmware", pup(t, "SCEUF")); errs.CodeOf(err) != errs.CodeInvalidFile {
		t.Errorf("got %v, want invalid_file: the firmware already there is not this one", err)
	}
}

func TestRPCS3ReinstallingTheSameFirmwareIsInstalled(t *testing.T) {
	home := Home{Config: t.TempDir()}
	exe, _ := fakeRPCS3(t, true)
	for i := range 2 {
		if err := (RPCS3{}).InstallSystemFileWith(t.Context(), home, exe, "firmware", pup(t, "SCEUF")); err != nil {
			t.Fatalf("install %d: %v", i+1, err)
		}
	}
}

const rpcs3Config = `Core:
  PPU Decoder: Recompiler (LLVM)
Video:
  Renderer: Vulkan
  Aspect ratio: 16:9
  VSync Mode: Disabled
  Resolution Scale: 100
System:
  License Area: SCEA
  Language: English (US)
  Enter button assignment: Enter with cross
`

func rpcs3Home(t *testing.T) Home {
	t.Helper()
	home := Home{Config: t.TempDir()}
	path := filepath.Join(home.Config, "rpcs3", "config.yml")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(rpcs3Config), 0o600); err != nil {
		t.Fatal(err)
	}
	return home
}

func TestRPCS3SettingsKeepTheRestOfConfigYML(t *testing.T) {
	home := rpcs3Home(t)
	want := map[string]string{"render_scale": "1.5", "aspect_ratio": "4:3", "language": "es-ES", "region": "europe",
		"vsync": "off"}
	if err := (RPCS3{}).ApplySettings(home, Place{}, want); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(home.Config, "rpcs3", "config.yml"))
	for _, line := range []string{"Resolution Scale: 150", "Aspect ratio: 4:3", "Language: Spanish", "License Area: SCEE",
		"PPU Decoder: Recompiler (LLVM)", "VSync Mode: Disabled", "Enter button assignment: Enter with cross"} {
		if !strings.Contains(string(data), line) {
			t.Errorf("config.yml lacks %q:\n%s", line, data)
		}
	}
	got, err := RPCS3{}.ReadSettings(home, Place{})
	if err != nil || !maps.Equal(got, want) {
		t.Errorf("read %v, %v; want %v", got, err, want)
	}
	if err := (RPCS3{}).ApplySettings(home, Place{}, map[string]string{"render_scale": ""}); err != nil {
		t.Fatal(err)
	}
	if got, _ := (RPCS3{}).ReadSettings(home, Place{}); got["render_scale"] != "" {
		t.Errorf("render_scale reset: still %q", got["render_scale"])
	}
}

func TestRPCS3GameSettingsGoToItsCustomConfig(t *testing.T) {
	home := rpcs3Home(t)
	at := Place{Game: "ps3:BLUS30187"}
	if err := (RPCS3{}).ApplySettings(home, at, map[string]string{"language": "ja"}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(home.Config, "rpcs3", "custom_configs", "config_BLUS30187.yml"))
	if !strings.Contains(string(data), "System:\n  Language: Japanese") {
		t.Errorf("the game's file:\n%s", data)
	}
	if got, _ := (RPCS3{}).ReadSettings(home, at); !maps.Equal(got, map[string]string{"language": "ja"}) {
		t.Errorf("the game's settings: %v", got)
	}
	if got, _ := (RPCS3{}).ReadSettings(home, Place{}); got["language"] != "en-US" {
		t.Errorf("RPCS3's language changed: %v", got)
	}
}

func TestRPCS3ControllerSteamIsEvdevOnPlayerOne(t *testing.T) {
	home := Home{Config: t.TempDir()}
	pads := filepath.Join(home.Config, "rpcs3", "input_configs", "global", "Default.yml")
	if err := os.MkdirAll(filepath.Dir(pads), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pads, []byte("Player 1 Input:\n  Handler: SDL\n  Device: X\n  Config:\n    Cross: South\n"+
		"Player 2 Input:\n  Handler: \"Null\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := (RPCS3{}).ApplySettings(home, Place{}, map[string]string{"controller": "steam"}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(pads)
	for _, line := range []string{"Handler: Evdev", "Device: Microsoft X-Box 360 pad 0", "Cross: A", "Up: Hat0 Y-",
		"Player 2 Input:"} {
		if !strings.Contains(string(data), line) {
			t.Errorf("Default.yml lacks %q:\n%s", line, data)
		}
	}
	if strings.Contains(string(data), "South") {
		t.Errorf("a stale SDL binding is left:\n%s", data)
	}
	if got, _ := (RPCS3{}).ReadSettings(home, Place{}); got["controller"] != "steam" {
		t.Errorf("read %v", got)
	}
}

func TestRPCS3SettingsOffered(t *testing.T) {
	options := map[string][]string{}
	for _, s := range (RPCS3{}).Settings() {
		options[s.Key] = s.Options
	}
	if want := []string{"0.5", "0.75", "1", "1.25", "1.5", "1.75", "2", "2.25", "2.5", "2.75", "3"}; !slices.Equal(options["render_scale"], want) {
		t.Errorf("render_scale %v", options["render_scale"])
	}
	if !slices.Equal(options["aspect_ratio"], []string{"4:3", "16:9"}) || len(options["language"]) < 10 ||
		!slices.Contains(options["region"], "japan") || options["controller"] == nil {
		t.Errorf("settings %v", options)
	}
}
