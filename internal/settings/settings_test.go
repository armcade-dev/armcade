package settings

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/emulators"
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
	if _, err := Offered(config.EmulatorTarget("cemu")); errs.CodeOf(err) != errs.CodeNotFound {
		t.Errorf("unknown emulator: got %v", err)
	}
}

func TestSetValidatesWithTheEmulatorsValues(t *testing.T) {
	tests := []struct {
		key, raw string
		code     errs.Code // "" when stored
	}{
		{config.Language, "es-419", ""},
		{config.Language, "klingon", errs.CodeSettingInvalid},
		{config.RenderScale, "2", ""},
		{config.RenderScale, "9", errs.CodeSettingInvalid},
		{config.UpdatesDir, "", errs.CodeSettingInvalid},
		{"docked_mode", "true", errs.CodeNotFound},
	}
	for _, tt := range tests {
		_, err := Set(emulators.Home{Config: t.TempDir()}, eden, tt.key, tt.raw)
		if errs.CodeOf(err) != tt.code || (tt.code == "" && err != nil) {
			t.Errorf("%s=%q: got %v, want %q", tt.key, tt.raw, err, tt.code)
		}
	}
}

func TestSettingsLiveInTheEmulatorsConfig(t *testing.T) {
	home := emulators.Home{Config: t.TempDir()}
	for key, value := range map[string]string{config.Language: "ja", config.RenderScale: "3"} {
		if _, err := Set(home, eden, key, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := Unset(home, eden, config.RenderScale); err != nil {
		t.Fatal(err)
	}
	got, err := All(home, eden)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{config.Language: "ja"}
	for _, v := range got {
		if v.Value != want[v.Key] {
			t.Errorf("%s = %q, want %q", v.Key, v.Value, want[v.Key])
		}
	}
	if v, err := Get(home, eden, config.Language); err != nil || v.Value != "ja" {
		t.Errorf("get: %+v, %v", v, err)
	}
	if _, err := os.Stat(filepath.Join(home.Config, "eden", "qt-config.ini")); err != nil {
		t.Errorf("Eden's config: %v", err)
	}
}

func TestRenderScaleOffersEachEmulatorsOwnMultiples(t *testing.T) {
	tests := []struct {
		emulator, raw string
		ok            bool
	}{
		{"eden", "0.75", true}, {"eden", "1.75", false}, {"eden", "12", false},
		{"dolphin", "12", true}, {"dolphin", "1.5", false},
		{"armsx2", "2.75", true}, {"armsx2", "9", false},
	}
	for _, tt := range tests {
		home := emulators.Home{Config: t.TempDir(), Data: t.TempDir()}
		_, err := Set(home, config.EmulatorTarget(tt.emulator), config.RenderScale, tt.raw)
		if (err == nil) != tt.ok {
			t.Errorf("%s render_scale %s: got %v, want ok=%v", tt.emulator, tt.raw, err, tt.ok)
		}
	}
}

func TestSetDefaultControllerBindsSteamsPad(t *testing.T) {
	for _, emulator := range []string{"eden", "dolphin", "armsx2", "retroarch"} {
		home := emulators.Home{Config: t.TempDir(), Data: t.TempDir()}
		if err := SetDefaultController(home, emulator); err != nil {
			t.Fatal(err)
		}
		if v, err := Get(home, config.EmulatorTarget(emulator), config.Controller); err != nil || v.Value != "steam" {
			t.Errorf("%s: %+v, %v", emulator, v, err)
		}
	}
}

func TestAValueArmcadeHasNoneForReadsAsStoredNotDefault(t *testing.T) {
	home := emulators.Home{Config: t.TempDir(), Data: t.TempDir()}
	dolphin := config.EmulatorTarget("dolphin")
	if _, err := Set(home, dolphin, config.AspectRatio, "16:9"); err != nil {
		t.Fatal(err)
	}
	game := filepath.Join(home.Data, "dolphin-emu", "GameSettings", "GALE01.ini")
	if err := os.MkdirAll(filepath.Dir(game), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(game, []byte("[Video_Settings]\nAspectRatio = 4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	v, err := Get(home, config.GameTarget("dolphin", "gc:GALE01"), config.AspectRatio)
	want := config.Value{Key: config.AspectRatio, Stored: "4", From: config.ScopeGame}
	if err != nil || v.Key != want.Key || v.Value != "" || v.Stored != want.Stored || v.From != want.From {
		t.Errorf("got %+v, %v; want %+v", v, err, want)
	}
}

// A setting of another of the emulator's systems is not one at another level.
func TestASettingOfAnotherSystemIsUnsupported(t *testing.T) {
	home := emulators.Home{Config: t.TempDir(), Data: t.TempDir()}
	for scope, want := range map[config.Scope]errs.Code{
		config.ScopeSystem:   errs.CodeSettingUnsupported, // the GameCube has no Wii Remote
		config.ScopeEmulator: errs.CodeSettingScope,
	} {
		at := config.EmulatorTarget("dolphin")
		if at.Scope = scope; scope == config.ScopeSystem {
			at.System = "gc"
		}
		if _, err := Set(home, at, "wii_controller", "remote"); errs.CodeOf(err) != want {
			t.Errorf("at %s: %v, want %s", scope, err, want)
		}
	}
}

func TestASettingOfSomeGamesIsOfferedToThemAlone(t *testing.T) {
	home := emulators.Home{Config: t.TempDir(), Data: t.TempDir()}
	for _, test := range []struct {
		at   config.Target
		want errs.Code
	}{
		{config.GameTarget("xendroid-plus", "xbox360:41560845"), ""},                          // Blur
		{config.GameTarget("xendroid-plus", "xbox360:4D530AA4"), errs.CodeSettingUnsupported}, // Forza Horizon 2
		{config.GameTarget("xenia-edge", "xbox360:41560845"), errs.CodeSettingUnsupported},    // too slow there
		{config.EmulatorTarget("xendroid-plus"), errs.CodeSettingScope},
	} {
		_, err := Set(home, test.at, "frame_rate", "60")
		if (test.want == "") != (err == nil) || err != nil && errs.CodeOf(err) != test.want {
			t.Errorf("%s %s: %v, want %q", test.at.ID, test.at.Game, err, test.want)
		}
	}
}
