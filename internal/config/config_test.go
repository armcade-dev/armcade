package config

import (
	"path/filepath"
	"testing"

	"github.com/armcade-dev/armcade/internal/paths"
)

func testStore(t *testing.T) Store {
	t.Helper()
	root := t.TempDir()
	return Store{Dirs: paths.Dirs{Config: filepath.Join(root, "config"), Data: filepath.Join(root, "data")}}
}

func TestLayers(t *testing.T) {
	s := testStore(t)
	eden := EmulatorTarget("eden")
	get := func(target Target) Value {
		t.Helper()
		v, err := s.Get(target, SystemFilesDir)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	set := func(target Target, value string) {
		t.Helper()
		if err := s.Set(target, SystemFilesDir, value); err != nil {
			t.Fatal(err)
		}
	}

	if v := get(eden); v.Source != SourceDefault || v.Value != "" {
		t.Fatalf("nothing set: got %+v", v)
	}
	set(GlobalTarget, "/sd/BIOS")
	if v := get(eden); v.Source != Global || v.Value != "/sd/BIOS" {
		t.Errorf("global only: got %+v", v)
	}
	set(eden, "/sd/switch-keys")
	if v := get(eden); v.Source != Emulator || v.Value != "/sd/switch-keys" {
		t.Errorf("emulator overrides global: got %+v", v)
	}
	if v := get(GlobalTarget); v.Value != "/sd/BIOS" {
		t.Errorf("global unchanged: got %+v", v)
	}
	if err := s.Unset(eden, SystemFilesDir); err != nil {
		t.Fatal(err)
	}
	if v := get(eden); v.Source != Global {
		t.Errorf("after unset the global applies again: got %+v", v)
	}
}
