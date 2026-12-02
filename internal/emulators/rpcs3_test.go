package emulators

import (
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
		if errs.CodeOf(err) != errs.InvalidFile {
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
	if err := (RPCS3{}).InstallSystemFileWith(t.Context(), home, refuses, "firmware", pup(t, "SCEUF")); errs.CodeOf(err) != errs.InvalidFile {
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
