package cli

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/archive/archivetest"
	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

var updateGolden = flag.Bool("update", false, "rewrite the golden files of the JSON contract")

var timestamp = regexp.MustCompile(`"\d{4}-\d\d-\d\dT[^"]+Z"`)

// TestJSONContract pins what every command prints with --json, as the plugin reads it: a change to a golden file
// in testdata/contract is a change to the contract (docs/cli.md#output). Run with -update to rewrite them.
func TestJSONContract(t *testing.T) {
	dirs := testDirs(t)
	roms := gameDir(t)
	mk8 := filepath.Join(roms, "Mario Kart 8 Deluxe (Europe).nsp")
	// Archives are screened even in the fast listing: a DS game's is listed, one of anything else is not.
	write(t, filepath.Join(roms, "Mario Kart DS (Europe).zip"), string(systemstest.Zip(map[string]string{
		"Mario Kart DS (Europe).nds": string(systemstest.NDSHeader("AMCP", "MARIOKARTDS", 0))})))
	write(t, filepath.Join(roms, "Mario Kart DS (Japan).7z"), string(archivetest.SevenZip(t, "lzma2.7z")))
	write(t, filepath.Join(roms, "manuals.zip"), string(systemstest.Zip(map[string]string{"manual.pdf": "pdf"})))
	// An update and a DLC of Mario Kart 8 Deluxe: items of their own, under its extras in games show.
	write(t, filepath.Join(roms, "Mario Kart 8 Deluxe [0100152000022800][v393216].nsp"),
		string(systemstest.SwitchGame("0100152000022800")))
	write(t, filepath.Join(roms, "Mario Kart 8 Deluxe Booster Course Pass [0100152000023001][v0].nsp"),
		string(systemstest.SwitchGame("0100152000023001")))
	// Two multi-disc games in a folder of their own: one armcade works out from its discs' names, whose .m3u is not
	// written, and one whose .m3u the user wrote.
	sets, killer7, _ := setDir(t)
	write(t, filepath.Join(sets, "Baten Kaitos (Europe) (Disc 1).iso"), gcDisc("GKBPAF", 1))
	write(t, filepath.Join(sets, "Baten Kaitos (Europe) (Disc 2).iso"), gcDisc("GKBPAF", 2))
	write(t, filepath.Join(sets, "Baten Kaitos.m3u"),
		"Baten Kaitos (Europe) (Disc 1).iso\nBaten Kaitos (Europe) (Disc 2).iso\n")
	// A PSP game and its DLC, a folder as on the PSP's memory stick: an item of its own, under the game's extras.
	psp, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rockBand := filepath.Join(psp, "Rock Band Unplugged (USA).iso")
	write(t, rockBand, string(systemstest.PSPDisc("ULUS10418")))
	for rel, data := range systemstest.PSPDLCFiles("ULUS10418", "Kryptonite: Rock Band Unplugged Song") {
		write(t, filepath.Join(psp, "ULUS10418", rel), data)
	}
	// A 3DS game, its update's CIA and a DLC's: items of their own; a CIA is copied unpacked, as Azahar installs it.
	// (Its games show is not pinned: no 3DS emulator runs on x86_64, where the goldens are made.)
	n3ds, n3dsErr := filepath.EvalSymlinks(t.TempDir())
	if n3dsErr != nil {
		t.Fatal(n3dsErr)
	}
	const sun = 0x0004000000164800
	write(t, filepath.Join(n3ds, "Pokemon Sun.cxi"), string(systemstest.NCCH(sun, true)))
	sunUpdate := filepath.Join(n3ds, "0004000E00164800 Pokemon Sun (v2.4.0).cia")
	write(t, sunUpdate, string(systemstest.N3DSCIA(0x0004000E00164800, 2112, systemstest.N3DSUpdate(sun, true))))
	write(t, filepath.Join(n3ds, "Pokemon Sun Festival Plaza.cia"),
		string(systemstest.N3DSCIA(0x0004008C00164800, 16, systemstest.N3DSDLC(sun, 1))))
	keys := filepath.Join(t.TempDir(), "prod.keys")
	write(t, keys, "header_key = 00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff\n")
	// Set in Dolphin's own menu to a value armcade has none for (Custom): it reads as native, not as the default.
	write(t, filepath.Join(dirs.UserConfig, "dolphin-emu", "GFX.ini"), "[Settings]\nAspectRatio = 4\n")
	// RetroArch's slang presets, as its resources bring them: the values of video_shader.
	for _, preset := range []string{"crt/zfast-crt.slangp", "handheld/dot.slangp"} {
		write(t, filepath.Join(dirs.UserData, "retroarch", "shaders", preset), "shaders = \"1\"\n")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	replacer := strings.NewReplacer(filepath.Dir(dirs.UserData), "$HOME", roms, "$ROMS", sets, "$SETS", n3ds, "$N3DS", psp, "$PSP",
		filepath.Dir(keys), "$DUMPS",
		`"`+string(platform.Current())+`"`, `"$ARCH"`, "-"+string(platform.Current())+"/", "-$ARCH/")

	steps := []struct {
		name string
		args []string
	}{
		{"device-show", []string{"device", "show"}},
		{"doctor", []string{"doctor"}},
		{"emulators-list-empty", []string{"emulators", "list"}},
		{"emulators-install", []string{"emulators", "install", "eden", "--from", self, "--version", "v1"}},
		{"emulators-files-add", []string{"emulators", "files", "add", "eden", "prod_keys=" + keys}},
		{"emulators-files-list", []string{"emulators", "files", "list", "eden"}},
		{"emulators-files-list-core", []string{"emulators", "files", "list", "retroarch", "--core", "swanstation"}},
		{"emulators-files-list-set", []string{"emulators", "files", "list", "retroarch", "--core", "mednafen_saturn"}},
		{"emulators-files-list-core-systems", []string{"emulators", "files", "list", "retroarch", "--core", "genesis_plus_gx"}},
		{"emulators-files-list-system", []string{"emulators", "files", "list", "retroarch", "--core", "genesis_plus_gx",
			"--system", "segacd"}},
		{"emulators-files-list-system-none", []string{"emulators", "files", "list", "retroarch", "--core", "genesis_plus_gx",
			"--system", "megadrive"}},
		{"emulators-list", []string{"emulators", "list"}},
		{"emulators-show", []string{"emulators", "show", "eden"}},
		{"config-set", []string{"config", "set", "--emulator", "eden", "language", "es-ES"}},
		{"config-get", []string{"config", "get", "--emulator", "eden", "language"}},
		{"config-specs", []string{"config", "specs", "--emulator", "eden"}},
		{"config-get-stored", []string{"config", "get", "--emulator", "dolphin", "aspect_ratio"}},
		{"config-specs-stored", []string{"config", "specs", "--emulator", "dolphin"}},
		{"config-set-system", []string{"config", "set", "--emulator", "dolphin", "--system", "wii", "language", "es-ES"}},
		{"config-specs-system", []string{"config", "specs", "--emulator", "dolphin", "--system", "wii"}},
		{"config-specs-frontend", []string{"config", "specs", "--emulator", "retroarch"}},
		{"config-set-core", []string{"config", "set", "--emulator", "retroarch", "--core", "swanstation", "render_scale", "4"}},
		{"config-set-preset", []string{"config", "set", "--emulator", "retroarch", "--core", "swanstation", "video_shader",
			"crt/zfast-crt.slangp"}},
		{"config-specs-core", []string{"config", "specs", "--emulator", "retroarch", "--core", "swanstation"}},
		{"config-options", []string{"config", "options", "video_shader", "--emulator", "retroarch", "--core", "snes9x"}},
		{"config-set-game", []string{"config", "set", "--emulator", "eden", "--game", mk8, "render_scale", "2"}},
		{"config-specs-game", []string{"config", "specs", "--emulator", "eden", "--game", mk8}},
		{"systems-use", []string{"systems", "use", "switch", "eden-nightly"}}, // a system's own choice, not the catalog default
		{"systems-list", []string{"systems", "list"}},
		{"games-use", []string{"games", "use", mk8, "eden"}},
		{"games-list", []string{"games", "list", roms}},
		{"games-list-long", []string{"games", "list", roms, "--long"}},
		{"games-list-extras", []string{"games", "list", roms, "--long", "--kind", "update,dlc"}},
		// A path given that is gone is an item where it comes; with --all, the files of no system come last.
		{"games-list-all", []string{"games", "list", roms, filepath.Join(roms, "gone"), "--long", "--all", "--kind", "game"}},
		{"games-show", []string{"games", "show", mk8}},
		{"games-copy", []string{"games", "copy", mk8, filepath.Join(roms, "copy")}},
		{"games-remove", []string{"games", "remove", filepath.Join(roms, "copy", "Mario Kart 8 Deluxe (Europe).nsp")}},
		// A disc set is one game, its path an .m3u: first of its files when written, else no file of it.
		{"games-list-long-group-discs", []string{"games", "list", sets, "--long", "--group-discs"}},
		{"games-show-set", []string{"games", "show", killer7}},
		{"games-copy-set", []string{"games", "copy", killer7, filepath.Join(sets, "copy")}},
		// A PSP DLC folder: DLC by its name already, its game's by content; copied whole into an updates folder.
		{"games-list-psp", []string{"games", "list", psp}},
		{"games-list-extras-psp", []string{"games", "list", psp, "--long", "--kind", "update,dlc"}},
		{"games-show-psp", []string{"games", "show", rockBand}},
		{"games-copy-dlc", []string{"games", "copy", filepath.Join(psp, "ULUS10418"), filepath.Join(psp, "updates")}},
		// 3DS updates and DLC: by the title ID in the name, else as games until read; by their CIA's TMD with --long.
		{"games-list-n3ds", []string{"games", "list", n3ds}},
		{"games-list-extras-n3ds", []string{"games", "list", n3ds, "--long", "--kind", "update,dlc"}},
		{"games-copy-n3ds", []string{"games", "copy", sunUpdate, filepath.Join(n3ds, "updates")}},
		{"run-last-none", []string{"run", "--last"}},
		{"error-setting-invalid", []string{"config", "set", "--emulator", "eden", "language", "klingon"}},
		{"error-setting-invalid-preset", []string{"config", "set", "--emulator", "retroarch", "--core", "swanstation",
			"video_shader", "crt/gone.slangp"}},
		{"error-system-file-unknown", []string{"emulators", "files", "add", "eden", "bios=" + roms}},
	}
	for _, s := range steps {
		r := runIn(t, dirs, append([]string{"--json"}, s.args...)...)
		golden(t, s.name, s.args, timestamp.ReplaceAllLiteralString(replacer.Replace(r.stdout), `"$TIME"`))
	}

	// A Flatpak the user installed is listed as found: version from its commit, install "flatpak".
	flatpakDirs := testDirs(t)
	env := testEnv(flatpakDirs)
	withFlatpak(t, env, "dolphin-flatpak", "dolphin", "org.DolphinEmu.dolphin-emu")
	args := []string{"emulators", "list"}
	r := runEnv(t, env, nil, append([]string{"--json"}, args...)...)
	golden(t, "emulators-list-flatpak", args, timestamp.ReplaceAllLiteralString(replacer.Replace(r.stdout), `"$TIME"`))

	contractNUP(t)
}

// contractNUP pins what the commands print of NUP files: a game's version and its own problems, and the format
// errors. Banana Native is given a build for the test's arch, so the build can be installed from the test binary.
func contractNUP(t *testing.T) {
	t.Helper()
	dirs := testDirs(t)
	dirs.Home = filepath.Join(filepath.Dir(dirs.UserData), "home")
	device := newBananaDevice(t, dirs)
	env := device.env

	roms := t.TempDir()
	// A base and the update it needs: the game's version is the update's.
	bananza := filepath.Join(roms, "Donkey Kong Bananza [040074A01BF12000][v458752].nup")
	write(t, bananza, string(systemstest.NUP(systemstest.NUPPackage{TitleID: 0x040074A01BF12000},
		systemstest.NUPPackage{TitleID: 0x040074A01BF12000, Version: 458752, Kind: 1})))
	// A Switch game, outside the folder listed: Eden runs the Switch's games, but reads no NUP file.
	wonder := filepath.Join(t.TempDir(), "Super Mario Bros. Wonder [010015100B514000][v0].nup")
	write(t, wonder, string(systemstest.NUP(systemstest.NUPPackage{TitleID: 0x010015100B514000})))
	// Eden runs a package as it is; and a NUP file named without its title ID, which Banana Native's launcher needs.
	mk8 := filepath.Join(filepath.Dir(wonder), "Mario Kart 8 Deluxe (Europe).nsp")
	write(t, mk8, string(systemstest.SwitchGame("0100152000022000")))
	unnamed := filepath.Join(filepath.Dir(wonder), "Donkey Kong Bananza.nup")
	write(t, unnamed, string(systemstest.NUP(systemstest.NUPPackage{TitleID: 0x040074A01BF12000})))
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	replacer := strings.NewReplacer(filepath.Dir(dirs.UserData), "$HOME", roms, "$ROMS", filepath.Dir(wonder), "$SWITCH",
		`"`+string(platform.Current())+`"`, `"$ARCH"`)
	steps := []struct {
		name string // "" for a step that prepares the next ones
		args []string
	}{
		// Banana Native not installed: the game is not prepared (game_not_prepared).
		{"games-show-nup", []string{"games", "show", bananza}},
		{"games-list-long-nup", []string{"games", "list", roms, "--long"}},
		// Installed, a build with no host for the game: game_unsupported.
		{"", []string{"emulators", "install", "banana-native", "--from", self, "--version", "v1"}},
		{"games-show-nup-unsupported", []string{"games", "show", bananza}},
		{"error-format-unsupported", []string{"games", "use", wonder, "eden"}},
		{"error-format-unsupported-system", []string{"systems", "use", "switch", "banana-native"}},
		// Preparing: what stops it, each with its code, then the job and the game it leaves ready.
		{"error-prepare-unsupported", []string{"games", "prepare", mk8}},
		{"error-game-name-invalid", []string{"games", "prepare", unnamed}},
		// Its own interface is dialogs a controller cannot answer: it is not opened.
		{"error-open-unsupported", []string{"emulators", "open", "banana-native"}},
	}
	run := func(name string, args ...string) {
		t.Helper()
		r := runEnv(t, env, nil, append([]string{"--json"}, args...)...)
		if name != "" {
			golden(t, name, args, timestamp.ReplaceAllLiteralString(replacer.Replace(r.stdout), `"$TIME"`))
		}
	}
	for _, s := range steps {
		run(s.name, s.args...)
	}
	contractPrepare(t, device, bananza, roms, run)

	// Peanuts Native lists the versions of each game it runs: this one is another.
	app := device.installBuild("peanuts-native", "010015100B514000")
	write(t, filepath.Join(app, "usr", "share", "peanutsnative", "games.tsv"),
		"010015100B514000\t65536\t1.0.1\tSuper Mario Bros. Wonder\n")
	run("", "games", "use", wonder, "peanuts-native")
	run("error-game-version-unsupported", "games", "prepare", wonder)
	// Chosen for the whole system, it has no host for this game: the system's default runs it.
	run("", "systems", "use", "switch", "peanuts-native")
	run("games-show-passed-over", "games", "show", mk8)

	// On a device no emulator reads NUP files for: the catalog without Banana Native and its fork.
	without, err := catalog.Embedded{}.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	delete(without.Emulators, "banana-native")
	delete(without.Emulators, "peanuts-native")
	env = testEnv(testDirs(t))
	env.Catalog = fixedCatalog(without)
	args := []string{"games", "show", wonder}
	r := runEnv(t, env, nil, append([]string{"--json"}, args...)...)
	golden(t, "games-show-format-unsupported", args, replacer.Replace(r.stdout))
}

// contractPrepare pins the job that prepares game, in roms, on device, where Banana Native is installed: its errors
// that need the launcher or something running, its progress and result, and what the game then shows. run runs a
// command and checks its golden.
func contractPrepare(t *testing.T, device bananaDevice, game, roms string, run func(name string, args ...string)) {
	t.Helper()
	if runtime.GOOS != "linux" {
		return // the launcher is a Linux AppImage's
	}
	app := device.install("040074A01BF12000")
	prepare := []string{"games", "prepare", game}
	t.Run("busy", func(t *testing.T) { // the lock is held until this subtest ends
		bananaDevice{t, device.env}.lock()
		run("error-prepare-busy", prepare...)
	})
	t.Run("running", func(t *testing.T) { // so is the game
		startHost(t, app)
		run("error-game-running", prepare...)
	})
	device.launcher(app, "printf 'stage: reading the game\\nprogress 1 4 translate\\nbad module main\\n' > \"$LOGF\"\nexit 1\n")
	run("error-prepare-failed", prepare...)
	device.launcher(app, preparedBody)
	run("games-prepare", prepare...)
	run("games-show-nup-prepared", "games", "show", game)
	run("games-list-long-nup-prepared", "games", "list", roms, "--long")
	run("games-remove-nup-prepared", "games", "remove", game)
}

// golden checks out, what args printed, against testdata/contract/<name>.json, or rewrites it with -update.
func golden(t *testing.T, name string, args []string, out string) {
	t.Helper()
	got := indent(t, out)
	path := filepath.Join("testdata", "contract", name+".json")
	if *updateGolden {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%s: %v (run go test ./internal/cli -run TestJSONContract -update)", name, err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s: %v printed\n%s\nwant (%s)\n%s", name, args, got, path, want)
	}
}

// indent pretty-prints each JSON line, so golden files read and diff well.
func indent(t *testing.T, out string) []byte {
	t.Helper()
	var b bytes.Buffer
	for line := range strings.Lines(out) {
		if err := json.Indent(&b, []byte(strings.TrimSpace(line)), "", "  "); err != nil {
			t.Fatalf("not JSON: %q", line)
		}
		b.WriteByte('\n')
	}
	return b.Bytes()
}
