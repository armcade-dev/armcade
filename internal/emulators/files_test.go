package emulators

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

const prodKeys = "header_key = 0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef\n"

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func installedKeys(t *testing.T, userData string) []string {
	t.Helper()
	installed, err := Eden{}.InstalledSystemFiles(Home{Data: userData})
	if err != nil {
		t.Fatal(err)
	}
	return slices.Sorted(maps.Keys(installed))
}

func TestEdenInstallsCopiesOfSystemFiles(t *testing.T) {
	userData, dumps := t.TempDir(), t.TempDir()
	keys := filepath.Join(dumps, "my-keys.txt")
	writeFile(t, keys, prodKeys)
	folder := filepath.Join(dumps, "fw-20")
	for name, content := range systemstest.Firmware("", 25) {
		writeFile(t, filepath.Join(folder, name), content)
	}
	if got := installedKeys(t, userData); len(got) != 0 {
		t.Fatalf("before: %v", got)
	}

	for key, path := range map[string]string{"prod_keys": keys, "firmware": folder} {
		if err := (Eden{}).InstallSystemFile(Home{Data: userData}, key, path); err != nil {
			t.Fatal(err)
		}
	}
	if got := installedKeys(t, userData); !slices.Equal(got, []string{"firmware", "prod_keys"}) {
		t.Errorf("installed: %v", got)
	}
	if err := os.RemoveAll(dumps); err != nil { // the originals go away: the copies stay
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(edenKeys(userData), "prod.keys")); string(data) != prodKeys {
		t.Errorf("prod.keys: %q", data)
	}
	if got := installedKeys(t, userData); len(got) != 2 {
		t.Errorf("after the originals are gone: %v", got)
	}
}

func TestEdenReplacesTheFirmwareFromAZip(t *testing.T) {
	userData := t.TempDir()
	old := filepath.Join(edenFirmware(userData), "old.nca")
	writeFile(t, old, "old")
	fw := systemstest.Firmware("Firmware 21.2.0/", 25)
	fw["../escaped.nca"] = "x"
	fw["readme.txt"] = "not an NCA"
	zipPath := filepath.Join(t.TempDir(), "Firmware.zip")
	writeFile(t, zipPath, string(systemstest.Zip(fw)))

	if err := (Eden{}).InstallSystemFile(Home{Data: userData}, "firmware", zipPath); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(edenFirmware(userData))
	if len(entries) != 26 { // 25 NCAs and escaped.nca, flat; not old.nca nor readme.txt
		t.Errorf("%d files in the firmware folder: %v", len(entries), entries)
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("the old firmware is still there")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(edenFirmware(userData)), "escaped.nca")); err == nil {
		t.Error("a zip entry escaped the firmware folder")
	}
}

func TestEdenRefusesFilesThatAreNotWhatTheKeySays(t *testing.T) {
	userData, dumps := t.TempDir(), t.TempDir()
	notes := filepath.Join(dumps, "notes.txt")
	writeFile(t, notes, "hi")
	old := filepath.Join(edenFirmware(userData), "old.nca")
	writeFile(t, old, "old")
	for key, path := range map[string]string{"firmware": notes, "prod_keys": dumps} {
		err := Eden{}.InstallSystemFile(Home{Data: userData}, key, path)
		if coded, ok := errors.AsType[*errs.Error](err); !ok || coded.Code != errs.CodeInvalidFile {
			t.Errorf("%s=%s: got %v, want %s", key, path, err, errs.CodeInvalidFile)
		}
	}
	if _, err := os.Stat(old); err != nil {
		t.Error("a refused firmware replaced the installed one")
	}
}

func TestARMSX2InstallsTheBIOSWithItsCompanions(t *testing.T) {
	home := Home{Config: t.TempDir()}
	dumps := t.TempDir()
	bios := filepath.Join(dumps, "SCPH-70012.BIN")
	writeFile(t, bios, "ROMDIR RESET\x00 ...")
	writeFile(t, filepath.Join(dumps, "SCPH-70012.NVM"), "nvram")
	writeFile(t, filepath.Join(dumps, "SCPH-70012MEC"), "no dot: not a companion")
	writeFile(t, filepath.Join(dumps, "notes.txt"), "hi")
	if err := (ARMSX2{}).InstallSystemFile(home, "bios", bios); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(filepath.Join(home.Config, "ARMSX2", "bios"))
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if !slices.Equal(names, []string{"SCPH-70012.BIN", "SCPH-70012.NVM"}) {
		t.Errorf("copied %v", names)
	}
	ini, _ := os.ReadFile(filepath.Join(home.Config, "ARMSX2", "inis", "PCSX2.ini"))
	for _, want := range []string{"SettingsVersion=1\n", "SetupWizardIncomplete=false\n", "ConfirmShutdown=false\n"} {
		if !strings.Contains(string(ini), want) {
			t.Errorf("PCSX2.ini lacks %q, a dialog over the game:\n%s", want, ini)
		}
	}
	if got, _ := (ARMSX2{}).InstalledSystemFiles(home); got["bios"] != filepath.Join(home.Config, "ARMSX2", "bios", "SCPH-70012.BIN") {
		t.Errorf("installed %v", got)
	}
	if err := (ARMSX2{}).InstallSystemFile(home, "bios", filepath.Join(dumps, "notes.txt")); errs.CodeOf(err) != errs.CodeInvalidFile {
		t.Errorf("a text file as BIOS: %v", err)
	}
}
