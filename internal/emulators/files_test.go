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
	old := filepath.Join(edenFirmware(edenDefaultNAND(userData)), "old.nca")
	writeFile(t, old, "old")
	fw := systemstest.Firmware("Firmware 21.2.0/", 25)
	fw["../escaped.nca"] = "x"
	fw["readme.txt"] = "not an NCA"
	zipPath := filepath.Join(t.TempDir(), "Firmware.zip")
	writeFile(t, zipPath, string(systemstest.Zip(fw)))

	if err := (Eden{}).InstallSystemFile(Home{Data: userData}, "firmware", zipPath); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(edenFirmware(edenDefaultNAND(userData)))
	if len(entries) != 26 { // 25 NCAs and escaped.nca, flat; not old.nca nor readme.txt
		t.Errorf("%d files in the firmware folder: %v", len(entries), entries)
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("the old firmware is still there")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(edenFirmware(edenDefaultNAND(userData))), "escaped.nca")); err == nil {
		t.Error("a zip entry escaped the firmware folder")
	}
}

func TestEdenFirmwareGoesToItsConfiguredNAND(t *testing.T) {
	folder := t.TempDir()
	writeFile(t, filepath.Join(folder, "0100.nca"), "nca")
	shared := t.TempDir()
	for setting, want := range map[string]func(Home) string{
		`"` + shared + `/"`:         func(Home) string { return shared }, // as Eden writes it
		filepath.Join(shared, "no"): func(h Home) string { return filepath.Join(h.Data, "eden", "nand") },
		"":                          func(h Home) string { return filepath.Join(h.Data, "eden", "nand") },
	} {
		home := Home{Config: t.TempDir(), Data: t.TempDir()}
		writeFile(t, filepath.Join(home.Config, "eden", "qt-config.ini"),
			"[Data%20Storage]\nnand_directory\\default=false\nnand_directory="+setting+"\n")
		if err := (Eden{}).InstallSystemFile(home, "firmware", folder); err != nil {
			t.Fatal(err)
		}
		registered := filepath.Join(want(home), "system", "Contents", "registered")
		if _, err := os.Stat(filepath.Join(registered, "0100.nca")); err != nil {
			t.Errorf("nand_directory %q: firmware not in %s: %v", setting, registered, err)
		}
		if got, _ := (Eden{}).InstalledSystemFiles(home); got["firmware"] != registered {
			t.Errorf("nand_directory %q: installed %v, want firmware %s", setting, got, registered)
		}
	}
}

func TestEdenRefusesFilesThatAreNotWhatTheKeySays(t *testing.T) {
	userData, dumps := t.TempDir(), t.TempDir()
	notes := filepath.Join(dumps, "notes.txt")
	writeFile(t, notes, "hi")
	old := filepath.Join(edenFirmware(edenDefaultNAND(userData)), "old.nca")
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

// ARMSX2 and PCSX2 each install a BIOS into their own root's bios folder.
func TestPCSX2sProgramInstallsTheBIOSWithItsCompanions(t *testing.T) {
	for root, e := range map[string]SystemFilesUser{"ARMSX2": ARMSX2{}, "PCSX2": PCSX2{}} {
		t.Run(root, func(t *testing.T) { installsTheBIOS(t, root, e) })
	}
}

func installsTheBIOS(t *testing.T, root string, e SystemFilesUser) {
	t.Helper()
	home := Home{Config: t.TempDir()}
	dumps := t.TempDir()
	bios := filepath.Join(dumps, "SCPH-70012.BIN")
	writeFile(t, bios, "ROMDIR RESET\x00 ...")
	writeFile(t, filepath.Join(dumps, "SCPH-70012.NVM"), "nvram")
	writeFile(t, filepath.Join(dumps, "SCPH-70012MEC"), "no dot: not a companion")
	writeFile(t, filepath.Join(dumps, "notes.txt"), "hi")
	if err := e.InstallSystemFile(home, "bios", bios); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(filepath.Join(home.Config, root, "bios"))
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if !slices.Equal(names, []string{"SCPH-70012.BIN", "SCPH-70012.NVM"}) {
		t.Errorf("copied %v", names)
	}
	ini, _ := os.ReadFile(filepath.Join(home.Config, root, "inis", "PCSX2.ini"))
	for _, want := range []string{"SettingsVersion=1\n", "SetupWizardIncomplete=false\n", "ConfirmShutdown=false\n"} {
		if !strings.Contains(string(ini), want) {
			t.Errorf("PCSX2.ini lacks %q, a dialog over the game:\n%s", want, ini)
		}
	}
	if got, _ := e.InstalledSystemFiles(home); got["bios"] != filepath.Join(home.Config, root, "bios", "SCPH-70012.BIN") {
		t.Errorf("installed %v", got)
	}
	err := e.InstallSystemFile(home, "bios", filepath.Join(dumps, "notes.txt"))
	if errs.CodeOf(err) != errs.CodeInvalidFile {
		t.Errorf("a text file as BIOS: %v", err)
	}
}
