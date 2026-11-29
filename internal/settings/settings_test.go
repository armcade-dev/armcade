package settings

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/errs"
)

var eden = config.EmulatorTarget("eden")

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
		!slices.Contains(got, config.UpdatesDir) || !slices.Contains(got, config.Language) {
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
		{config.UpdatesDir, "", errs.SettingInvalid},
		{"docked_mode", "true", errs.NotFound},
	}
	for _, tt := range tests {
		_, err := Set(t.TempDir(), eden, tt.key, tt.raw)
		if errs.CodeOf(err) != tt.code || (tt.code == "" && err != nil) {
			t.Errorf("%s=%q: got %v, want %q", tt.key, tt.raw, err, tt.code)
		}
	}
}

func TestSettingsLiveInTheEmulatorsConfig(t *testing.T) {
	userConfig := t.TempDir()
	for key, value := range map[string]string{config.Language: "ja", config.RenderScale: "3"} {
		if _, err := Set(userConfig, eden, key, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := Unset(userConfig, eden, config.RenderScale); err != nil {
		t.Fatal(err)
	}
	got, err := All(userConfig, eden)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{config.Language: "ja"}
	for _, v := range got {
		if v.Value != want[v.Key] {
			t.Errorf("%s = %q, want %q", v.Key, v.Value, want[v.Key])
		}
	}
	if v, err := Get(userConfig, eden, config.Language); err != nil || v.Value != "ja" {
		t.Errorf("get: %+v, %v", v, err)
	}
	if _, err := os.Stat(filepath.Join(userConfig, "eden", "qt-config.ini")); err != nil {
		t.Errorf("Eden's config: %v", err)
	}
}
