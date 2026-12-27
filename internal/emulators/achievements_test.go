package emulators

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/ini"
)

func TestAchievementsSignInAndOut(t *testing.T) {
	ana := Achievements{User: "Ana", Token: "tok"}
	for _, e := range []AchievementsUser{ARMSX2{}, PCSX2{}, PPSSPP{}, DuckStation{}, Dolphin{}} {
		home := Home{Config: t.TempDir(), Data: t.TempDir(), MachineID: machineID(t)}
		if s, err := e.ReadAchievements(home); err != nil || s.Account != (Achievements{}) || s.Enabled {
			t.Errorf("%T before: %+v %v", e, s, err)
		}
		if err := e.SetAchievements(home, ana); err != nil {
			t.Fatal(err)
		}
		if s, err := e.ReadAchievements(home); err != nil || s.Account != ana || !s.Enabled {
			t.Errorf("%T signed in: %+v %v", e, s, err)
		}
		if err := e.SetAchievements(home, Achievements{}); err != nil {
			t.Fatal(err)
		}
		if s, err := e.ReadAchievements(home); err != nil || s.Account != (Achievements{}) || s.Enabled {
			t.Errorf("%T signed out: %+v %v", e, s, err)
		}
	}
}

func TestARMSX2KeepsTheTokenOutOfPCSX2ini(t *testing.T) {
	home := Home{Config: t.TempDir()}
	pcsx2 := filepath.Join(home.Config, "ARMSX2", "inis", "PCSX2.ini")
	writeFile(t, pcsx2, "[UI]\nSettingsVersion = 1\n\n[Achievements]\nChallengeMode = true\nToken = old\n")
	if s, _ := (ARMSX2{}).ReadAchievements(home); s.Account.Token != "old" || !s.Hardcore {
		t.Errorf("a token left in PCSX2.ini, and hardcore: %+v", s)
	}
	if err := (ARMSX2{}).SetAchievements(home, Achievements{User: "Ana", Token: "tok"}); err != nil {
		t.Fatal(err)
	}
	ini, _ := os.ReadFile(pcsx2)
	secretsPath := filepath.Join(home.Config, "ARMSX2", "inis", "secrets.ini")
	secrets, _ := os.ReadFile(secretsPath)
	if info, _ := os.Stat(secretsPath); info.Mode().Perm() != 0o600 {
		t.Errorf("secrets.ini mode %v, want 0600", info.Mode().Perm())
	}
	if strings.Contains(string(ini), "Token") || !strings.Contains(string(ini), "ChallengeMode = true") ||
		string(secrets) != "[Achievements]\nToken=tok\n" {
		t.Errorf("PCSX2.ini:\n%s\nsecrets.ini:\n%s", ini, secrets)
	}
}

func TestPPSSPPKeepsTheTokenInItsOwnFileAndHardcoreOnByDefault(t *testing.T) {
	home := Home{Config: t.TempDir()}
	if err := (PPSSPP{}).SetAchievements(home, Achievements{User: "Ana", Token: "tok"}); err != nil {
		t.Fatal(err)
	}
	token := filepath.Join(home.Config, "ppsspp", "PSP", "SYSTEM", "ppsspp_retroachievements.dat")
	if data, _ := os.ReadFile(token); string(data) != "tok" {
		t.Errorf("token file: %q", data)
	}
	if info, _ := os.Stat(token); info.Mode().Perm() != 0o600 {
		t.Errorf("token file mode %v", info.Mode().Perm())
	}
	if s, _ := (PPSSPP{}).ReadAchievements(home); !s.Hardcore {
		t.Errorf("PPSSPP's hardcore defaults to on: %+v", s)
	}
	if err := (PPSSPP{}).SetAchievements(home, Achievements{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(token); !os.IsNotExist(err) {
		t.Errorf("token file after sign-out: %v", err)
	}
}

// machineID writes a machine's ID file and returns its path.
func machineID(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "machine-id")
	writeFile(t, path, "0123456789abcdef0123456789abcdef\n")
	return path
}

// The expected tokens come from openssl (enc -aes-128-cbc -nopad) with the key DuckStation derives, not from this
// code.
func TestDuckStationEncryptsTheTokenAsItDoes(t *testing.T) {
	home := Home{Data: t.TempDir(), MachineID: machineID(t)}
	settings := filepath.Join(home.Data, "duckstation", "settings.ini")
	writeFile(t, settings, "[Cheevos]\nChallengeMode = true\nAvatarURL = old\n")
	for token, stored := range map[string]string{
		"AbCdEfGhIjKlMnOp": "OJ/K4l/sL1sCcRHQVhKvxw==", // a whole block
		"tok":              "WhhLGnKFV+T7TdaiQJqiaw==", // padded with zeros
	} {
		if err := (DuckStation{}).SetAchievements(home, Achievements{User: "Ana", Token: token}); err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(settings)
		if got, _ := ini.Parse(data).Get("Cheevos", "Token"); got != stored {
			t.Errorf("token %q stored as %q, want %q", token, got, stored)
		}
		if s, _ := (DuckStation{}).ReadAchievements(home); s.Account.Token != token || !s.Hardcore {
			t.Errorf("read back: %+v", s)
		}
	}
	other := home
	other.MachineID = filepath.Join(t.TempDir(), "machine-id")
	writeFile(t, other.MachineID, "ffffffffffffffffffffffffffffffff\n")
	if s, _ := (DuckStation{}).ReadAchievements(other); s.Account.Token == "tok" {
		t.Error("a token of another machine was read")
	}
	if _, err := (DuckStation{}).ReadAchievements(Home{Data: home.Data, MachineID: "/nonexistent"}); err == nil {
		t.Error("no machine ID: want an error")
	}
	if err := (DuckStation{}).SetAchievements(home, Achievements{}); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(settings); strings.Contains(string(data), "AvatarURL") {
		t.Errorf("settings.ini after sign-out:\n%s", data)
	}
}

func TestDolphinSignsInOverHTTPAndHardcoreOnByDefault(t *testing.T) {
	home := Home{Config: t.TempDir()}
	path := filepath.Join(home.Config, "dolphin-emu", "RetroAchievements.ini")
	if err := (Dolphin{}).SetAchievements(home, Achievements{User: "Ana", Token: "tok"}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if host, _ := ini.Parse(data).Get("Achievements", "HostUrl"); host != "http://retroachievements.org" {
		t.Errorf("RetroAchievements.ini:\n%s", data)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("RetroAchievements.ini mode %v, want 0600", info.Mode().Perm())
	}
	if s, _ := (Dolphin{}).ReadAchievements(home); !s.Hardcore {
		t.Errorf("Dolphin's hardcore defaults to on: %+v", s)
	}
	if err := (Dolphin{}).SetAchievements(home, Achievements{}); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); strings.Contains(string(data), "HostUrl") {
		t.Errorf("RetroAchievements.ini after sign-out:\n%s", data)
	}
}

// A Flatpak's runtime has the CA certificates armcade's AppImage lacks: Dolphin signs in to its own HTTPS host.
func TestDolphinFlatpakSignsInOverHTTPS(t *testing.T) {
	home := Home{Config: t.TempDir(), Install: catalog.InstallTypeFlatpak}
	path := filepath.Join(home.Config, "dolphin-emu", "RetroAchievements.ini")
	writeFile(t, path, "[Achievements]\nHostUrl = http://retroachievements.org\n")
	if err := (Dolphin{}).SetAchievements(home, Achievements{User: "Ana", Token: "tok"}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if host, ok := ini.Parse(data).Get("Achievements", "HostUrl"); ok {
		t.Errorf("HostUrl %q, want none: Dolphin's default, https://retroachievements.org", host)
	}
	if s, _ := (Dolphin{}).ReadAchievements(home); s.Account != (Achievements{User: "Ana", Token: "tok"}) || !s.Enabled {
		t.Errorf("signed in: %+v", s)
	}
}
