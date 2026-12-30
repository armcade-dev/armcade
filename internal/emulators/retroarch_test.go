package emulators

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/platform"
)

func retroarchHome(t *testing.T) Home {
	t.Helper()
	return Home{Config: t.TempDir(), Data: "/data"}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestRetroArchStartsAGameWithItsCoreOnArmcadesConfig(t *testing.T) {
	home := Home{Config: "/cfg"}
	cmd := RetroArch{}.Command(LaunchRequest{Executable: "/e/AppRun", Home: home,
		Core: "/e/cores/snes9x-2026-12-04-aarch64/snes9x_libretro.so", Game: "/roms/smw.sfc"})
	want := []string{"/e/AppRun", "--config", "/cfg/retroarch/armcade/base.cfg",
		"--appendconfig", "/cfg/retroarch/armcade/armcade.cfg",
		"-L", "/e/cores/snes9x-2026-12-04-aarch64/snes9x_libretro.so", "/roms/smw.sfc"}
	if !slices.Equal(cmd.Args, want) || !slices.Equal(cmd.Env, []string{"DISABLE_AUTO_UPDATES=1"}) {
		t.Errorf("command %+v", cmd)
	}
	if menu := (RetroArch{}).Command(LaunchRequest{Executable: "/e/AppRun", Home: home}); !slices.Equal(menu.Args, want[:5]) {
		t.Errorf("without a core, its menu: %+v", menu)
	}
}

func TestRetroArchPrepareSeedsBaseAndPinsArmcadesKeys(t *testing.T) {
	home := retroarchHome(t)
	root := filepath.Join(home.Config, "retroarch")
	if err := (RetroArch{}).Prepare(home); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, retroarchBaseCfg(home)); got != "video_driver = \"glcore\"\nmenu_driver = \"ozone\"\n"+
		"aspect_ratio_index = \"22\"\nvideo_scale_integer = \"false\"\nvideo_smooth = \"false\"\nvideo_vsync = \"true\"\n" {
		t.Errorf("base.cfg %q", got)
	}
	want := `assets_directory = "/data/retroarch/assets"
auto_overrides_enable = "true"
auto_shaders_enable = "true"
config_save_on_exit = "true"
game_specific_options = "true"
global_core_options = "false"
input_menu_toggle_gamepad_combo = "4"
libretro_info_path = "/data/retroarch/info"
menu_show_core_updater = "false"
menu_show_online_updater = "false"
notification_show_config_override_load = "false"
pause_nonactive = "false"
quit_press_twice = "false"
rgui_config_directory = "` + root + `/config"
rgui_show_start_screen = "false"
savefile_directory = "` + root + `/saves"
savestate_directory = "` + root + `/states"
system_directory = "` + root + `/system"
video_fullscreen = "true"
video_shader_dir = "/data/retroarch/shaders"
video_shader_enable = "true"
`
	if got := readFile(t, retroarchArmcadeCfg(home)); got != want {
		t.Errorf("armcade.cfg:\n%s\nwant:\n%s", got, want)
	}
	for _, name := range []string{"armcade/base.cfg", "armcade/armcade.cfg"} { // they hold the RetroAchievements token
		if info, err := os.Stat(filepath.Join(root, name)); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v, %v", name, info.Mode(), err)
		}
	}
	for _, dir := range []string{"system", "saves", "states", "config"} {
		if info, err := os.Stat(filepath.Join(root, dir)); err != nil || !info.IsDir() {
			t.Errorf("%s folder: %v", dir, err)
		}
	}
}

// The buildbot's info.zip knows no core of another origin: Prepare gives RetroArch the .info such a core brings,
// again after info/ is unpacked anew, and never creates info/, which would pass for the resource.
func TestRetroArchPrepareCopiesTheInfoACoreBrings(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	s := CoresOf(RetroArch{}, home, platform.Current())
	if _, err := s.Install("hakux-lr", bytes.NewReader(coreTar(s.Arch)), "0.39.1"); err != nil {
		t.Fatal(err)
	}
	info := filepath.Join(home.Data, "retroarch", "info")
	prepare := func() {
		t.Helper()
		if err := (RetroArch{}).Prepare(home); err != nil {
			t.Fatal(err)
		}
	}
	prepare()
	if exists(info) {
		t.Fatal("info/ created before its resource is installed")
	}
	for _, held := range []string{"", "an older one"} { // unpacked anew, then a copy of another version
		if err := os.MkdirAll(info, 0o755); err != nil {
			t.Fatal(err)
		}
		if held != "" {
			if err := os.WriteFile(filepath.Join(info, "hakux-lr_libretro.info"), []byte(held), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		prepare()
		if got := readFile(t, filepath.Join(info, "hakux-lr_libretro.info")); got != "corename" {
			t.Errorf("info/ holding %q: its .info is %q", held, got)
		}
		if err := os.RemoveAll(info); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRetroArchPrepareWritesOnlyWhatChanged(t *testing.T) {
	home := retroarchHome(t)
	if err := (RetroArch{}).Prepare(home); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	for _, path := range []string{retroarchBaseCfg(home), retroarchArmcadeCfg(home)} {
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if err := (RetroArch{}).Prepare(home); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{retroarchBaseCfg(home), retroarchArmcadeCfg(home)} {
		if info, _ := os.Stat(path); !info.ModTime().Equal(old) {
			t.Errorf("second Prepare rewrote %s", path)
		}
	}
}

func TestRetroArchPrepareKeepsWhatItDoesNotPin(t *testing.T) {
	home := retroarchHome(t)
	base := "video_driver = \"vulkan\"\nmenu_driver = \"xmb\"\npause_nonactive = \"true\"\nvideo_smooth = \"true\"\n"
	armcade := "# mine\npause_nonactive = \"true\"\naudio_volume = \"-3.0\"\nvideo_fullscreen=false\n"
	for path, content := range map[string]string{retroarchBaseCfg(home): base, retroarchArmcadeCfg(home): armcade} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := (RetroArch{}).Prepare(home); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, retroarchBaseCfg(home)); got != base+
		"aspect_ratio_index = \"22\"\nvideo_scale_integer = \"false\"\nvideo_vsync = \"true\"\n" {
		t.Errorf("base.cfg is RetroArch's to write, got %q", got)
	}
	got := readFile(t, retroarchArmcadeCfg(home))
	wantStart := "# mine\npause_nonactive = \"false\"\naudio_volume = \"-3.0\"\nvideo_fullscreen = \"true\"\n"
	if !strings.HasPrefix(got, wantStart) || strings.Count(got, "pause_nonactive") != 1 {
		t.Errorf("armcade.cfg:\n%s", got)
	}
}

func TestRetroArchControllerRoundTrip(t *testing.T) {
	home := retroarchHome(t)
	ra := RetroArch{}
	read := func() string {
		t.Helper()
		values, err := ra.ReadSettings(home, Place{})
		if err != nil {
			t.Fatal(err)
		}
		return values[config.Controller]
	}
	if got := read(); got != "" {
		t.Errorf("controller before %q", got)
	}
	if err := ra.ApplySettings(home, Place{}, map[string]string{config.Controller: "steam"}); err != nil {
		t.Fatal(err)
	}
	cfg := readFile(t, retroarchArmcadeCfg(home))
	for _, line := range []string{`input_joypad_driver = "sdl2"`, `input_autodetect_enable = "false"`,
		`input_player1_b_btn = "0"`, `input_player1_start_btn = "6"`, `input_player1_r2_axis = "+5"`,
		`input_player1_l_y_minus_axis = "-1"`} {
		if !strings.Contains(cfg, line+"\n") {
			t.Errorf("armcade.cfg lacks %s:\n%s", line, cfg)
		}
	}
	if n := strings.Count(cfg, "\n"); n != len(retroarchSteamPad) || n != 26 {
		t.Errorf("%d lines for %d keys", n, len(retroarchSteamPad))
	}
	if got := read(); got != "steam" {
		t.Errorf("controller set %q", got)
	}
	if err := ra.Prepare(home); err != nil { // pins its keys beside the pad's
		t.Fatal(err)
	}
	if got := read(); got != "steam" {
		t.Errorf("controller after Prepare %q", got)
	}

	// RetroArch saved the appended binds into base.cfg when it exited.
	saved := "video_driver = \"glcore\"\ninput_player1_b_btn = \"0\"\ninput_joypad_driver = \"sdl2\"\n"
	if err := os.WriteFile(retroarchBaseCfg(home), []byte(saved), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ra.ApplySettings(home, Place{}, map[string]string{config.Controller: ""}); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != "" {
		t.Errorf("controller unset %q", got)
	}
	cfg = readFile(t, retroarchArmcadeCfg(home))
	if strings.Contains(cfg, "input_") && !strings.Contains(cfg, "input_menu_toggle_gamepad_combo") ||
		strings.Count(cfg, "input_") != 1 || !strings.Contains(cfg, "pause_nonactive") {
		t.Errorf("unset left binds or took pinned keys:\n%s", cfg)
	}
	if got := readFile(t, retroarchBaseCfg(home)); got != "video_driver = \"glcore\"\n" {
		t.Errorf("base.cfg after unset %q", got)
	}
}

func TestRetroArchPadReadsAsSteamOnlyWithEveryBind(t *testing.T) {
	home := retroarchHome(t)
	ra := RetroArch{}
	if err := ra.ApplySettings(home, Place{}, map[string]string{config.Controller: "steam"}); err != nil {
		t.Fatal(err)
	}
	err := editRetroarchCfg(retroarchArmcadeCfg(home), func(f *retroarchCfg) { f.set("input_player1_a_btn", "5") })
	if err != nil {
		t.Fatal(err)
	}
	if values, err := ra.ReadSettings(home, Place{}); err != nil || values[config.Controller] != "" {
		t.Errorf("controller %q, %v", values[config.Controller], err)
	}
}

func TestRetroArchCfgEditsInPlace(t *testing.T) {
	f := parseRetroarchCfg([]byte("# comment\na = \"1\"\n\nb=2\nc = \"x = y\"\n"))
	for key, want := range map[string]string{"a": "1", "b": "2", "c": "x = y"} {
		if got, ok := f.get(key); !ok || got != want {
			t.Errorf("%s = %q, %v", key, got, ok)
		}
	}
	if _, ok := f.get("comment"); ok {
		t.Error("a comment read as a key")
	}
	f.set("b", "3")
	f.set("d", "4")
	f.delete("a")
	if got, want := string(f.bytes()), "# comment\n\nb = \"3\"\nc = \"x = y\"\nd = \"4\"\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestRetroArchAchievementsRoundTrip(t *testing.T) {
	home := retroarchHome(t)
	r := RetroArch{}
	if s, err := r.ReadAchievements(home); err != nil || s.Account != (Achievements{}) || s.Enabled || !s.Hardcore {
		t.Errorf("before: %+v, %v (hardcore is RetroArch's default)", s, err)
	}
	ana := Achievements{User: "ana", Token: "tok"}
	if err := r.SetAchievements(home, ana); err != nil {
		t.Fatal(err)
	}
	if s, _ := r.ReadAchievements(home); s.Account != ana || !s.Enabled {
		t.Errorf("signed in: %+v", s)
	}
	cfg := retroarchArmcadeCfg(home)
	if info, err := os.Stat(cfg); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("armcade.cfg holds the token: %v, %v", info, err)
	}
	// RetroArch saved the appended account into base.cfg, and the user turned hardcore off in its menu.
	base := "cheevos_username = \"ana\"\ncheevos_token = \"tok\"\ncheevos_hardcore_mode_enable = \"false\"\n"
	if err := os.WriteFile(retroarchBaseCfg(home), []byte(base), 0o600); err != nil {
		t.Fatal(err)
	}
	if s, _ := r.ReadAchievements(home); s.Hardcore {
		t.Errorf("hardcore off in base.cfg: %+v", s)
	}
	if err := r.SetAchievements(home, Achievements{}); err != nil {
		t.Fatal(err)
	}
	if s, _ := r.ReadAchievements(home); s.Account != (Achievements{}) || s.Enabled {
		t.Errorf("signed out: %+v", s)
	}
	if got := readFile(t, retroarchBaseCfg(home)); strings.Contains(got, "tok") || !strings.Contains(got, "hardcore") {
		t.Errorf("base.cfg after signing out: %q", got)
	}
}

func TestRetroArchWritesACoresSettingsAsItsOptions(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	at := Place{Core: "swanstation"}
	file := filepath.Join(home.Config, "retroarch", "config", "SwanStation", "SwanStation.opt")
	if err := (RetroArch{}).ApplySettings(home, at, map[string]string{"render_scale": "4", "widescreen": "on"}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(file)
	want := "swanstation_GPU_ResolutionScale = \"4\"\nswanstation_Display_AspectRatio = \"16:9\"\n" +
		"swanstation_GPU_WidescreenHack = \"true\"\n"
	if string(data) != want {
		t.Errorf("%s:\n%s\nwant:\n%s", file, data, want)
	}
	got, err := RetroArch{}.ReadSettings(home, at)
	if err != nil || !maps.Equal(got, map[string]string{"render_scale": "4", "widescreen": "on"}) {
		t.Errorf("read back: %v, %v", got, err)
	}
	// Off drops the 16:9 picture on: SwanStation's default applies again.
	if err := (RetroArch{}).ApplySettings(home, at, map[string]string{"widescreen": "off", "render_scale": ""}); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(file); string(data) != "swanstation_GPU_WidescreenHack = \"false\"\n" {
		t.Errorf("off and unset:\n%s", data)
	}
	if got, _ := (RetroArch{}).ReadSettings(home, Place{}); got["widescreen"] != "" {
		t.Errorf("RetroArch's own settings hold no core's: %v", got)
	}
	// A picture shape chosen in the core's menu is the user's: widescreen off leaves it.
	opt := "swanstation_Display_AspectRatio = \"4:3\"\nswanstation_GPU_WidescreenHack = \"true\"\n"
	if err := os.WriteFile(file, []byte(opt), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := (RetroArch{}).ApplySettings(home, at, map[string]string{"widescreen": "off"}); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(file); string(data) !=
		"swanstation_Display_AspectRatio = \"4:3\"\nswanstation_GPU_WidescreenHack = \"false\"\n" {
		t.Errorf("off over the menu's 4:3:\n%s", data)
	}
}

func TestRetroArchMapsRenderScalesToEachCoresOwnValues(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	for core, want := range map[string]string{
		"flycast":          "Flycast/Flycast.opt:reicast_internal_resolution = \"1280x960\"\n",
		"mupen64plus_next": "Mupen64Plus-Next/Mupen64Plus-Next.opt:mupen64plus-EnableNativeResFactor = \"2\"\n",
		"hakux-lr":         "hakuX-lr/hakuX-lr.opt:hakux_render_scale = \"2\"\n",
	} {
		if err := (RetroArch{}).ApplySettings(home, Place{Core: core}, map[string]string{"render_scale": "2"}); err != nil {
			t.Fatal(err)
		}
		name, line, _ := strings.Cut(want, ":")
		if data, _ := os.ReadFile(filepath.Join(home.Config, "retroarch", "config", name)); string(data) != line {
			t.Errorf("%s: got %q, want %q", core, data, line)
		}
	}
	// A core without options armcade knows has none to write.
	if err := (RetroArch{}).ApplySettings(home, Place{Core: "snes9x"}, map[string]string{"render_scale": "2"}); err != nil {
		t.Error(err)
	}
}

func TestRetroArchReadsACoresOwnValueAsStoredAndItsDefaultsAsUnset(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	file := filepath.Join(home.Config, "retroarch", "config", "Mupen64Plus-Next", "Mupen64Plus-Next.opt")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	// As RetroArch saves it when the core unloads: the factor at its default, a picture shape armcade has no value for.
	opt := "mupen64plus-EnableNativeResFactor = \"0\"\nmupen64plus-aspect = \"16:9\"\n"
	if err := os.WriteFile(file, []byte(opt), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := RetroArch{}.ReadSettings(home, Place{Core: "mupen64plus_next"})
	if want := map[string]string{config.StoredKey(config.Widescreen): "16:9"}; err != nil || !maps.Equal(got, want) {
		t.Errorf("read %v, %v; want %v", got, err, want)
	}
}

// hakuX-lr's language, video region and screen format: each value its own option's, and its "auto", what the core
// writes by default, unset.
func TestRetroArchWritesHakuXsConsoleSettings(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	at := Place{Core: "hakux-lr"}
	file := filepath.Join(home.Config, "retroarch", "config", "hakuX-lr", "hakuX-lr.opt")
	set := map[string]string{"language": "es-ES", "region": "europe", "screen_format": "16:9"}
	if err := (RetroArch{}).ApplySettings(home, at, set); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(file)
	for _, line := range []string{"hakux_language = \"spanish\"\n", "hakux_video_region = \"pal\"\n",
		"hakux_screen_format = \"widescreen\"\n"} {
		if !strings.Contains(string(data), line) {
			t.Errorf("%s lacks %q:\n%s", file, line, data)
		}
	}
	if got, err := (RetroArch{}).ReadSettings(home, at); err != nil || !maps.Equal(got, set) {
		t.Errorf("read back %v, %v; want %v", got, err, set)
	}
	// As RetroArch saves it when the core unloads: every option at its default.
	opt := "hakux_language = \"auto\"\nhakux_video_region = \"auto\"\nhakux_screen_format = \"auto\"\n"
	if err := os.WriteFile(file, []byte(opt), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := RetroArch{}.ReadSettings(home, at)
	if want := map[string]string{"screen_format": "auto"}; err != nil || !maps.Equal(got, want) {
		t.Errorf("defaults read %v, %v; want %v", got, err, want)
	}
}

func TestRetroArchCarriesASaveBetweenASetAndItsFirstDisc(t *testing.T) {
	home := retroarchHome(t)
	saves := filepath.Join(home.Config, "retroarch", "saves")
	set, first := "/roms/psx/Chrono Cross (USA).m3u", "/roms/psx/Chrono Cross (USA) (Disc 1).chd"
	if err := (RetroArch{}).CarrySave(home, set, first); err != nil { // no saves folder yet
		t.Fatal(err)
	}
	disc := func(dir string) string { return filepath.Join(saves, dir, "Chrono Cross (USA) (Disc 1).srm") }
	whole := func(dir string) string { return filepath.Join(saves, dir, "Chrono Cross (USA).srm") }
	writeFile(t, disc("SwanStation"), "played from disc 1")
	writeFile(t, disc(""), "unsorted saves")
	writeFile(t, disc("Beetle PSX"), "older")
	writeFile(t, whole("Beetle PSX"), "the set's own")
	writeFile(t, filepath.Join(saves, "SwanStation", "Chrono Cross (USA) (Disc 1).ldci"), "1")
	writeFile(t, filepath.Join(saves, "Genesis Plus GX", "Chrono Cross (USA) (Disc 1).brm"), "backup ram")
	if err := (RetroArch{}).CarrySave(home, set, first); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		whole("SwanStation"): "played from disc 1", whole(""): "unsorted saves",
		whole("Beetle PSX"): "the set's own",      // never written over
		disc("SwanStation"): "played from disc 1", // the original stays
	} {
		if got := readFile(t, path); got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
	if got := readFile(t, filepath.Join(saves, "Genesis Plus GX", "Chrono Cross (USA).brm")); got != "backup ram" {
		t.Errorf("a Sega CD's backup RAM: %q", got)
	}
	if exists(filepath.Join(saves, "SwanStation", "Chrono Cross (USA).ldci")) {
		t.Error("the disc a playlist was left at was carried")
	}
	// The other way: the set is no more, its first disc gets the set's save where it has none.
	writeFile(t, whole("PCSX-ReARMed"), "played as a set")
	if err := (RetroArch{}).CarrySave(home, first, set); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, disc("PCSX-ReARMed")); got != "played as a set" {
		t.Errorf("back to disc 1: %q", got)
	}
	if got := readFile(t, disc("Beetle PSX")); got != "older" {
		t.Errorf("disc 1's own save was written over: %q", got)
	}
}

// RetroArch reads a game's options file instead of its core's, whole: the game's own are those that differ, and a
// change of the core's reaches the games that followed it.
func TestRetroArchOptionsOfAGame(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	core := Place{Scope: config.ScopeCore, Core: "swanstation"}
	game := Place{Scope: config.ScopeGame, Core: "swanstation", Path: "/roms/Tekken 3 (Europe).chd"}
	dir := filepath.Join(home.Config, "retroarch", "config", "SwanStation")
	apply := func(at Place, key, value string) {
		t.Helper()
		if err := (RetroArch{}).ApplySettings(home, at, map[string]string{key: value}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(what string, at Place, want map[string]string) {
		t.Helper()
		if got, err := (RetroArch{}).ReadSettings(home, at); err != nil || !maps.Equal(got, want) {
			t.Errorf("%s: %v, %v; want %v", what, got, err, want)
		}
	}
	file := filepath.Join(dir, "Tekken 3 (Europe).opt")
	writeFile(t, filepath.Join(dir, "SwanStation.opt"), "swanstation_BIOS_PatchFastBoot = \"true\"\n")
	apply(core, config.RenderScale, "2")
	apply(game, config.Widescreen, "on")
	check("the game's own alone", game, map[string]string{config.Widescreen: "on"})
	if data, _ := os.ReadFile(file); !strings.Contains(string(data), "PatchFastBoot = \"true\"") ||
		!strings.Contains(string(data), "ResolutionScale = \"2\"") {
		t.Errorf("the core's options are not in the game's file:\n%s", data)
	}

	// RetroArch completes the file with every option, at its default too, when it exits.
	data, _ := os.ReadFile(file)
	writeFile(t, file, string(data)+"swanstation_GPU_PGXPEnable = \"false\"\n")
	check("after a run", game, map[string]string{config.Widescreen: "on"})

	apply(core, config.RenderScale, "4")
	check("the core's change reaches the game", game, map[string]string{config.Widescreen: "on"})
	if data, _ := os.ReadFile(file); !strings.Contains(string(data), "ResolutionScale = \"4\"") {
		t.Errorf("the game's file kept the old scale:\n%s", data)
	}
	apply(game, config.RenderScale, "1")
	apply(core, config.RenderScale, "8")
	check("a value of its own stays", game, map[string]string{config.Widescreen: "on", config.RenderScale: "1"})

	apply(core, config.Widescreen, "on")
	apply(game, config.Widescreen, "off")
	check("off over the core's on", game, map[string]string{config.Widescreen: "off", config.RenderScale: "1"})
	apply(game, config.RenderScale, "")
	apply(game, config.Widescreen, "")
	check("all unset", game, map[string]string{})
	check("the core's", core, map[string]string{config.Widescreen: "on", config.RenderScale: "8"})
}

// What was set for a game stays when its core comes to have the same value, and then another; what the user set in the
// core's menu for a game stays when the core changes something else.
func TestRetroArchKeepsAGamesOwnOptionsWhenItsCoreChanges(t *testing.T) {
	home := Home{Config: filepath.Join(t.TempDir(), "a [b]"), Data: t.TempDir()} // not a pattern
	core := Place{Scope: config.ScopeCore, Core: "swanstation"}
	game := Place{Scope: config.ScopeGame, Core: "swanstation", Path: "/roms/psx/Tekken 3.chd"}
	follower := Place{Scope: config.ScopeGame, Core: "swanstation", Path: "/roms/psx/Ridge Racer.chd"}
	apply := func(at Place, key, value string) {
		t.Helper()
		if err := (RetroArch{}).ApplySettings(home, at, map[string]string{key: value}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(what string, at Place, want map[string]string) {
		t.Helper()
		if got, err := (RetroArch{}).ReadSettings(home, at); err != nil || !maps.Equal(got, want) {
			t.Errorf("%s: %v, %v; want %v", what, got, err, want)
		}
	}
	dir := filepath.Join(home.Config, "retroarch", "config", "SwanStation")
	apply(core, config.RenderScale, "2")
	apply(game, config.RenderScale, "4")
	for _, scale := range []string{"4", "2"} {
		apply(core, config.RenderScale, scale)
		check("the core at "+scale, game, map[string]string{config.RenderScale: "4"})
	}
	menuGame := Place{Scope: config.ScopeGame, Core: "swanstation", Path: "/roms/psx/Wipeout.chd"}
	writeFile(t, filepath.Join(dir, "Wipeout.opt"), "swanstation_GPU_ResolutionScale = \"4\"\n")
	for _, scale := range []string{"4", "2"} {
		apply(core, config.RenderScale, scale)
		check("set in the menu, the core at "+scale, menuGame, map[string]string{config.RenderScale: "4"})
	}
	apply(follower, config.GeometryCorrection, "off") // as its core
	check("set to what the core has", follower, map[string]string{config.GeometryCorrection: "off"})
	menu := filepath.Join(dir, "Ridge Racer.opt")
	data, _ := os.ReadFile(menu)
	writeFile(t, menu, string(data)+"swanstation_Display_AspectRatio = \"4:3\"\n")
	apply(core, config.Widescreen, "off")
	apply(core, config.RenderScale, "8")
	if data, _ := os.ReadFile(menu); !strings.Contains(string(data), "AspectRatio = \"4:3\"") ||
		!strings.Contains(string(data), "ResolutionScale = \"8\"") {
		t.Errorf("the follower's file:\n%s", data)
	}
	apply(game, config.RenderScale, "")
	check("unset", game, map[string]string{})
}

// RetroArch reads a game's options instead of those its menu saved for the game's folder.
func TestRetroArchStartsAGamesOptionsFromItsFolders(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	dir := filepath.Join(home.Config, "retroarch", "config", "SwanStation")
	writeFile(t, filepath.Join(dir, "psx.opt"), "swanstation_BIOS_PatchFastBoot = \"true\"\n")
	game := Place{Scope: config.ScopeGame, Core: "swanstation", Path: "/roms/psx/Tekken 3.chd"}
	for value, there := range map[string]bool{"4": true, "": false} {
		if err := (RetroArch{}).ApplySettings(home, game, map[string]string{config.RenderScale: "4"}); err != nil {
			t.Fatal(err)
		}
		if err := (RetroArch{}).ApplySettings(home, game, map[string]string{config.RenderScale: value}); err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(filepath.Join(dir, "Tekken 3.opt"))
		if strings.Contains(string(data), "PatchFastBoot = \"true\"") != there {
			t.Errorf("set to %q:\n%s", value, data)
		}
	}
}

// The folder's file may be the one of a game named as its folder: what is that game's own is not the next one's.
func TestRetroArchAGameDoesNotTakeWhatIsAnothersOwn(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	named := Place{Scope: config.ScopeGame, Core: "swanstation", Path: "/roms/FF7/FF7.m3u"}
	other := Place{Scope: config.ScopeGame, Core: "swanstation", Path: "/roms/FF7/Bonus.chd"}
	file := filepath.Join(home.Config, "retroarch", "config", "SwanStation", "Bonus.opt")
	for _, step := range []struct {
		at         Place
		key, value string
	}{{named, config.RenderScale, "4"}, {other, config.Widescreen, "on"}, {other, config.Widescreen, ""}} {
		if err := (RetroArch{}).ApplySettings(home, step.at, map[string]string{step.key: step.value}); err != nil {
			t.Fatal(err)
		}
		if step.at == other && step.value != "" {
			if got := readFile(t, file); !strings.Contains(got, `armcade_own = "widescreen"`) {
				t.Errorf("the other game's file:\n%s", got)
			}
		}
	}
	if exists(file) {
		t.Errorf("a copy with nothing of its own stays:\n%s", readFile(t, file))
	}
}

// A game at the core's own automatic value, which armcade has none for, does not read as following its core.
func TestRetroArchReadsAGameAtAutoOverItsCore(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	core := Place{Scope: config.ScopeCore, Core: "hakux-lr"}
	game := Place{Scope: config.ScopeGame, Core: "hakux-lr", Path: "/roms/Halo.iso"}
	if err := (RetroArch{}).ApplySettings(home, core, map[string]string{config.Language: "es-ES"}); err != nil {
		t.Fatal(err)
	}
	file, err := retroarchCoreFile(home, game, retroarchOptionsExt)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, file, "hakux_language = \"auto\"\n")
	got, err := (RetroArch{}).ReadSettings(home, game)
	if err != nil || got[config.StoredKey(config.Language)] != "auto" {
		t.Errorf("got %v, %v", got, err)
	}
}

// A setting written before the first game does not leave base.cfg without what it starts with.
func TestRetroArchSeedsBaseBeforeASetting(t *testing.T) {
	home := retroarchHome(t)
	at := Place{Scope: config.ScopeEmulator}
	if err := (RetroArch{}).ApplySettings(home, at, map[string]string{config.AspectRatio: "4:3"}); err != nil {
		t.Fatal(err)
	}
	if err := (RetroArch{}).Prepare(home); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, retroarchBaseCfg(home)); !strings.HasPrefix(got, retroarchSeed+"aspect_ratio_index = \"0\"\n") {
		t.Errorf("base.cfg %q", got)
	}
}

// A game whose file goes with its core's options unchanged has nothing of its own: the file goes too.
func TestRetroArchRemovesAGamesOptionsWhenNoneDiffers(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	game := Place{Scope: config.ScopeGame, Core: "mgba", Path: "/roms/Metroid Fusion.gba"}
	file := filepath.Join(home.Config, "retroarch", "config", "mGBA", "Metroid Fusion.opt")
	for _, value := range []string{"on", ""} {
		if err := (RetroArch{}).ApplySettings(home, game, map[string]string{config.ColorCorrection: value}); err != nil {
			t.Fatal(err)
		}
		if exists(file) != (value != "") {
			t.Errorf("after %q the file is there: %t", value, exists(file))
		}
	}
}
