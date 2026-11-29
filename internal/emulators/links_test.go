package emulators

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/armcade-dev/armcade/internal/systems"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// dumps writes keys and a firmware of n NCAs under dir and returns them as found system files.
func dumps(t *testing.T, dir string, n int) []systems.SystemFile {
	t.Helper()
	writeFile(t, filepath.Join(dir, "my-keys.txt"), "header_key = 00")
	for i := range n {
		writeFile(t, filepath.Join(dir, "fw", fmt.Sprintf("%02d.nca", i)), "x")
	}
	return []systems.SystemFile{
		{System: systems.SwitchID, Kind: systems.SwitchProdKeys, Path: filepath.Join(dir, "my-keys.txt")},
		{System: systems.SwitchID, Kind: systems.SwitchFirmware, Path: filepath.Join(dir, "fw")},
	}
}

func links(t *testing.T, dir string) []string {
	t.Helper()
	entries, _ := os.ReadDir(dir)
	var names []string
	for _, e := range entries {
		if e.Type()&os.ModeSymlink != 0 {
			names = append(names, e.Name())
		}
	}
	return names
}

func TestEdenLinksKeysAndFirmware(t *testing.T) {
	userData := t.TempDir()
	files := dumps(t, t.TempDir(), 3)
	if err := (Eden{}).LinkSystemFiles(userData, files); err != nil {
		t.Fatal(err)
	}
	if target, _ := os.Readlink(filepath.Join(userData, "eden/keys/prod.keys")); target != files[0].Path {
		t.Errorf("prod.keys -> %q, want %q", target, files[0].Path)
	}
	registered := filepath.Join(userData, "eden/nand/system/Contents/registered")
	if got := links(t, registered); !slices.Equal(got, []string{"00.nca", "01.nca", "02.nca"}) {
		t.Errorf("firmware links %v", got)
	}
}

func TestEdenRelinkReplacesOnlyArmcadeLinks(t *testing.T) {
	userData := t.TempDir()
	registered := filepath.Join(userData, "eden/nand/system/Contents/registered")
	writeFile(t, filepath.Join(registered, "installed-game.nca"), "eden's own file")
	writeFile(t, filepath.Join(userData, "eden/keys/prod.keys"), "keys the user copied by hand")

	if err := (Eden{}).LinkSystemFiles(userData, dumps(t, t.TempDir(), 3)); err != nil {
		t.Fatal(err)
	}
	if err := (Eden{}).LinkSystemFiles(userData, dumps(t, t.TempDir(), 2)); err != nil { // another, smaller firmware
		t.Fatal(err)
	}
	if got := links(t, registered); !slices.Equal(got, []string{"00.nca", "01.nca"}) {
		t.Errorf("firmware links %v, want the new firmware only", got)
	}
	if _, err := os.Stat(filepath.Join(registered, "installed-game.nca")); err != nil {
		t.Errorf("eden's own file was touched: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(userData, "eden/keys/prod.keys.bak")); string(b) != "keys the user copied by hand" {
		t.Errorf("the user's prod.keys was not kept as a backup: %q", b)
	}

	if err := (Eden{}).LinkSystemFiles(userData, nil); err != nil { // folder unset: nothing found
		t.Fatal(err)
	}
	if got := links(t, registered); len(got) != 0 {
		t.Errorf("links left after unsetting: %v", got)
	}
	if _, err := os.Lstat(filepath.Join(userData, "eden/keys/prod.keys")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("prod.keys link left after unsetting: %v", err)
	}
}
