package emulators

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAchievementsSignInAndOut(t *testing.T) {
	ana := Achievements{User: "Ana", Token: "tok"}
	for _, e := range []AchievementsUser{ARMSX2{}, PPSSPP{}} {
		home := Home{Config: t.TempDir(), Data: t.TempDir()}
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
