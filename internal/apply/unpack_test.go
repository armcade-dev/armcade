package apply

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

func firmwareZip(t *testing.T, path string, files map[string]string) systems.SystemFile {
	t.Helper()
	if err := os.WriteFile(path, systemstest.Zip(files), 0o600); err != nil {
		t.Fatal(err)
	}
	return systems.SystemFile{System: systems.SwitchID, Kind: systems.SwitchFirmware, Path: path}
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func TestUnpackExtractsZipsFlat(t *testing.T) {
	root, cache := t.TempDir(), t.TempDir()
	keys := systems.SystemFile{System: systems.SwitchID, Kind: systems.SwitchProdKeys, Path: "/bios/prod.keys"}
	zip := firmwareZip(t, filepath.Join(root, "Firmware.zip"), map[string]string{
		"a.nca": "a", "Firmware 21/b.nca": "b", "../escaped.nca": "c", "sub/": "", ".DS_Store": "x",
	})
	got, err := unpack([]systems.SystemFile{keys, zip}, cache)
	if err != nil {
		t.Fatal(err)
	}
	if got[0] != keys || filepath.Dir(got[1].Path) != cache {
		t.Fatalf("got %v", got)
	}
	if n := names(t, got[1].Path); !slices.Equal(n, []string{"a.nca", "b.nca", "escaped.nca"}) {
		t.Errorf("extracted %v", n)
	}
}

func TestUnpackExtractsOnceAndReplacesOlderDumps(t *testing.T) {
	root, cache := t.TempDir(), t.TempDir()
	zip := firmwareZip(t, filepath.Join(root, "Firmware.zip"), systemstest.Firmware("", 3))
	first, err := unpack([]systems.SystemFile{zip}, cache)
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(first[0].Path, "marker")
	if err := os.WriteFile(marker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	again, err := unpack([]systems.SystemFile{zip}, cache)
	if _, statErr := os.Stat(marker); err != nil || again[0] != first[0] || statErr != nil {
		t.Errorf("second unpack: got %v, %v; want the first extraction kept", again, err)
	}

	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(zip.Path, later, later); err != nil { // a newer dump at the same path
		t.Fatal(err)
	}
	newer, err := unpack([]systems.SystemFile{zip}, cache)
	if err != nil || newer[0] == first[0] {
		t.Fatalf("newer dump: got %v, %v; want a new extraction", newer, err)
	}
	if _, err := os.Stat(first[0].Path); !os.IsNotExist(err) {
		t.Errorf("older extraction still there: %v", err)
	}
}

func TestUnpackRefusesABrokenZip(t *testing.T) {
	root, cache := t.TempDir(), t.TempDir()
	path := filepath.Join(root, "Firmware.zip")
	if err := os.WriteFile(path, []byte("not a zip"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := systems.SystemFile{System: systems.SwitchID, Kind: systems.SwitchFirmware, Path: path}
	if _, err := unpack([]systems.SystemFile{f}, cache); err == nil {
		t.Error("want an error")
	}
	if n := names(t, cache); !slices.Equal(n, []string{".lock"}) {
		t.Errorf("cache holds %v, want nothing but the lock", n)
	}
}
