package config

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/paths"
)

func testStore(t *testing.T) Store {
	t.Helper()
	root := t.TempDir()
	return Store{Dirs: paths.Dirs{Config: filepath.Join(root, "config"), Data: filepath.Join(root, "data")}}
}

func get(t *testing.T, s Store, target Target) Value {
	t.Helper()
	v, err := s.Get(target, SystemFilesDir)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestLayers(t *testing.T) {
	s := testStore(t)
	eden := EmulatorTarget("eden")
	if v := get(t, s, eden); v.Source != SourceDefault || v.Value != "" {
		t.Fatalf("nothing set: got %+v", v)
	}

	mustSet(t, s, GlobalTarget, "/sd/BIOS")
	if v := get(t, s, eden); v.Source != Global || v.Value != "/sd/BIOS" {
		t.Errorf("global only: got %+v", v)
	}

	mustSet(t, s, eden, "/sd/switch-keys")
	if v := get(t, s, eden); v.Source != Emulator || v.Value != "/sd/switch-keys" {
		t.Errorf("emulator overrides global: got %+v", v)
	}
	if v := get(t, s, GlobalTarget); v.Value != "/sd/BIOS" {
		t.Errorf("global unchanged: got %+v", v)
	}

	if err := s.Unset(eden, SystemFilesDir); err != nil {
		t.Fatal(err)
	}
	if v := get(t, s, eden); v.Source != Global {
		t.Errorf("after unset the global applies again: got %+v", v)
	}
}

func mustSet(t *testing.T, s Store, target Target, value string) {
	t.Helper()
	if _, err := s.Set(target, SystemFilesDir, value); err != nil {
		t.Fatal(err)
	}
}

func TestSetMakesPathsAbsolute(t *testing.T) {
	s := testStore(t)
	t.Chdir(t.TempDir())
	v, err := s.Set(GlobalTarget, SystemFilesDir, "BIOS")
	if err != nil || !filepath.IsAbs(v.Value) || filepath.Base(v.Value) != "BIOS" {
		t.Errorf("got %+v, %v", v, err)
	}
}

func TestSetErrors(t *testing.T) {
	tests := map[string]struct {
		key, value string
		code       string
	}{
		"unknown key":   {"nope", "x", errs.NotFound},
		"empty path":    {SystemFilesDir, "", errs.SettingInvalid},
		"unknown value": {Language, "klingon", errs.SettingInvalid},
		"wrong scope":   {RenderScale, "2", errs.SettingScope},
	}
	for name, tt := range tests {
		if _, err := testStore(t).Set(GlobalTarget, tt.key, tt.value); errs.CodeOf(err) != tt.code {
			t.Errorf("%s: got %v, want %s", name, err, tt.code)
		}
	}
}

func TestAllListsTheSettingsOfAScope(t *testing.T) {
	values, err := testStore(t).All(GlobalTarget)
	if err != nil || slices.ContainsFunc(values, func(v Value) bool { return v.Key == RenderScale }) ||
		!slices.ContainsFunc(values, func(v Value) bool { return v.Key == Language }) {
		t.Errorf("global: got %+v, %v; want language and not render_scale (per emulator)", values, err)
	}
}

func TestValuesResolveEveryLayer(t *testing.T) {
	s := testStore(t)
	mustSet(t, s, GlobalTarget, "/sd/BIOS")
	if _, err := s.Set(EmulatorTarget("eden"), UpdatesDir, "/sd/updates"); err != nil {
		t.Fatal(err)
	}
	got, err := s.Values("eden")
	if err != nil {
		t.Fatal(err)
	}
	if got[SystemFilesDir] != "/sd/BIOS" || got[UpdatesDir] != "/sd/updates" || len(got) != len(Specs()) {
		t.Errorf("got %v", got)
	}
}
