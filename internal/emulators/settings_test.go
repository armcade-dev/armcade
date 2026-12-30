package emulators

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/ini"
	"github.com/armcade-dev/armcade/internal/sysconf"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

func TestEdenAppliesTheUpdatesDir(t *testing.T) {
	userConfig := t.TempDir()
	path := filepath.Join(userConfig, "eden", "qt-config.ini")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	before := `[UI]
Paths\external_content_dirs\1\path=/added/in/eden
Paths\external_content_dirs\size=1
theme=dark

[Audio]
volume=100
`
	if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}

	steps := []struct{ dir, want string }{
		{`/sd/updates, "new"`, `[UI]
theme=dark
Paths\external_content_dirs\1\path="/sd/updates, \"new\""
Paths\external_content_dirs\size=1

[Audio]
volume=100
`},
		{"", `[UI]
theme=dark
Paths\external_content_dirs\size=0

[Audio]
volume=100
`},
	}
	for _, s := range steps {
		for range 2 { // idempotent
			if err := (Eden{}).ApplySettings(Home{Config: userConfig}, Place{}, map[string]string{config.UpdatesDir: s.dir}); err != nil {
				t.Fatal(err)
			}
		}
		got, _ := os.ReadFile(path)
		if string(got) != s.want {
			t.Errorf("dir %q: got\n%s\nwant\n%s", s.dir, got, s.want)
		}
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want the file's own 0600", info.Mode().Perm())
	}
}

func TestEdenApplySettingsCreatesTheConfig(t *testing.T) {
	userConfig := t.TempDir()
	if err := (Eden{}).ApplySettings(Home{Config: userConfig}, Place{}, map[string]string{config.UpdatesDir: "/sd/updates"}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(userConfig, "eden", "qt-config.ini"))
	want := "[UI]\nPaths\\external_content_dirs\\1\\path=\"/sd/updates\"\nPaths\\external_content_dirs\\size=1\n"
	if string(got) != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestEdenTakesOnlyValuesOfTheVocabulary(t *testing.T) {
	for _, e := range edenEnums {
		mapped := slices.Sorted(maps.Keys(e.values))
		if options := slices.Sorted(slices.Values(e.options())); !slices.Equal(mapped, options) {
			t.Errorf("%s: Eden maps %v, the vocabulary has only %v of them", e.setting, mapped, options)
		}
		if !slices.Contains(e.options(), e.def) {
			t.Errorf("%s: default %q is not an option", e.setting, e.def)
		}
	}
}

func TestEdenDeclaresItsSettings(t *testing.T) {
	got := map[string]config.Setting{}
	for _, s := range (Eden{}).Settings() {
		got[s.Key] = s
	}
	language := got[config.Language]
	if len(language.Options) != len(config.Languages) || language.Default != "en-US" ||
		language.Native != "qt-config.ini [System] language_index" {
		t.Errorf("language: %+v", language)
	}
	if _, ok := got[config.UpdatesDir]; !ok || len(got) != 2+len(edenEnums) {
		t.Errorf("got %v", slices.Sorted(maps.Keys(got)))
	}
}

func TestEdenAppliesEnumSettings(t *testing.T) {
	userConfig := t.TempDir()
	path := filepath.Join(userConfig, "eden", "qt-config.ini")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[System]\nlanguage_index\\default=true\nlanguage_index=1\nsound_index=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	steps := []struct {
		values map[string]string
		want   string
	}{
		{map[string]string{config.Language: "es-ES", config.RenderScale: "2"}, "[System]\n" +
			"language_index\\default=false\nlanguage_index=5\nsound_index=1\n\n" +
			"[Renderer]\nresolution_setup\\default=false\nresolution_setup=6\n"},
		{map[string]string{}, "[System]\n" + // keys left out stay as they are
			"language_index\\default=false\nlanguage_index=5\nsound_index=1\n\n" +
			"[Renderer]\nresolution_setup\\default=false\nresolution_setup=6\n"},
		{map[string]string{config.Language: "", config.RenderScale: ""}, "[System]\nsound_index=1\n\n[Renderer]\n"},
	}
	for _, s := range steps {
		if err := (Eden{}).ApplySettings(Home{Config: userConfig}, Place{}, s.values); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(path); string(got) != s.want {
			t.Errorf("%v: got\n%s\nwant\n%s", s.values, got, s.want)
		}
	}
}

func TestEdenReadsBackWhatItWrote(t *testing.T) {
	userConfig := t.TempDir()
	want := map[string]string{
		config.UpdatesDir: `/sd/Updates, "new"`, config.Language: "es-419", config.Region: "japan", config.RenderScale: "3",
		"console_mode": "handheld", config.Controller: "steam", "gpu_accuracy": "high",
	}
	if err := (Eden{}).ApplySettings(Home{Config: userConfig}, Place{}, want); err != nil {
		t.Fatal(err)
	}
	got, err := Eden{}.ReadSettings(Home{Config: userConfig}, Place{})
	if err != nil || !maps.Equal(got, want) {
		t.Errorf("got %v, %v; want %v", got, err, want)
	}
}

func TestEdenReadsItsDefaults(t *testing.T) {
	userConfig := t.TempDir()
	writeFile(t, filepath.Join(userConfig, "eden", "qt-config.ini"), "[System]\nlanguage_index\\default=true\n"+
		"language_index=1\nregion_index\\default=false\nregion_index=2\n\n[UI]\nPaths\\external_content_dirs\\size=0\n")
	got, err := Eden{}.ReadSettings(Home{Config: userConfig}, Place{})
	if err != nil || !maps.Equal(got, map[string]string{config.Language: "en-US", config.Region: "europe"}) {
		t.Errorf("got %v, %v", got, err)
	}
	if got, err := (Eden{}).ReadSettings(Home{Config: t.TempDir()}, Place{}); err != nil || len(got) != 0 {
		t.Errorf("no config: got %v, %v", got, err)
	}
}

func TestEdenBindsPlayer1ToSteamsPad(t *testing.T) {
	userConfig := t.TempDir()
	path := filepath.Join(userConfig, "eden", "qt-config.ini")
	writeFile(t, path, "[Controls]\nplayer_0_button_a\\default=true\nplayer_0_button_a=\"engine:keyboard,code:67,toggle:0\"\n")
	if err := (Eden{}).ApplySettings(Home{Config: userConfig}, Place{}, map[string]string{config.Controller: "steam"}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	want := `player_0_button_a="engine:sdl,port:0,guid:03000000de280000ff11000001000000,button:1"`
	if !strings.Contains(string(data), want) || !strings.Contains(string(data), "player_0_button_a\\default=false") {
		t.Errorf("A is not the Steam pad's east button:\n%s", data)
	}
	if err := (Eden{}).ApplySettings(Home{Config: userConfig}, Place{}, map[string]string{config.Controller: ""}); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); strings.Contains(string(data), "player_0_") {
		t.Errorf("unset left bindings:\n%s", data)
	}
}

func TestEdenKeepsAGamesOwnSettingsInItsFile(t *testing.T) {
	userConfig := t.TempDir()
	const totk = "switch:0100f2c0115b6000"
	game := filepath.Join(userConfig, "eden", "custom", "0100F2C0115B6000.ini")
	// What Eden writes for a game: every key, following its own config unless use_global is false.
	writeFile(t, game, "[System]\nlanguage_index\\use_global=true\nlanguage_index\\default=true\nlanguage_index=1\n")
	if err := (Eden{}).ApplySettings(Home{Config: userConfig}, Place{Game: totk}, map[string]string{config.RenderScale: "2"}); err != nil {
		t.Fatal(err)
	}
	got, err := Eden{}.ReadSettings(Home{Config: userConfig}, Place{Game: totk})
	if err != nil || !maps.Equal(got, map[string]string{config.RenderScale: "2"}) {
		t.Errorf("the game's own: got %v, %v; want only render_scale", got, err)
	}
	data, _ := os.ReadFile(game)
	for _, want := range []string{`resolution_setup\use_global=false`, `resolution_setup\default=false`, "resolution_setup=6"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("%s lacks %s:\n%s", game, want, data)
		}
	}
	if err := (Eden{}).ApplySettings(Home{Config: userConfig}, Place{Game: totk}, map[string]string{config.RenderScale: ""}); err != nil {
		t.Fatal(err)
	}
	if got, _ := (Eden{}).ReadSettings(Home{Config: userConfig}, Place{Game: totk}); len(got) != 0 {
		t.Errorf("after reset: %v", got)
	}
	if own, _ := (Eden{}).ReadSettings(Home{Config: userConfig}, Place{}); len(own) != 0 {
		t.Errorf("Eden's own config was touched: %v", own)
	}
}

func TestEdenCPUBackendFollowsTheArchitecture(t *testing.T) {
	arm, x86 := edenCPUBackend("arm64"), edenCPUBackend("amd64")
	if arm.def != "nce" || !slices.Equal(arm.options(), []string{"nce", "dynarmic"}) {
		t.Errorf("aarch64: default %s, options %v", arm.def, arm.options())
	}
	if x86.def != "dynarmic" || !slices.Equal(x86.options(), []string{"dynarmic"}) {
		t.Errorf("x86_64: default %s, options %v; NCE only runs on aarch64", x86.def, x86.options())
	}
}

func TestEdenWritesBooleansAsItReadsThem(t *testing.T) {
	userConfig := t.TempDir()
	if err := (Eden{}).ApplySettings(Home{Config: userConfig}, Place{}, map[string]string{"async_shaders": "on"}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(userConfig, "eden", edenConfig))
	if !strings.Contains(string(data), "use_asynchronous_shaders=true") {
		t.Errorf("want Eden's boolean:\n%s", data)
	}
	if got, _ := (Eden{}).ReadSettings(Home{Config: userConfig}, Place{}); got["async_shaders"] != "on" {
		t.Errorf("read back %v", got)
	}
}

func TestEdenGPUAccuracyIsItsIndex(t *testing.T) {
	userConfig := t.TempDir()
	if err := (Eden{}).ApplySettings(Home{Config: userConfig}, Place{}, map[string]string{"gpu_accuracy": "high"}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(userConfig, "eden", edenConfig))
	if !strings.Contains(string(data), "[Renderer]") || !strings.Contains(string(data), "gpu_accuracy=2") {
		t.Errorf("want GpuAccuracy::High (2) under [Renderer]:\n%s", data)
	}
}

func TestDolphinRenderScaleForItselfAndAGame(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	const melee = "gc:GALE01"
	if err := (Dolphin{}).ApplySettings(home, Place{}, map[string]string{config.RenderScale: "3"}); err != nil {
		t.Fatal(err)
	}
	if err := (Dolphin{}).ApplySettings(home, Place{Game: melee}, map[string]string{config.RenderScale: "2"}); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		filepath.Join(home.Config, "dolphin-emu", "GFX.ini"):                  "[Settings]\nInternalResolution=3\n",
		filepath.Join(home.Data, "dolphin-emu", "GameSettings", "GALE01.ini"): "[Video_Settings]\nInternalResolution=2\n",
	}
	for path, want := range files {
		if data, _ := os.ReadFile(path); string(data) != want {
			t.Errorf("%s:\n%s\nwant\n%s", path, data, want)
		}
	}
	own, _ := Dolphin{}.ReadSettings(home, Place{})
	game, _ := Dolphin{}.ReadSettings(home, Place{Game: melee})
	if own[config.RenderScale] != "3" || game[config.RenderScale] != "2" {
		t.Errorf("read back %v and %v", own, game)
	}
	if err := (Dolphin{}).ApplySettings(home, Place{Game: melee}, map[string]string{config.RenderScale: ""}); err != nil {
		t.Fatal(err)
	}
	if game, _ := (Dolphin{}).ReadSettings(home, Place{Game: melee}); len(game) != 0 {
		t.Errorf("after reset, the game follows Dolphin: %v", game)
	}
}

func TestDolphinAsyncShadersAreItsHybridUbershaders(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	if err := (Dolphin{}).ApplySettings(home, Place{Game: "wii:RMCP01"},
		map[string]string{config.AsyncShaders: "on"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home.Data, "dolphin-emu", "GameSettings", "RMCP01.ini")
	if data, _ := os.ReadFile(path); string(data) != "[Video_Settings]\nShaderCompilationMode=2\n" {
		t.Errorf("game file:\n%s", data)
	}
	if got, _ := (Dolphin{}).ReadSettings(home, Place{Game: "wii:RMCP01"}); got[config.AsyncShaders] != "on" {
		t.Errorf("read back %v", got)
	}
}

func TestDolphinPrecompilesShadersForAGame(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	if err := (Dolphin{}).ApplySettings(home, Place{Game: "wii:RMCP01"},
		map[string]string{"precompile_shaders": "on"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home.Data, "dolphin-emu", "GameSettings", "RMCP01.ini")
	if data, _ := os.ReadFile(path); string(data) != "[Video_Settings]\nWaitForShadersBeforeStarting=True\n" {
		t.Errorf("game file:\n%s", data)
	}
	if got, _ := (Dolphin{}).ReadSettings(home, Place{Game: "wii:RMCP01"}); got["precompile_shaders"] != "on" {
		t.Errorf("read back %v", got)
	}
}

func TestDolphinBindsPlayerOneToSteamsPad(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	gc := filepath.Join(home.Config, "dolphin-emu", "GCPadNew.ini")
	writeFile(t, gc, "[GCPad2]\nDevice = SDL/1/Other\n")
	if err := (Dolphin{}).ApplySettings(home, Place{}, map[string]string{config.Controller: "steam"}); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string][]string{
		gc: {"[GCPad1]", "Device=evdev/0/Microsoft X-Box 360 pad 0", "Buttons/A=`SOUTH`", "Main Stick/Up=`Axis 1-`",
			"[GCPad2]\nDevice = SDL/1/Other"},
		filepath.Join(home.Config, "dolphin-emu", "WiimoteNew.ini"): {"[Wiimote1]", "Source=1", "Extension=Nunchuk",
			"IR/Up=`Axis 4-`", "Nunchuk/Stick/Left=`Axis 0-`"},
	} {
		data, _ := os.ReadFile(file)
		for _, w := range want {
			if !strings.Contains(string(data), w) {
				t.Errorf("%s lacks %q:\n%s", file, w, data)
			}
		}
	}
	if got, _ := (Dolphin{}).ReadSettings(home, Place{}); got[config.Controller] != "steam" {
		t.Errorf("read back %v", got)
	}
	if err := (Dolphin{}).ApplySettings(home, Place{}, map[string]string{config.Controller: ""}); err != nil {
		t.Fatal(err)
	}
	if got, _ := (Dolphin{}).ReadSettings(home, Place{}); got[config.Controller] != "" {
		t.Errorf("after reset: %v", got)
	}
	if data, _ := os.ReadFile(gc); !strings.Contains(string(data), "[GCPad2]\nDevice = SDL/1/Other") {
		t.Errorf("another pad's binding was lost:\n%s", data)
	}
}

func TestDolphinLaysOutWiiRemoteOne(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	wii := Place{System: systems.WiiID}
	wiimote := filepath.Join(home.Config, "dolphin-emu", "WiimoteNew.ini")
	if err := (Dolphin{}).ApplySettings(home, wii, map[string]string{config.Controller: "steam"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := (Dolphin{}).ReadSettings(home, wii); got[dolphinWiiController] != "nunchuk" {
		t.Errorf("the first layout is the Nunchuk's: %v", got)
	}
	if err := (Dolphin{}).ApplySettings(home, wii, map[string]string{dolphinWiiController: "sideways"}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(wiimote)
	for _, want := range []string{"Device=evdev/0/Microsoft X-Box 360 pad 0", "Source=1", "Extension=None",
		"Options/Sideways Wiimote=True", "Buttons/2=`SOUTH`", "Tilt/Left=`Axis 3-`"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("sideways lacks %q:\n%s", want, data)
		}
	}
	if strings.Contains(string(data), "Nunchuk/") || strings.Contains(string(data), "IR/") {
		t.Errorf("the Nunchuk's layout stayed:\n%s", data)
	}
	if err := (Dolphin{}).ApplySettings(home, wii, map[string]string{config.Controller: "steam"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := (Dolphin{}).ReadSettings(home, wii); got[dolphinWiiController] != "sideways" ||
		got[config.Controller] != "steam" {
		t.Errorf("binding the pad again keeps the layout: %v", got)
	}
	if err := (Dolphin{}).ApplySettings(home, wii, map[string]string{dolphinWiiController: "remote_relative"}); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(wiimote)
	for _, want := range []string{"IR/Relative Input=True", "IR/Recenter=`THUMBR`", "IR/Up=`Axis 4-`"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("remote_relative lacks %q:\n%s", want, data)
		}
	}
	if got, _ := (Dolphin{}).ReadSettings(home, wii); got[dolphinWiiController] != "remote_relative" {
		t.Errorf("read back %v", got)
	}
	if got, _ := (Dolphin{}).ReadSettings(home, Place{System: systems.GameCubeID}); got[dolphinWiiController] != "" {
		t.Errorf("a GameCube game has no Wii Remote: %v", got)
	}
}

func TestDolphinGivesAWiiGameItsOwnProfile(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	game := Place{Game: "wii:RMCP01", System: systems.WiiID}
	gameFile := filepath.Join(home.Data, "dolphin-emu", "GameSettings", "RMCP01.ini")
	profile := filepath.Join(home.Config, "dolphin-emu", "Profiles", "Wiimote", "Armcade Classic.ini")
	if err := (Dolphin{}).ApplySettings(home, game, map[string]string{dolphinWiiController: "classic"}); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(gameFile); string(data) != "[Controls]\nWiimoteProfile1=Armcade Classic\nPadType0=0\n" {
		t.Errorf("the game gets its profile and no GameCube pad, which games such as Mario Kart Wii take over it:\n%s",
			data)
	}
	data, _ := os.ReadFile(profile)
	for _, want := range []string{"[Profile]", "Device=evdev/0/Microsoft X-Box 360 pad 0", "Extension=Classic",
		"Classic/Buttons/A=`EAST`", "Classic/Right Stick/Up=`Axis 4-`"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("profile lacks %q:\n%s", want, data)
		}
	}
	if strings.Contains(string(data), "Source") {
		t.Errorf("a profile holds bindings, not the remote's source:\n%s", data)
	}
	if got, _ := (Dolphin{}).ReadSettings(home, game); got[dolphinWiiController] != "classic" {
		t.Errorf("read back %v", got)
	}

	writeFile(t, profile, "[Profile]\nExtension=Classic\nClassic/Buttons/A=`SOUTH`\n") // adjusted in Dolphin
	if err := (Dolphin{}).ApplySettings(home, game, map[string]string{dolphinWiiController: "classic"}); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(profile); !strings.Contains(string(data), "Classic/Buttons/A=`SOUTH`") {
		t.Errorf("a profile the user adjusted was replaced:\n%s", data)
	}

	writeFile(t, gameFile, "[Controls]\nWiimoteProfile1=Mine\n")
	if got, _ := (Dolphin{}).ReadSettings(home, game); got[config.StoredKey(dolphinWiiController)] != "Mine" {
		t.Errorf("a profile of the user's reads as stored: %v", got)
	}
	if err := (Dolphin{}).ApplySettings(home, game, map[string]string{dolphinWiiController: ""}); err != nil {
		t.Fatal(err)
	}
	if got, _ := (Dolphin{}).ReadSettings(home, game); len(got) != 0 {
		t.Errorf("after reset, the game follows Dolphin: %v", got)
	}
}

func TestDolphinWiiLayoutBindsTheRemoteToSteamsPad(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	wii := Place{System: systems.WiiID}
	wiimote := filepath.Join(home.Config, "dolphin-emu", "WiimoteNew.ini")
	writeFile(t, wiimote, "[Wiimote1]\nSource = 2\n") // a real Wii Remote
	if got, _ := (Dolphin{}).ReadSettings(home, wii); got[dolphinWiiController] != "" {
		t.Errorf("a remote not on Steam's pad has no layout: %v", got)
	}
	if err := (Dolphin{}).ApplySettings(home, wii, map[string]string{dolphinWiiController: "classic"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := (Dolphin{}).ReadSettings(home, wii); got[dolphinWiiController] != "classic" {
		t.Errorf("choosing a layout binds the remote to Steam's pad: %v", got)
	}
	if err := (Dolphin{}).ApplySettings(home, wii, map[string]string{dolphinWiiController: ""}); err != nil {
		t.Fatal(err)
	}
	if got, _ := (Dolphin{}).ReadSettings(home, wii); got[dolphinWiiController] != dolphinWiiFirst {
		t.Errorf("reset is the first layout, the setting's default: %v", got)
	}
}

func TestDolphinPlugsBackOnlyTheGameCubePortItUnplugged(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	game := Place{Game: "wii:RMCP01", System: systems.WiiID}
	gameFile := filepath.Join(home.Data, "dolphin-emu", "GameSettings", "RMCP01.ini")
	for _, layout := range []string{"classic", ""} {
		if err := (Dolphin{}).ApplySettings(home, game, map[string]string{dolphinWiiController: layout}); err != nil {
			t.Fatal(err)
		}
	}
	if data, _ := os.ReadFile(gameFile); strings.Contains(string(data), "PadType0") {
		t.Errorf("after reset, the game has the GameCube port armcade unplugged back:\n%s", data)
	}
	writeFile(t, gameFile, "[Controls]\nWiimoteProfile1=Mine\nPadType0=0\n")
	if err := (Dolphin{}).ApplySettings(home, game, map[string]string{dolphinWiiController: ""}); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(gameFile); !strings.Contains(string(data), "PadType0=0") {
		t.Errorf("a port the user unplugged for their own profile was plugged back:\n%s", data)
	}
}

func TestARMSX2BindsPadOneToSteamsPad(t *testing.T) {
	home := Home{Config: t.TempDir()}
	pcsx2 := filepath.Join(home.Config, "ARMSX2", "inis", "PCSX2.ini")
	writeFile(t, pcsx2, "[Pad1]\nType = DualShock2\nCross = Keyboard/Z\nOld = gone\n[Pad2]\nType = None\n")
	if err := (ARMSX2{}).ApplySettings(home, Place{}, map[string]string{config.Controller: "steam"}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(pcsx2)
	for _, want := range []string{"Cross=SDL-0/FaceSouth", "L2=SDL-0/+LeftTrigger", "LUp=SDL-0/-LeftY", "[Pad2]\nType = None"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("PCSX2.ini lacks %q:\n%s", want, data)
		}
	}
	if strings.Contains(string(data), "Old") || strings.Contains(string(data), "Keyboard/Z") {
		t.Errorf("a stale binding stayed:\n%s", data)
	}
	if got, _ := (ARMSX2{}).ReadSettings(home, Place{}); got[config.Controller] != "steam" {
		t.Errorf("read back %v", got)
	}
}

func TestDolphinWiiLanguageSurvivesItsSysconfBackup(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	backup := filepath.Join(home.Data, "dolphin-emu", "Backup", "SYSCONF")
	data, err := sysconf.Defaults().Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(backup), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(backup, data, 0o644); err != nil { // left by a Wii game that was killed
		t.Fatal(err)
	}
	wii := Place{System: systems.WiiID}
	if err := (Dolphin{}).ApplySettings(home, wii, map[string]string{config.Language: "es-ES"}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{backup, filepath.Join(home.Data, "dolphin-emu", "Wii", "shared2", "sys", "SYSCONF")} {
		data, _ := os.ReadFile(path)
		f, err := sysconf.Parse(data)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if b, _ := f.Byte("IPL.LNG"); b != 4 {
			t.Errorf("%s: IPL.LNG = %d, want 4 (Spanish)", path, b)
		}
	}
}

func TestEdenPreparesItsConfigSoNoDialogPopsUp(t *testing.T) {
	home := Home{Config: t.TempDir()}
	if err := (Eden{}).Prepare(home); err != nil { // Eden never ran: no config yet
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(home.Config, "eden", "qt-config.ini"))
	want := "[UI]\ncheck_for_updates\\default=false\ncheck_for_updates=false\n" +
		"confirmStop\\default=false\nconfirmStop=2\n"
	if string(data) != want {
		t.Errorf("qt-config.ini:\n%s\nwant\n%s", data, want)
	}
}

func TestFractionalRenderScalesMapToWhatEachEmulatorStores(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	if err := (Eden{}).ApplySettings(home, Place{}, map[string]string{config.RenderScale: "1.5"}); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(home.Config, "eden", "qt-config.ini")); !strings.Contains(string(data),
		"resolution_setup=5\n") {
		t.Errorf("Eden's 1.5x is Res3_2X (5):\n%s", data)
	}
	pcsx2 := filepath.Join(home.Config, "ARMSX2", "inis", "PCSX2.ini")
	writeFile(t, pcsx2, "[EmuCore/GS]\nupscale_multiplier=2.500000\n") // as ARMSX2 writes it
	if got, _ := (ARMSX2{}).ReadSettings(home, Place{}); got[config.RenderScale] != "2.5" {
		t.Errorf("ARMSX2's 2.500000 read as %q, want 2.5", got[config.RenderScale])
	}
}

func TestDolphinAspectRatioIsItsAspectMode(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	if err := (Dolphin{}).ApplySettings(home, Place{}, map[string]string{config.AspectRatio: "stretch"}); err != nil {
		t.Fatal(err)
	}
	if err := (Dolphin{}).ApplySettings(home, Place{Game: "gc:GALE01"},
		map[string]string{config.AspectRatio: "4:3"}); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		filepath.Join(home.Config, "dolphin-emu", "GFX.ini"):                  "[Settings]\nAspectRatio=3\n",
		filepath.Join(home.Data, "dolphin-emu", "GameSettings", "GALE01.ini"): "[Video_Settings]\nAspectRatio=2\n",
	}
	for path, want := range files {
		if data, _ := os.ReadFile(path); string(data) != want {
			t.Errorf("%s:\n%s\nwant\n%s", path, data, want)
		}
	}
	own, _ := Dolphin{}.ReadSettings(home, Place{})
	game, _ := Dolphin{}.ReadSettings(home, Place{Game: "gc:GALE01"})
	if own[config.AspectRatio] != "stretch" || game[config.AspectRatio] != "4:3" {
		t.Errorf("read back %v and %v", own, game)
	}
}

func TestARMSX2AspectRatioIsItsName(t *testing.T) {
	home := Home{Config: t.TempDir()}
	for value, stored := range map[string]string{"auto": "Auto 4:3/3:2", "4:3": "4:3", "16:9": "16:9", "stretch": "Stretch"} {
		if err := (ARMSX2{}).ApplySettings(home, Place{}, map[string]string{config.AspectRatio: value}); err != nil {
			t.Fatal(err)
		}
		f, _ := ini.Load(armsx2.ini(home))
		if got, _ := f.Get("EmuCore/GS", "AspectRatio"); got != stored {
			t.Errorf("%s: stored %q, want %q", value, got, stored)
		}
		if got, _ := (ARMSX2{}).ReadSettings(home, Place{}); got[config.AspectRatio] != value {
			t.Errorf("%s: read back %v", value, got)
		}
	}
}

func TestDolphinWidescreenIsItsHack(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	if err := (Dolphin{}).ApplySettings(home, Place{Game: "gc:GALE01", System: systems.GameCubeID},
		map[string]string{config.Widescreen: "on"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home.Data, "dolphin-emu", "GameSettings", "GALE01.ini")
	if data, _ := os.ReadFile(path); string(data) != "[Video_Settings]\nwideScreenHack=True\n" {
		t.Errorf("game file:\n%s", data)
	}
	if got, _ := (Dolphin{}).ReadSettings(home, Place{Game: "gc:GALE01", System: systems.GameCubeID}); got[config.Widescreen] != "on" {
		t.Errorf("read back %v", got)
	}
}

// Dolphin keeps a console's language and the Wii Remote per system, and everything else for both or for a game.
func TestDolphinSettingsAreAtTheLevelsItHas(t *testing.T) {
	for _, s := range (Dolphin{}).Settings() {
		want := []config.Scope{config.ScopeEmulator, config.ScopeGame}
		switch s.Key {
		case config.Controller, config.VSync:
			want = []config.Scope{config.ScopeEmulator}
		case config.Language, dolphinWiiController:
			want = []config.Scope{config.ScopeSystem, config.ScopeGame}
		}
		if !slices.Equal(s.Scopes, want) || slices.Contains(want, config.ScopeSystem) != (len(s.Systems) == 1) {
			t.Errorf("%s at %v for %v, want %v", s.Key, s.Scopes, s.Systems, want)
		}
	}
}

func TestARMSX2WidescreenIsItsPatches(t *testing.T) {
	home := Home{Config: t.TempDir()}
	if err := (ARMSX2{}).ApplySettings(home, Place{}, map[string]string{config.Widescreen: "on"}); err != nil {
		t.Fatal(err)
	}
	f, _ := ini.Load(armsx2.ini(home))
	if got, _ := f.Get("EmuCore", "EnableWideScreenPatches"); got != "true" {
		t.Errorf("stored %q, want true", got)
	}
	if got, _ := (ARMSX2{}).ReadSettings(home, Place{}); got[config.Widescreen] != "on" {
		t.Errorf("read back %v", got)
	}
}

// A game's settings go to the file ARMSX2 reads for it, gamesettings/<serial>_<CRC of its boot ELF>.ini, holding
// only what the game sets; with no disc at hand (a library listed) every file of its serial is read.
func TestARMSX2GameSettingsAreNamedAfterItsELF(t *testing.T) {
	home := Home{Config: t.TempDir()}
	disc := filepath.Join(t.TempDir(), "game.iso")
	if err := os.WriteFile(disc, systemstest.PS2Disc("SLUS_200.62"), 0o600); err != nil { // its ELF: "an ELF"
		t.Fatal(err)
	}
	game := Place{Game: "ps2:SLUS-20062", Path: disc, System: systems.PS2ID}
	values := map[string]string{config.RenderScale: "2", config.AspectRatio: "16:9", config.Widescreen: "on"}
	if err := (ARMSX2{}).ApplySettings(home, game, values); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(home.Config, "ARMSX2", "gamesettings", "SLUS-20062_45206E61.ini") // "an E", little-endian
	want := "[EmuCore/GS]\nupscale_multiplier=2\nAspectRatio=16:9\n\n[Patches]\nEnable=Widescreen 16:9\n"
	if data, _ := os.ReadFile(file); string(data) != want {
		t.Errorf("game file:\n%s\nwant\n%s", data, want)
	}
	for _, at := range []Place{game, {Game: game.Game, System: systems.PS2ID}} {
		if got, err := (ARMSX2{}).ReadSettings(home, at); err != nil || !maps.Equal(got, values) {
			t.Errorf("read back with path %q: %v, %v; want %v", at.Path, got, err, values)
		}
	}
	if got, _ := (ARMSX2{}).ReadSettings(home, Place{System: systems.PS2ID}); len(got) != 0 {
		t.Errorf("the emulator's own: %v, want what the game set kept to the game", got)
	}
	// A key given empty goes back to the emulator's value: out of the game's file.
	if err := (ARMSX2{}).ApplySettings(home, game, map[string]string{config.AspectRatio: ""}); err != nil {
		t.Fatal(err)
	}
	if got, _ := (ARMSX2{}).ReadSettings(home, game); got[config.AspectRatio] != "" || got[config.RenderScale] != "2" {
		t.Errorf("after the reset: %v", got)
	}
	// Writing needs the disc, to name the file.
	if err := (ARMSX2{}).ApplySettings(home, Place{Game: game.Game, System: systems.PS2ID}, values); err == nil {
		t.Error("a game's settings written with no disc to name their file")
	}
}

// ARMSX2's game settings folder is its [Folders] GameSettings, relative to its root.
func TestARMSX2GameSettingsFollowItsFolder(t *testing.T) {
	home := Home{Config: t.TempDir()}
	writeFile(t, armsx2.ini(home), "[Folders]\nGameSettings = mine\n")
	disc := filepath.Join(t.TempDir(), "game.iso")
	if err := os.WriteFile(disc, systemstest.PS2Disc("SLUS_200.62"), 0o600); err != nil {
		t.Fatal(err)
	}
	game := Place{Game: "ps2:SLUS-20062", Path: disc, System: systems.PS2ID}
	if err := (ARMSX2{}).ApplySettings(home, game, map[string]string{config.Widescreen: "on"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home.Config, "ARMSX2", "mine", "SLUS-20062_45206E61.ini")); err != nil {
		t.Error(err)
	}
}

// The resolution, the aspect ratio and the widescreen patches are taken per game; player 1's pad and VSync are the
// emulator's.
func TestARMSX2SettingsPerGame(t *testing.T) {
	for _, s := range (ARMSX2{}).Settings() {
		game := slices.Contains(s.Scopes, config.ScopeGame)
		if want := s.Key != config.Controller && s.Key != config.VSync; game != want {
			t.Errorf("%s per game: %v, want %v", s.Key, game, want)
		}
	}
}

// A game's widescreen is PCSX2's named patch in its [Patches] lists: off disables it over PCSX2.ini's patches, unset
// leaves it to them; the patches the user turned on stay.
func TestARMSX2GameWidescreenIsItsNamedPatch(t *testing.T) {
	home := Home{Config: t.TempDir()}
	disc := filepath.Join(t.TempDir(), "game.iso")
	if err := os.WriteFile(disc, systemstest.PS2Disc("SLUS_200.62"), 0o600); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(home.Config, "ARMSX2", "gamesettings", "SLUS-20062_45206E61.ini")
	writeFile(t, file, "[Patches]\nEnable = No-Interlacing\nEnable = Widescreen 16:9\n")
	game := Place{Game: "ps2:SLUS-20062", Path: disc, System: systems.PS2ID}
	steps := []struct{ value, file, read string }{
		{"off", "[Patches]\nEnable = No-Interlacing\nDisable=Widescreen 16:9\n", "off"},
		{"on", "[Patches]\nEnable = No-Interlacing\nEnable=Widescreen 16:9\n", "on"},
		{"", "[Patches]\nEnable = No-Interlacing\n", ""},
	}
	for _, s := range steps {
		if err := (ARMSX2{}).ApplySettings(home, game, map[string]string{config.Widescreen: s.value}); err != nil {
			t.Fatal(err)
		}
		if data, _ := os.ReadFile(file); string(data) != s.file {
			t.Errorf("%q: file\n%s\nwant\n%s", s.value, data, s.file)
		}
		if got, _ := (ARMSX2{}).ReadSettings(home, game); got[config.Widescreen] != s.read {
			t.Errorf("%q: read back %v", s.value, got)
		}
	}
}

// PCSX2 is ARMSX2's program in a root of its own, $XDG_CONFIG_HOME/PCSX2, with its own resolutions: whole steps.
func TestPCSX2IsARMSX2sProgramInItsOwnRoot(t *testing.T) {
	home := Home{Config: t.TempDir()}
	if err := (PCSX2{}).Prepare(home); err != nil {
		t.Fatal(err)
	}
	if err := (PCSX2{}).ApplySettings(home, Place{}, map[string]string{config.RenderScale: "12"}); err != nil {
		t.Fatal(err)
	}
	f, err := ini.Load(filepath.Join(home.Config, "PCSX2", "inis", "PCSX2.ini"))
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range [][3]string{{"UI", "SettingsVersion", "1"}, {"UI", "SetupWizardIncomplete", "false"},
		{"UI", "ConfirmShutdown", "false"}, {"EmuCore/GS", "upscale_multiplier", "12"}} {
		if got, _ := f.Get(k[0], k[1]); got != k[2] {
			t.Errorf("[%s] %s = %q, want %q", k[0], k[1], got, k[2])
		}
	}
	if got, _ := (PCSX2{}).ReadSettings(home, Place{}); got[config.RenderScale] != "12" {
		t.Errorf("read back %v", got)
	}
	if _, err := os.Stat(filepath.Join(home.Config, "ARMSX2")); !os.IsNotExist(err) {
		t.Errorf("ARMSX2's root touched: %v", err)
	}
	for _, s := range (PCSX2{}).Settings() {
		if s.Key == config.RenderScale && !slices.Equal(s.Options, pcsx2Scales) {
			t.Errorf("render_scale offers %v, want PCSX2's whole steps", s.Options)
		}
	}
}
