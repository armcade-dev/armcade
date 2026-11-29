package systems

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

const (
	prodKeys = "header_key = 0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef\n" +
		"key_area_key_application_00 = 00112233445566778899aabbccddeeff\n"
	titleKeys = "01000000000100000000000000000000 = 00112233445566778899aabbccddeeff\n"
)

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestSwitchFindSystemFiles(t *testing.T) {
	files := map[string]string{
		"switch/my-keys.txt":    prodKeys, // renamed: recognised by content
		"switch/title.keys":     titleKeys,
		"notes.txt":             "header_key is in prod.keys\n",
		"no-header/prod.keys":   "some_key = 00ff\n",
		"games/Game/a.nca":      "x", // a game folder: too few NCAs to be firmware
		".hidden/prod.keys":     prodKeys,
		"switch/firmware/x.txt": "readme",
	}
	for i := range minFirmwareFiles {
		files[fmt.Sprintf("switch/firmware/%02d.nca", i)] = "x"
	}
	root := writeTree(t, files)

	found, err := FindSystemFiles(All(), root)
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(found, func(a, b SystemFile) int { return strings.Compare(string(a.Kind), string(b.Kind)) })
	want := []SystemFile{
		{SwitchID, SwitchFirmware, filepath.Join(root, "switch/firmware")},
		{SwitchID, SwitchProdKeys, filepath.Join(root, "switch/my-keys.txt")},
		{SwitchID, SwitchTitleKeys, filepath.Join(root, "switch/title.keys")},
	}
	if !slices.Equal(found, want) {
		t.Errorf("got %v\nwant %v", found, want)
	}
}

func TestSwitchFindSystemFilesFollowsLinks(t *testing.T) {
	dumps := writeTree(t, map[string]string{"keys/prod.keys": prodKeys, "title.keys": titleKeys})
	bios := t.TempDir()
	links := map[string]string{
		"keys":       filepath.Join(dumps, "keys"),       // a linked folder
		"title.keys": filepath.Join(dumps, "title.keys"), // a linked file
		"loop":       bios,                               // a link loop ends
	}
	for name, target := range links {
		if err := os.Symlink(target, filepath.Join(bios, name)); err != nil {
			t.Fatal(err)
		}
	}
	found, err := FindSystemFiles(All(), bios)
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(found, func(a, b SystemFile) int { return strings.Compare(string(a.Kind), string(b.Kind)) })
	want := []SystemFile{
		{SwitchID, SwitchProdKeys, filepath.Join(bios, "keys/prod.keys")},
		{SwitchID, SwitchTitleKeys, filepath.Join(bios, "title.keys")},
	}
	if !slices.Equal(found, want) {
		t.Errorf("got %v\nwant %v", found, want)
	}
}

func writeZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	if err := os.WriteFile(path, systemstest.Zip(files), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSwitchFindsFirmwareZips(t *testing.T) {
	root := t.TempDir()
	writeZip(t, filepath.Join(root, "Firmware.21.2.0.zip"), systemstest.Firmware("", minFirmwareFiles))
	writeZip(t, filepath.Join(root, "saves.zip"), map[string]string{"a.nca": "x", "save.bin": "x"})
	if err := os.WriteFile(filepath.Join(root, "broken.zip"), []byte("not a zip"), 0o600); err != nil {
		t.Fatal(err)
	}
	found, err := FindSystemFiles(All(), root)
	want := []SystemFile{{SwitchID, SwitchFirmware, filepath.Join(root, "Firmware.21.2.0.zip")}}
	if err != nil || !slices.Equal(found, want) {
		t.Errorf("got %v, %v; want %v", found, err, want)
	}
}

func TestSwitchPrefersAFirmwareFolderToAZip(t *testing.T) {
	root := writeTree(t, systemstest.Firmware("firmware/", minFirmwareFiles))
	writeZip(t, filepath.Join(root, "Firmware.zip"), systemstest.Firmware("", minFirmwareFiles))
	found, err := FindSystemFiles(All(), root)
	want := []SystemFile{{SwitchID, SwitchFirmware, filepath.Join(root, "firmware")}}
	if err != nil || !slices.Equal(found, want) {
		t.Errorf("got %v, %v; want %v", found, err, want)
	}
}

func TestFindSystemFilesInMissingFolder(t *testing.T) {
	if _, err := FindSystemFiles(All(), filepath.Join(t.TempDir(), "gone")); err == nil {
		t.Error("want an error for a missing folder")
	}
}
