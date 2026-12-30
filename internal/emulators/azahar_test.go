package emulators

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/armcade-dev/armcade/internal/config"
)

func azaharConfigPath(home Home) string {
	return filepath.Join(home.Config, "azahar-emu", "qt-config.ini")
}

func readText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestAzaharStartsTheGameFullscreen(t *testing.T) {
	cmd := Azahar{}.Command(LaunchRequest{Executable: "/e/azahar", Game: "/g/Mario Kart 7.3ds"})
	if want := []string{"/e/azahar", "-f", "/g/Mario Kart 7.3ds"}; !slices.Equal(cmd.Args, want) {
		t.Errorf("args %q, want %q", cmd.Args, want)
	}
	if want := []string{"DISABLE_AUTO_UPDATES=1"}; !slices.Equal(cmd.Env, want) {
		t.Errorf("env %q, want %q", cmd.Env, want)
	}
}

func TestAzaharPrepareOnAFreshHome(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	if err := (Azahar{}).Prepare(home); err != nil {
		t.Fatal(err)
	}
	path := azaharConfigPath(home)
	got := readText(t, path)
	for _, want := range []string{
		"[UI]\n", "confirmClose\\default=false\nconfirmClose=false\n",
		"pauseWhenInBackground\\default=false\npauseWhenInBackground=false\n",
		"[Miscellaneous]\ncheck_for_update_on_start\\default=false\ncheck_for_update_on_start=false\n",
		"[Renderer]\ngraphics_api\\default=false\ngraphics_api=@Variant(\\0\\0\\0\\x81\\0\\0\\0\\0\\0\\0\\0\\x2)\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("qt-config.ini lacks %q:\n%s", want, got)
		}
	}
	if info, err := os.Stat(filepath.Join(home.Data, "azahar-emu")); err != nil || !info.IsDir() {
		t.Errorf("no data folder: Azahar would ask to migrate Citra's data (%v)", err)
	}

	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if err := (Azahar{}).Prepare(home); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(path); !info.ModTime().Equal(old) {
		t.Errorf("a second Prepare rewrote qt-config.ini")
	}
}

func TestAzaharPrepareKeepsTheUsersRenderer(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	writeFile(t, azaharConfigPath(home), "[Renderer]\ngraphics_api\\default=false\ngraphics_api=1\n")
	if err := (Azahar{}).Prepare(home); err != nil {
		t.Fatal(err)
	}
	got := readText(t, azaharConfigPath(home))
	if !strings.Contains(got, "graphics_api=1\n") || strings.Contains(got, "graphics_api=2") {
		t.Errorf("the user's OpenGL was replaced:\n%s", got)
	}
}

func TestAzaharSettings(t *testing.T) {
	tests := []struct {
		setting, value, section string
		lines                   []string
	}{
		{config.RenderScale, "3", "Renderer", []string{`resolution_factor\default=false`, "resolution_factor=3"}},
		{config.RenderScale, "16", "Renderer", []string{`resolution_factor\default=false`, "resolution_factor=16"}},
		{config.Region, "europe", "System",
			[]string{`region_value\default=false`, `region_value=@Variant(\0\0\0\x81\0\0\0\0\0\0\0\x2)`}},
		{config.Region, "taiwan", "System",
			[]string{`region_value\default=false`, `region_value=@Variant(\0\0\0\x81\0\0\0\0\0\0\0\x6)`}},
		{config.AsyncShaders, "on", "Renderer",
			[]string{`async_shader_compilation\default=false`, "async_shader_compilation=true"}},
		{"graphics_api", "opengl", "Renderer",
			[]string{`graphics_api\default=false`, `graphics_api=@Variant(\0\0\0\x81\0\0\0\0\0\0\0\x1)`}},
		{"graphics_api", "vulkan", "Renderer",
			[]string{`graphics_api\default=false`, `graphics_api=@Variant(\0\0\0\x81\0\0\0\0\0\0\0\x2)`}},
		{"screen_layout", "side", "Layout",
			[]string{`layout_option\default=false`, `layout_option=@Variant(\0\0\0\x84\0\0\0\0\0\0\0\x3)`}},
		{"screen_layout", "hybrid", "Layout",
			[]string{`layout_option\default=false`, `layout_option=@Variant(\0\0\0\x84\0\0\0\0\0\0\0\x5)`}},
	}
	for _, tt := range tests {
		home := Home{Config: t.TempDir(), Data: t.TempDir()}
		if err := (Azahar{}).ApplySettings(home, Place{}, map[string]string{tt.setting: tt.value}); err != nil {
			t.Fatal(err)
		}
		want := "[" + tt.section + "]\n" + strings.Join(tt.lines, "\n") + "\n"
		if got := readText(t, azaharConfigPath(home)); got != want {
			t.Errorf("%s %s:\n%s\nwant\n%s", tt.setting, tt.value, got, want)
		}
		if got, err := (Azahar{}).ReadSettings(home, Place{}); err != nil ||
			!maps.Equal(got, map[string]string{tt.setting: tt.value}) {
			t.Errorf("%s %s read back %v, %v", tt.setting, tt.value, got, err)
		}
		if err := (Azahar{}).ApplySettings(home, Place{}, map[string]string{tt.setting: ""}); err != nil {
			t.Fatal(err)
		}
		if got := readText(t, azaharConfigPath(home)); got != "["+tt.section+"]\n" {
			t.Errorf("%s unset left:\n%s", tt.setting, got)
		}
	}
}

func TestAzaharDeclaresItsSettings(t *testing.T) {
	got := map[string]config.Setting{}
	for _, s := range (Azahar{}).Settings() {
		got[s.Key] = s
	}
	want := []string{"async_shaders", "controller", "graphics_api", "region", "render_scale", "screen_layout", "updates.dir",
		"vsync"}
	if keys := slices.Sorted(maps.Keys(got)); !slices.Equal(keys, want) {
		t.Fatalf("settings %v, want %v", keys, want)
	}
	scales := got[config.RenderScale]
	if len(scales.Options) != 16 || scales.Options[0] != "1" || scales.Options[15] != "16" || scales.Default != "1" {
		t.Errorf("render_scale: %+v", scales)
	}
	if api := got["graphics_api"]; api.Default != "vulkan" || !slices.Equal(api.Scopes, []config.Scope{config.ScopeEmulator}) {
		t.Errorf("graphics_api: %+v", api)
	}
	layout := got["screen_layout"]
	if !slices.Equal(layout.Options, []string{"default", "single", "large", "side", "hybrid"}) ||
		layout.Default != "default" {
		t.Errorf("screen_layout: %+v", layout)
	}
	if region := got[config.Region]; region.Default != "" || len(region.Options) != 7 {
		t.Errorf("region: %+v", region)
	}
}

func TestAzaharDefaultCompanionReadsAsDefault(t *testing.T) {
	home := Home{Config: t.TempDir()}
	writeFile(t, azaharConfigPath(home), "[Renderer]\nresolution_factor\\default=true\nresolution_factor=4\n"+
		"graphics_api\\default=true\ngraphics_api=1\n\n[System]\nregion_value\\default=true\nregion_value=-1\n")
	got, err := (Azahar{}).ReadSettings(home, Place{})
	if want := map[string]string{config.RenderScale: "1", "graphics_api": "vulkan"}; err != nil ||
		!maps.Equal(got, want) {
		t.Errorf("got %v, %v; want %v (region auto reads unset)", got, err, want)
	}
	if got, err := (Azahar{}).ReadSettings(Home{Config: t.TempDir()}, Place{}); err != nil || len(got) != 0 {
		t.Errorf("no config: got %v, %v", got, err)
	}
}

func TestAzaharGameSettings(t *testing.T) {
	home := Home{Config: t.TempDir()}
	mk7 := Place{Game: "n3ds:0004000000030800"}
	game := filepath.Join(home.Config, "azahar-emu", "custom", "0004000000030800.ini")
	// What Azahar writes for a game it boots: every key, following its own config.
	writeFile(t, game, "[System]\nregion_value\\use_global=true\nregion_value\\default=true\nregion_value=-1\n")
	if err := (Azahar{}).ApplySettings(home, mk7, map[string]string{config.RenderScale: "3"}); err != nil {
		t.Fatal(err)
	}
	data := readText(t, game)
	for _, want := range []string{`resolution_factor\use_global=false`, `resolution_factor\default=false`,
		"resolution_factor=3"} {
		if !strings.Contains(data, want) {
			t.Errorf("%s lacks %s:\n%s", game, want, data)
		}
	}
	if got, err := (Azahar{}).ReadSettings(home, mk7); err != nil ||
		!maps.Equal(got, map[string]string{config.RenderScale: "3"}) {
		t.Errorf("the game's own: got %v, %v; want only render_scale", got, err)
	}
	if own, _ := (Azahar{}).ReadSettings(home, Place{}); len(own) != 0 {
		t.Errorf("Azahar's own config was touched: %v", own)
	}
	for _, bad := range []string{"n3ds:../../x", "n3ds:0004000000030800/..", "switch:0100F2C0115B6000", "n3ds:"} {
		if err := (Azahar{}).ApplySettings(home, Place{Game: bad}, map[string]string{config.RenderScale: "2"}); err == nil {
			t.Errorf("%q: no error", bad)
		}
		if _, err := (Azahar{}).ReadSettings(home, Place{Game: bad}); err == nil {
			t.Errorf("%q: no error reading", bad)
		}
	}
}

func TestAzaharControllerUsesTheCurrentProfile(t *testing.T) {
	home := Home{Config: t.TempDir()}
	path := azaharConfigPath(home)
	writeFile(t, path, "[Controls]\nprofile\\default=false\nprofile=1\nprofiles\\1\\name=Default\n"+
		"profiles\\1\\button_a=\"engine:keyboard,code:65\"\nprofiles\\2\\name=Mine\n"+
		"profiles\\2\\button_a\\default=true\nprofiles\\2\\button_a=\"engine:keyboard,code:65\"\n"+
		"profiles\\2\\button_debug=\"engine:keyboard,code:79\"\nprofiles\\size=2\n")
	if err := (Azahar{}).ApplySettings(home, Place{}, map[string]string{config.Controller: "steam"}); err != nil {
		t.Fatal(err)
	}
	data := readText(t, path)
	for _, want := range []string{
		"profiles\\2\\button_a\\default=false\nprofiles\\2\\button_a=\"engine:sdl,api:controller,maptype:all,button:1\"\n",
		"profiles\\2\\button_zl=\"engine:sdl,api:controller,maptype:all,axis:4,direction:+,threshold:0.5\"\n",
		"profiles\\2\\circle_pad=\"engine:sdl,api:controller,maptype:all,axis_x:0,axis_y:1,deadzone:0.1\"\n",
		"profiles\\2\\c_stick=\"engine:sdl,api:controller,maptype:all,axis_x:2,axis_y:3,deadzone:0.1\"\n",
		"profiles\\1\\button_a=\"engine:keyboard,code:65\"\n", "profiles\\size=2\n",
	} {
		if !strings.Contains(data, want) {
			t.Errorf("lacks %q:\n%s", want, data)
		}
	}
	if got, _ := (Azahar{}).ReadSettings(home, Place{}); got[config.Controller] != "steam" {
		t.Errorf("read %v, want controller steam", got)
	}
	if err := (Azahar{}).ApplySettings(home, Place{}, map[string]string{config.Controller: ""}); err != nil {
		t.Fatal(err)
	}
	data = readText(t, path)
	want := "[Controls]\nprofile\\default=false\nprofile=1\nprofiles\\1\\name=Default\n" +
		"profiles\\1\\button_a=\"engine:keyboard,code:65\"\nprofiles\\2\\name=Mine\n" +
		"profiles\\2\\button_debug=\"engine:keyboard,code:79\"\nprofiles\\size=2\n"
	if data != want {
		t.Errorf("unset:\n%s\nwant\n%s", data, want)
	}
	if got, _ := (Azahar{}).ReadSettings(home, Place{}); got[config.Controller] != "" {
		t.Errorf("read %v after unset", got)
	}
}

func TestAzaharControllerCreatesTheFirstProfile(t *testing.T) {
	home := Home{Config: t.TempDir()}
	if err := (Azahar{}).ApplySettings(home, Place{}, map[string]string{config.Controller: "steam"}); err != nil {
		t.Fatal(err)
	}
	data := readText(t, azaharConfigPath(home))
	for _, want := range []string{"profile=0\n", "profiles\\size=1\n", "profiles\\1\\name=Default\n",
		"profiles\\1\\button_home=\"engine:sdl,api:controller,maptype:all,button:5\"\n"} {
		if !strings.Contains(data, want) {
			t.Errorf("lacks %q:\n%s", want, data)
		}
	}
	for _, left := range []string{"button_debug", "button_gpio14", "button_power"} {
		if strings.Contains(data, left) {
			t.Errorf("wrote %s:\n%s", left, data)
		}
	}
	if got, _ := (Azahar{}).ReadSettings(home, Place{}); got[config.Controller] != "steam" {
		t.Errorf("read %v", got)
	}
}

func TestAzaharSteamPadMapIsPinned(t *testing.T) {
	home := Home{Config: t.TempDir()}
	if err := (Azahar{}).ApplySettings(home, Place{}, map[string]string{config.Controller: "steam"}); err != nil {
		t.Fatal(err)
	}
	data := readText(t, azaharConfigPath(home))
	const pad = "engine:sdl,api:controller,maptype:all"
	want := map[string]string{
		"button_a": pad + ",button:1", "button_b": pad + ",button:0", "button_x": pad + ",button:3",
		"button_y": pad + ",button:2", "button_l": pad + ",button:9", "button_r": pad + ",button:10",
		"button_start": pad + ",button:6", "button_select": pad + ",button:4", "button_home": pad + ",button:5",
		"button_up": pad + ",button:11", "button_down": pad + ",button:12", "button_left": pad + ",button:13",
		"button_right": pad + ",button:14",
		"button_zl":    pad + ",axis:4,direction:+,threshold:0.5",
		"button_zr":    pad + ",axis:5,direction:+,threshold:0.5",
		"circle_pad":   pad + ",axis_x:0,axis_y:1,deadzone:0.1",
		"c_stick":      pad + ",axis_x:2,axis_y:3,deadzone:0.1",
	}
	if len(want) != 17 {
		t.Fatalf("test lists %d inputs, want 17", len(want))
	}
	for input, value := range want {
		line := "profiles\\1\\" + input + "\\default=false\nprofiles\\1\\" + input + "=\"" + value + "\"\n"
		if !strings.Contains(data, line) {
			t.Errorf("lacks %q:\n%s", line, data)
		}
	}
	if got := strings.Count(data, "\\default=false\n"); got != 17 {
		t.Errorf("%d inputs written, want 17:\n%s", got, data)
	}
}

func TestAzaharControllerProfilePastTheSizeFallsBackToTheFirst(t *testing.T) {
	home := Home{Config: t.TempDir()}
	writeFile(t, azaharConfigPath(home), "[Controls]\nprofile\\default=false\nprofile=3\nprofiles\\1\\name=Default\n"+
		"profiles\\2\\name=Mine\nprofiles\\size=2\n")
	if err := (Azahar{}).ApplySettings(home, Place{}, map[string]string{config.Controller: "steam"}); err != nil {
		t.Fatal(err)
	}
	data := readText(t, azaharConfigPath(home))
	if !strings.Contains(data, "profiles\\1\\button_a=\"engine:sdl,api:controller,maptype:all,button:1\"\n") ||
		strings.Contains(data, "profiles\\4\\") {
		t.Errorf("wrote outside profile 1:\n%s", data)
	}
	if got, _ := (Azahar{}).ReadSettings(home, Place{}); got[config.Controller] != "steam" {
		t.Errorf("read %v, want controller steam", got)
	}
}

// Azahar keeps its integers as QVariants: they read as the values they hold, as Azahar wrote them.
func TestAzaharReadsItsOwnVariants(t *testing.T) {
	home := Home{Config: t.TempDir()}
	writeFile(t, azaharConfigPath(home), "[Layout]\nlayout_option\\default=false\n"+
		`layout_option=@Variant(\0\0\0\x84\0\0\0\0\0\0\0\x5)`+"\n\n[Renderer]\ngraphics_api\\default=false\n"+
		`graphics_api=@Variant(\0\0\0\x81\0\0\0\0\0\0\0\x2)`+"\n\n[System]\nregion_value\\default=false\n"+
		`region_value=@Variant(\0\0\0\x81\xff\xff\xff\xff\xff\xff\xff\xff)`+"\n")
	got, err := (Azahar{}).ReadSettings(home, Place{})
	want := map[string]string{"screen_layout": "hybrid", "graphics_api": "vulkan", config.StoredKey(config.Region): "-1"}
	if err != nil || !maps.Equal(got, want) {
		t.Errorf("got %v, %v; want %v", got, err, want)
	}
}

func TestAzaharInstallDefaults(t *testing.T) {
	want := map[string]string{config.RenderScale: "3", "screen_layout": "side", config.VSync: "off"}
	if got, err := (Azahar{}).InstallDefaults(Home{Config: t.TempDir()}); err != nil || !maps.Equal(got, want) {
		t.Errorf("fresh home: got %v, %v; want %v", got, err, want)
	}
	home := Home{Config: t.TempDir()}
	writeFile(t, azaharConfigPath(home), "[Layout]\nlayout_option\\default=true\nlayout_option=0\n\n"+
		"[Renderer]\nresolution_factor\\default=false\nresolution_factor=2\n")
	if got, err := (Azahar{}).InstallDefaults(home); err != nil ||
		!maps.Equal(got, map[string]string{"screen_layout": "side", config.VSync: "off"}) {
		t.Errorf("chosen scale, default layout: got %v, %v", got, err)
	}
	writeFile(t, azaharConfigPath(home), "[Layout]\nlayout_option\\default=false\n"+
		`layout_option=@Variant(\0\0\0\x84\0\0\0\0\0\0\0\x5)`+"\n")
	if got, err := (Azahar{}).InstallDefaults(home); err != nil ||
		!maps.Equal(got, map[string]string{config.RenderScale: "3", config.VSync: "off"}) {
		t.Errorf("chosen layout: got %v, %v", got, err)
	}
}
