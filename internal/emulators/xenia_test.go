package emulators

import (
	"encoding/binary"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/toml"
)

func TestXeniaStartsTheGameFullscreenWithItsStorageRoot(t *testing.T) {
	home := Home{Data: "/d"}
	for _, r := range []LaunchRequest{
		{Game: "/g/Halo 3 (USA).iso"},
		{Game: "/g/Halo 3.ZAR"},
		{Game: "/g/Halo 3.iso", Marker: "/g/Halo 3.iso/DEFAULT.XEX"}, // a folder, named like a disc
	} {
		r.Executable, r.Home = "/e/AppRun", home
		target := r.Game
		if r.Marker != "" {
			target = r.Marker
		}
		cmd := XeniaEdge{}.Command(r)
		want := []string{"/e/AppRun", "--storage_root=/d/Xenia", "--fullscreen=true", target}
		if !slices.Equal(cmd.Args, want) || len(cmd.Env) != 0 {
			t.Errorf("%s: command %+v", r.Game, cmd)
		}
	}
}

func TestXeniaDrawsWithoutTilesOnAdreno8xx(t *testing.T) {
	for chip, want := range map[uint32][]string{
		0:          nil,
		0x43050a01: nil, // Adreno 740
		0x44050000: {"TU_DEBUG=sysmem"},
	} {
		r := LaunchRequest{Executable: "/e/AppRun", Game: "/g/Halo 3.iso", Home: Home{Data: "/d"}, Adreno: chip}
		for _, cmd := range []Command{XeniaEdge{}.Command(r), XeniaEdge{}.OpenCommand(r)} {
			if !slices.Equal(cmd.Env, want) {
				t.Errorf("chip %#x: environment %v, want %v", chip, cmd.Env, want)
			}
		}
	}
}

func TestXeniaKeepsTheUsersTurnipOptions(t *testing.T) {
	r := LaunchRequest{Executable: "/e/AppRun", Game: "/g/Halo 3.iso", Home: Home{Data: "/d"}, Adreno: 0x44050000,
		Environ: []string{"HOME=/h", "TU_DEBUG=gmem"}}
	if cmd := (XeniaEdge{}).Command(r); len(cmd.Env) != 0 {
		t.Errorf("environment %v, want the user's TU_DEBUG left alone", cmd.Env)
	}
}

func TestXeniaPassesAGamesDefaultsUnlessItsConfigSetsThem(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	args := func(identity string) []string {
		cmd := XeniaEdge{}.Command(LaunchRequest{Executable: "/e/AppRun", Game: "/g/a.iso", Identity: identity, Home: home})
		if cmd.Args[len(cmd.Args)-1] != "/g/a.iso" {
			t.Errorf("%s: the game is not last: %v", identity, cmd.Args)
		}
		return cmd.Args[3 : len(cmd.Args)-1]
	}
	for identity, want := range map[string][]string{
		"xbox360:41560845": {"--async_shader_compilation=false"},
		"xbox360:4D530AA4": {"--alu_round_toward_zero=false"},
		"xbox360:4D5307E6": nil,
		"":                 nil,
	} {
		if got := args(identity); !slices.Equal(got, want) {
			t.Errorf("%q: arguments %v, want %v", identity, got, want)
		}
	}
	blur := Place{Scope: config.ScopeGame, Game: "xbox360:41560845"}
	if err := (XeniaEdge{}).ApplySettings(home, blur, map[string]string{config.AsyncShaders: "on"}); err != nil {
		t.Fatal(err)
	}
	if got := args(blur.Game); len(got) != 0 {
		t.Errorf("the user's choice is overridden: %v", got)
	}
}

func TestXeniaGameDefaultsAreValuesItOffers(t *testing.T) {
	for game, defaults := range xeniaEdge.games {
		if _, err := xeniaEdge.file(Home{}, game); err != nil {
			t.Error(err)
		}
		for key, value := range defaults {
			i := slices.IndexFunc(xeniaEnums, func(e xeniaEnum) bool { return e.key == key })
			if i < 0 || xeniaEnums[i].values[value] == "" {
				t.Errorf("%s: %s=%s is not offered", game, key, value)
			}
		}
	}
}

// xeniaSignedIn returns the XUID Xenia's config signs in on player 1.
func xeniaSignedIn(t *testing.T, home Home) string {
	t.Helper()
	data, _ := os.ReadFile(xeniaEdge.toml(home))
	raw, _ := toml.Parse(data).Get("Profiles", "logged_profile_slot_0_xuid")
	return toml.Unquote(raw)
}

// writeXeniaProfile writes a profile named gamertag, or a folder with no Account when gamertag is "".
func writeXeniaProfile(t *testing.T, content, xuid, gamertag string) {
	t.Helper()
	dir := xeniaProfileDir(content, xuid)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if gamertag != "" {
		writeXeniaFile(t, filepath.Join(dir, "Account"), string(xeniaAccount(gamertag)))
	}
}

func TestXeniaPrepareSignsInAProfileItMakes(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	if err := (XeniaEdge{}).Prepare(home); err != nil {
		t.Fatal(err)
	}
	content := filepath.Join(home.Data, "Xenia", "content")
	profiles, err := xeniaProfiles(content)
	if err != nil || len(profiles) != 1 || !strings.HasPrefix(profiles[0], "E03") {
		t.Fatalf("profiles %v, %v; want one", profiles, err)
	}
	data, _ := os.ReadFile(filepath.Join(xeniaProfileDir(content, profiles[0]), "Account"))
	if tag, ok := xeniaGamertagOf(data); !ok || tag != "Armcade" {
		t.Errorf("account %q, decrypted %v", tag, ok)
	}
	config, _ := os.ReadFile(xeniaEdge.toml(home))
	want := "[General]\ndiscord = false\ncheck_for_updates = false\n\n[Profiles]\nlogged_profile_slot_0_xuid = \"" + profiles[0] + "\"\n"
	if string(config) != want {
		t.Errorf("config %q, want %q", config, want)
	}

	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(xeniaEdge.toml(home), old, old); err != nil {
		t.Fatal(err)
	}
	if err := (XeniaEdge{}).Prepare(home); err != nil {
		t.Fatal(err)
	}
	again, _ := os.ReadDir(content)
	if info, _ := os.Stat(xeniaEdge.toml(home)); len(again) != 1 || !info.ModTime().Equal(old) {
		t.Errorf("second Prepare made %v, config modified %v", again, info.ModTime())
	}
}

func TestXeniaPrepareSignsInTheUsersProfile(t *testing.T) {
	for name, signed := range map[string]string{
		"none signed in":   `""`,
		"another gone":     `"E0300000DEADBEEF"`,
		"its own, in case": `"e030000012345678"`,
	} {
		home := Home{Config: t.TempDir(), Data: t.TempDir()}
		content := filepath.Join(home.Data, "Xenia", "content")
		writeXeniaProfile(t, content, "E030000012345678", "Me")
		// Title updates live under the zero XUID, which is no profile.
		if err := os.MkdirAll(filepath.Join(content, "0000000000000000", "4D5307E6"), 0o755); err != nil {
			t.Fatal(err)
		}
		writeXeniaFile(t, xeniaEdge.toml(home), "[Profiles]\nlogged_profile_slot_0_xuid = "+signed+
			"                    \t# XUID of the profile to load on boot in slot 0\n")
		if err := (XeniaEdge{}).Prepare(home); err != nil {
			t.Fatal(err)
		}
		entries, _ := os.ReadDir(content)
		want := "E030000012345678"
		if signed == `"e030000012345678"` {
			want = "e030000012345678" // Xenia reads it as hexadecimal: left as it is
		}
		if got := xeniaSignedIn(t, home); len(entries) != 2 || got != want {
			t.Errorf("%s: content %v, signed in %q", name, entries, got)
		}
	}
}

// A profile folder without its Account, as a creation cut short leaves, is no profile to Xenia: another is made.
func TestXeniaPrepareMakesAProfileWhenTheOnlyOneIsBroken(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	content := filepath.Join(home.Data, "Xenia", "content")
	writeXeniaProfile(t, content, "E030000012345678", "")
	if err := (XeniaEdge{}).Prepare(home); err != nil {
		t.Fatal(err)
	}
	profiles, _ := xeniaProfiles(content)
	if len(profiles) != 1 || profiles[0] == "E030000012345678" || xeniaSignedIn(t, home) != profiles[0] {
		t.Errorf("profiles %v, signed in %q", profiles, xeniaSignedIn(t, home))
	}
}

func TestXeniaPrepareFindsProfilesInTheContentRootItIsGiven(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	writeXeniaProfile(t, filepath.Join(home.Data, "Xenia", "elsewhere"), "E030000012345678", "Me")
	writeXeniaFile(t, xeniaEdge.toml(home), "[Storage]\ncontent_root = \"elsewhere\"\n")
	if err := (XeniaEdge{}).Prepare(home); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home.Data, "Xenia", "content")); !errors.Is(err, fs.ErrNotExist) ||
		xeniaSignedIn(t, home) != "E030000012345678" {
		t.Errorf("content folder made: %v; signed in %q", err, xeniaSignedIn(t, home))
	}
}

// xeniaGamertagOf returns the gamertag of an Account file; ok is false when it does not decrypt or is not offline.
func xeniaGamertagOf(data []byte) (gamertag string, ok bool) {
	info, ok := xeniaDecryptAccount(data)
	if !ok || binary.BigEndian.Uint32(info) != 0 { // reserved flags: no Live, no passcode
		return "", false
	}
	units := make([]uint16, 0, xeniaGamertagUnits)
	for i := range xeniaGamertagUnits {
		u := binary.BigEndian.Uint16(info[xeniaGamertagAt+2*i:])
		if u == 0 {
			break
		}
		units = append(units, u)
	}
	return string(utf16.Decode(units)), true
}

func TestXeniaAccountTruncatesALongGamertag(t *testing.T) {
	if tag, ok := xeniaGamertagOf(xeniaAccount("A gamertag far too long")); !ok || tag != "A gamertag far " {
		t.Errorf("gamertag %q, %v", tag, ok)
	}
}

// xeniaConfig is the part of a config Xenia writes that settings touch, each key with its description.
const xeniaConfig = "[Console]\n" +
	"user_language = 1                                 \t# User language ID.\n" +
	"                                                  \t#   1=en  2=ja  3=de\n" +
	"\n" +
	"widescreen = true                                 \t# Toggles between 16:9 and 4:3 aspect ratio.\n" +
	"\n" +
	"[Display]\n" +
	"postprocess_scaling_and_sharpening = \"\"           \t# Post-processing effect to use.\n" +
	"postprocess_antialiasing = \"\"                     \t# Post-processing anti-aliasing effect.\n" +
	"\n" +
	"[GPU]\n" +
	"anisotropic_override = -1                         \t# Forces anisotropic filtering.\n" +
	"draw_resolution_scale_x = 1                       \t# Integer pixel width scale.\n" +
	"draw_resolution_scale_y = 1                       \t# Integer pixel height scale.\n" +
	"async_shader_compilation = true                   \t# Compile shaders in background threads.\n" +
	"alu_round_toward_zero = true                      \t# Round shader ALU results toward zero.\n"

func TestXeniaReadsWhatItWrote(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	writeXeniaFile(t, xeniaEdge.toml(home), xeniaConfig)
	got, err := XeniaEdge{}.ReadSettings(home, Place{})
	want := map[string]string{
		config.RenderScale: "1", config.Language: "en-US", config.AspectRatio: "16:9", xeniaUpscaler: "bilinear",
		config.AsyncShaders: "on", xeniaRounding: "on", xeniaAnisotropic: "auto", xeniaAntialiasing: "off",
	}
	if err != nil || !maps.Equal(got, want) {
		t.Errorf("read %v, %v; want %v", got, err, want)
	}
}

func TestXeniaAppliesAndResetsSettings(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	writeXeniaFile(t, xeniaEdge.toml(home), xeniaConfig)
	set := map[string]string{
		config.RenderScale: "2", config.Language: "es-ES", config.AspectRatio: "4:3", xeniaUpscaler: "fsr",
		config.AsyncShaders: "off", xeniaRounding: "off", xeniaAnisotropic: "16", xeniaAntialiasing: "fxaa",
	}
	if err := (XeniaEdge{}).ApplySettings(home, Place{}, set); err != nil {
		t.Fatal(err)
	}
	got, err := XeniaEdge{}.ReadSettings(home, Place{})
	if err != nil || !maps.Equal(got, set) {
		t.Errorf("read %v, %v; want %v", got, err, set)
	}
	data, _ := os.ReadFile(xeniaEdge.toml(home))
	want := strings.NewReplacer( // each value changed in place: its description stays
		"user_language = 1 ", "user_language = 5 ",
		"widescreen = true ", "widescreen = false ",
		`postprocess_scaling_and_sharpening = "" `, `postprocess_scaling_and_sharpening = "fsr" `,
		`postprocess_antialiasing = "" `, `postprocess_antialiasing = "fxaa" `,
		"anisotropic_override = -1 ", "anisotropic_override = 5 ",
		"async_shader_compilation = true ", "async_shader_compilation = false ",
		"alu_round_toward_zero = true ", "alu_round_toward_zero = false ",
		"draw_resolution_scale_x = 1 ", "draw_resolution_scale_x = 2 ",
		"draw_resolution_scale_y = 1 ", "draw_resolution_scale_y = 2 ",
	).Replace(xeniaConfig)
	if string(data) != want {
		t.Errorf("config:\n%s\nwant\n%s", data, want)
	}

	reset := map[string]string{config.RenderScale: "", config.Language: "", config.AspectRatio: "", xeniaUpscaler: "",
		config.AsyncShaders: "", xeniaRounding: "", xeniaAnisotropic: "", xeniaAntialiasing: ""}
	if err := (XeniaEdge{}).ApplySettings(home, Place{}, reset); err != nil {
		t.Fatal(err)
	}
	if got, err := (XeniaEdge{}).ReadSettings(home, Place{}); err != nil || len(got) != 0 {
		t.Errorf("after reset: %v, %v", got, err)
	}
}

// Xendroid+ writes its defaults by name where Xenia Edge leaves them empty.
func TestXeniaReadsADefaultWrittenByName(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	writeXeniaFile(t, xendroidPlus.toml(home),
		"[Display]\npostprocess_antialiasing = \"none\"\npostprocess_scaling_and_sharpening = \"bilinear\"\n")
	got, err := XendroidPlus{}.ReadSettings(home, Place{})
	if want := map[string]string{xeniaAntialiasing: "off", xeniaUpscaler: "bilinear"}; err != nil || !maps.Equal(got, want) {
		t.Errorf("read %v, %v; want %v", got, err, want)
	}
}

func TestXeniaReadsAScaleItDoesNotOfferAsStored(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	writeXeniaFile(t, xeniaEdge.toml(home), "[GPU]\ndraw_resolution_scale_x = 4\ndraw_resolution_scale_y = 4\n")
	got, err := XeniaEdge{}.ReadSettings(home, Place{})
	if want := map[string]string{config.StoredKey(config.RenderScale): "4"}; err != nil || !maps.Equal(got, want) {
		t.Errorf("read %v, %v; want %v", got, err, want)
	}
}

func TestXeniaKeepsAGamesSettingsInItsOwnConfig(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	game := Place{Game: "xbox360:4D5307E6"}
	if err := (XeniaEdge{}).ApplySettings(home, game, map[string]string{config.RenderScale: "3"}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(home.Data, "Xenia", "config", "4D5307E6.config.toml"))
	if want := "[GPU]\ndraw_resolution_scale_x = 3\ndraw_resolution_scale_y = 3\n"; string(data) != want {
		t.Errorf("game config %q, want %q", data, want)
	}
	if _, err := os.Stat(xeniaEdge.toml(home)); !os.IsNotExist(err) {
		t.Errorf("Xenia's own config was written: %v", err)
	}
	if got, err := (XeniaEdge{}).ReadSettings(home, game); err != nil || got[config.RenderScale] != "3" || len(got) != 1 {
		t.Errorf("game read %v, %v", got, err)
	}
	for _, bad := range []string{"ps3:BLUS30187", "xbox360:", "xbox360:../x", "xbox360:4d5307e6", "xbox360:4D5307E"} {
		if _, err := (XeniaEdge{}).ReadSettings(home, Place{Game: bad}); err == nil {
			t.Errorf("%s: read", bad)
		}
	}
}

func writeXeniaFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
