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
	if got := offeredKeys(t, eden); !slices.Contains(got, config.RenderScale) ||
		!slices.Contains(got, config.SystemFilesDir) || !slices.Contains(got, config.Language) {
		t.Errorf("eden: %v", got)
	}
	if _, err := Offered(config.EmulatorTarget("cemu")); errs.CodeOf(err) != errs.NotFound {
		t.Errorf("unknown emulator: got %v", err)
	}
}

func TestSetValidatesWithTheEmulatorsValues(t *testing.T) {
	tests := []struct {
		key, raw string
		code     string // "" when stored
	}{
		{config.Language, "es-419", ""},
		{config.Language, "klingon", errs.SettingInvalid},
		{config.RenderScale, "2", ""},
		{config.RenderScale, "9", errs.SettingInvalid},
		{config.SystemFilesDir, "", errs.SettingInvalid},
		{"docked_mode", "true", errs.NotFound},
	}
	for _, tt := range tests {
		_, err := Set(testStore(t), eden, tt.key, tt.raw)
		if errs.CodeOf(err) != tt.code || (tt.code == "" && err != nil) {
			t.Errorf("%s=%q: got %v, want %q", tt.key, tt.raw, err, tt.code)
		}
	}
}

func TestValuesHoldWhatIsSetForTheEmulator(t *testing.T) {
	store := testStore(t)
	for _, s := range []struct {
		target     config.Target
		key, value string
	}{
		{eden, config.Language, "ja"},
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
