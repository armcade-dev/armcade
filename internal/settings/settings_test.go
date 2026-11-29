package settings

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/paths"
)

var eden = config.EmulatorTarget("eden")

func testStore(t *testing.T) config.Store {
	t.Helper()
	return config.Store{Dirs: paths.Dirs{Config: filepath.Join(t.TempDir(), "config")}}
}

func offeredKeys(t *testing.T, target config.Target) []string {
	t.Helper()
	offered, err := Offered(target)
	if err != nil {
		t.Fatal(err)
	}
	return keys(offered)
}

func TestOffered(t *testing.T) {
	if got := offeredKeys(t, config.GlobalTarget); slices.Contains(got, config.RenderScale) ||
		!slices.Contains(got, config.Language) {
		t.Errorf("global: %v; want language, not render_scale (per emulator)", got)
	}
	if got := offeredKeys(t, eden); !slices.Contains(got, config.RenderScale) ||
		!slices.Contains(got, config.SystemFilesDir) {
		t.Errorf("eden: %v; want render_scale and system_files.dir", got)
	}
	if _, err := Offered(config.EmulatorTarget("cemu")); errs.CodeOf(err) != errs.NotFound {
		t.Errorf("unknown emulator: got %v", err)
	}
}

func TestSetValidatesAtTheTarget(t *testing.T) {
	tests := []struct {
		target   config.Target
		key, raw string
		code     string // "" when stored
	}{
		{config.GlobalTarget, config.Language, "es-419", ""},
		{config.GlobalTarget, config.Language, "klingon", errs.SettingInvalid},
		{config.GlobalTarget, config.RenderScale, "2", errs.SettingScope},
		{config.GlobalTarget, "docked_mode", "true", errs.NotFound},
		{eden, config.RenderScale, "2", ""},
		{eden, config.RenderScale, "9", errs.SettingInvalid},
		{eden, config.SystemFilesDir, "", errs.SettingInvalid},
	}
	for _, tt := range tests {
		_, err := Set(testStore(t), tt.target, tt.key, tt.raw)
		if errs.CodeOf(err) != tt.code || (tt.code == "" && err != nil) {
			t.Errorf("%v %s=%q: got %v, want %q", tt.target, tt.key, tt.raw, err, tt.code)
		}
	}
}

func TestGetReportsWhatEachEmulatorTakes(t *testing.T) {
	store := testStore(t)
	if _, err := Set(store, config.GlobalTarget, config.Language, "es-419"); err != nil {
		t.Fatal(err)
	}
	v, err := Get(store, config.GlobalTarget, config.Language)
	if err != nil {
		t.Fatal(err)
	}
	want := []Applied{{Emulator: "eden", Value: "es-419", Exact: true}}
	if v.Value.Value != "es-419" || v.Source != config.Global || !slices.EqualFunc(v.Applied, want, equalApplied) {
		t.Errorf("got %+v", v)
	}
}

func equalApplied(a, b Applied) bool {
	return a.Emulator == b.Emulator && a.Value == b.Value && a.Exact == b.Exact && slices.Equal(a.Systems, b.Systems)
}

func TestValuesHoldWhatIsSetForTheEmulator(t *testing.T) {
	store := testStore(t)
	for _, s := range []struct {
		target     config.Target
		key, value string
	}{
		{config.GlobalTarget, config.Language, "ja"},
		{eden, config.RenderScale, "3"},
	} {
		if _, err := Set(store, s.target, s.key, s.value); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Values(store, emulators.Eden{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[config.Language] != "ja" || got[config.RenderScale] != "3" {
		t.Errorf("got %v", got)
	}
}
