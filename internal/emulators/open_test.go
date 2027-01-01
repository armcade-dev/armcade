package emulators

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// openable returns the adapters whose own interface is opened with no game.
func openable() []Emulator {
	var out []Emulator
	for _, e := range All() {
		if _, ok := e.(Openable); ok {
			out = append(out, e)
		}
	}
	return out
}

// Every emulator has an interface a controller drives but Banana Native and its fork: their launcher asks with dialogs
// none answers.
func TestEveryEmulatorButBananaNativeAndItsForkIsOpenable(t *testing.T) {
	for _, e := range All() {
		b := Build{ID: e.ID(), Emulator: e}
		if got, want := b.Openable(), e.ID() != "banana-native" && e.ID() != "peanuts-native"; got != want {
			t.Errorf("%s: openable %v, want %v", e.ID(), got, want)
		}
	}
}

// Every openable adapter opens its own interface: its executable, no game and none of a game's flags, in the
// environment its games run in.
func TestOpenCommandStartsTheEmulatorsOwnInterface(t *testing.T) {
	home := Home{Config: "/home/armada/.config", Data: "/home/armada/.local/share"}
	game := LaunchRequest{Executable: "/e/AppRun", Game: "/g/game.iso", Core: "/c/core.so", Home: home}
	for _, e := range openable() {
		open := e.(Openable).OpenCommand(LaunchRequest{Executable: "/e/AppRun", Home: home})
		if len(open.Args) == 0 || open.Args[0] != "/e/AppRun" {
			t.Fatalf("%s: command %+v, want its executable first", e.ID(), open)
		}
		if want := e.Command(game).Env; !slices.Equal(open.Env, want) {
			t.Errorf("%s: env %q, want its games' %q", e.ID(), open.Env, want)
		}
		for _, flag := range []string{"-b", "-e", "-f", "-g", "-batch", "-nogui", "--no-gui", "-fullscreen", "--fullscreen"} {
			if slices.Contains(open.Args, flag) {
				t.Errorf("%s: command %q carries %s, a game's flag", e.ID(), open.Args, flag)
			}
		}
	}
}

// A Qt interface is scaled for the device's screen; the others scale themselves.
func TestOpenCommandScalesQtInterfaces(t *testing.T) {
	qt := []string{"eden", "dolphin", "armsx2", "pcsx2", "duckstation", "rpcs3", "melonds", "azahar"}
	for _, e := range openable() {
		open := e.(Openable).OpenCommand
		plain := open(LaunchRequest{Executable: "/e/AppRun", UIScale: 1})
		scaled := open(LaunchRequest{Executable: "/e/AppRun", UIScale: 1.5})
		want := plain.Env
		if slices.Contains(qt, e.ID()) {
			want = slices.Concat(plain.Env, []string{"QT_SCALE_FACTOR=1.5"})
		}
		if !slices.Equal(scaled.Env, want) {
			t.Errorf("%s: env %q, want %q", e.ID(), scaled.Env, want)
		}
		if slices.ContainsFunc(plain.Env, func(v string) bool { return strings.HasPrefix(v, "QT_SCALE_FACTOR=") }) {
			t.Errorf("%s: env %q sets a scale of 1", e.ID(), plain.Env)
		}
	}
}

// Dolphin asks whether to report usage statistics on each start until answered, with a dialog no pad answers.
func TestDolphinOpensWithoutAskingForUsageStatistics(t *testing.T) {
	open := Dolphin{}.OpenCommand(LaunchRequest{Executable: "/e/AppRun"})
	if want := []string{"/e/AppRun", "-C", "Dolphin.Analytics.PermissionAsked=True"}; !slices.Equal(open.Args, want) {
		t.Errorf("command %q, want %q", open.Args, want)
	}
}

func TestXeniaOpensOnItsGamesStorageRoot(t *testing.T) {
	home := Home{Data: "/home/armada/.local/share"}
	open := XeniaEdge{}.OpenCommand(LaunchRequest{Executable: "/e/AppRun", Home: home})
	if want := []string{"/e/AppRun", "--storage_root=" + xeniaEdge.root(home)}; !slices.Equal(open.Args, want) {
		t.Errorf("command %q, want %q", open.Args, want)
	}
}

func TestRetroArchOpensItsMenuOnArmcadesConfig(t *testing.T) {
	home := Home{Config: "/home/armada/.config"}
	open := RetroArch{}.OpenCommand(LaunchRequest{Executable: "/e/AppRun", Home: home})
	want := []string{"/e/AppRun", "--config", retroarchBaseCfg(home), "--appendconfig", retroarchArmcadeCfg(home)}
	if !slices.Equal(open.Args, want) {
		t.Errorf("command %q, want %q", open.Args, want)
	}
}

// Each emulator's game list gets the folders after the user's own, each once, as the emulator writes them; an
// emulator that adds its own entries to an empty list (Eden's NAND and SD card, Azahar's installed titles) keeps them.
func TestAddGameDirsWritesEachEmulatorsList(t *testing.T) {
	tests := []struct {
		name     string
		emulator GameDirs
		file     string // under the home's config or data, as the emulator keeps it
		data     bool   // file is under the data folder
		in, want string
	}{
		{
			name: "dolphin, new", emulator: Dolphin{}, file: "dolphin-emu/Dolphin.ini",
			want: "[General]\nISOPath0=/r/ROMs/gamecube\nISOPath1=/r/ROMs/wii\nISOPaths=2\n",
		},
		{
			name: "dolphin, the user's kept", emulator: Dolphin{}, file: "dolphin-emu/Dolphin.ini",
			in:   "[General]\nISOPaths=2\nISOPath0=/mine\nISOPath1=/r/ROMs/wii\n",
			want: "[General]\nISOPaths=3\nISOPath0=/mine\nISOPath1=/r/ROMs/wii\nISOPath2=/r/ROMs/gamecube\n",
		},
		{
			name: "armsx2", emulator: ARMSX2{}, file: "ARMSX2/inis/PCSX2.ini",
			in:   "[GameList]\nRecursivePaths=/mine\nPaths=/r/ROMs/wii\n",
			want: "[GameList]\nRecursivePaths=/mine\nRecursivePaths=/r/ROMs/gamecube\nPaths=/r/ROMs/wii\n",
		},
		{
			name: "pcsx2, its own root", emulator: PCSX2{}, file: "PCSX2/inis/PCSX2.ini",
			want: "[GameList]\nRecursivePaths=/r/ROMs/gamecube\nRecursivePaths=/r/ROMs/wii\n",
		},
		{
			name: "duckstation", emulator: DuckStation{}, file: "duckstation/settings.ini", data: true,
			want: "[GameList]\nRecursivePaths=/r/ROMs/gamecube\nRecursivePaths=/r/ROMs/wii\n",
		},
		{
			name: "eden, new", emulator: Eden{}, file: "eden/qt-config.ini",
			want: "[UI]\n" +
				"Paths\\gamedirs\\1\\path=SDMC\nPaths\\gamedirs\\2\\path=UserNAND\nPaths\\gamedirs\\3\\path=SysNAND\n" +
				"Paths\\gamedirs\\4\\path=\"/r/ROMs/gamecube\"\nPaths\\gamedirs\\4\\deep_scan\\default=false\n" +
				"Paths\\gamedirs\\4\\deep_scan=true\n" +
				"Paths\\gamedirs\\5\\path=\"/r/ROMs/wii\"\nPaths\\gamedirs\\5\\deep_scan\\default=false\n" +
				"Paths\\gamedirs\\5\\deep_scan=true\n" +
				"Paths\\gamedirs\\size=5\n",
		},
		{
			// Eden leaves the keys of an entry past size when its list shrinks: a stale default would win.
			name: "eden, stale entries past the size", emulator: Eden{}, file: "eden/qt-config.ini",
			in: "[UI]\nPaths\\gamedirs\\1\\path=SDMC\nPaths\\gamedirs\\size=1\n" +
				"Paths\\gamedirs\\2\\path=/gone\nPaths\\gamedirs\\2\\deep_scan\\default=true\n" +
				"Paths\\gamedirs\\2\\deep_scan=false\nPaths\\gamedirs\\2\\expanded=false\n",
			want: "[UI]\nPaths\\gamedirs\\1\\path=SDMC\nPaths\\gamedirs\\size=3\n" +
				"Paths\\gamedirs\\2\\path=\"/r/ROMs/gamecube\"\nPaths\\gamedirs\\2\\deep_scan\\default=false\n" +
				"Paths\\gamedirs\\2\\deep_scan=true\n" +
				"Paths\\gamedirs\\3\\path=\"/r/ROMs/wii\"\nPaths\\gamedirs\\3\\deep_scan\\default=false\n" +
				"Paths\\gamedirs\\3\\deep_scan=true\n",
		},
		{
			name: "azahar, the user's kept", emulator: Azahar{}, file: "azahar-emu/qt-config.ini",
			in: "[UI]\nPaths\\gamedirs\\1\\path=INSTALLED\nPaths\\gamedirs\\2\\path=\"/r/ROMs/wii\"\n" +
				"Paths\\gamedirs\\size=2\n",
			want: "[UI]\nPaths\\gamedirs\\1\\path=INSTALLED\nPaths\\gamedirs\\2\\path=\"/r/ROMs/wii\"\n" +
				"Paths\\gamedirs\\size=3\n" +
				"Paths\\gamedirs\\3\\path=\"/r/ROMs/gamecube\"\nPaths\\gamedirs\\3\\deep_scan\\default=false\n" +
				"Paths\\gamedirs\\3\\deep_scan=true\n",
		},
		{
			name: "azahar, new", emulator: Azahar{}, file: "azahar-emu/qt-config.ini",
			want: "[UI]\nPaths\\gamedirs\\1\\path=INSTALLED\nPaths\\gamedirs\\2\\path=SYSTEM\n" +
				"Paths\\gamedirs\\3\\path=\"/r/ROMs/gamecube\"\nPaths\\gamedirs\\3\\deep_scan\\default=false\n" +
				"Paths\\gamedirs\\3\\deep_scan=true\n" +
				"Paths\\gamedirs\\4\\path=\"/r/ROMs/wii\"\nPaths\\gamedirs\\4\\deep_scan\\default=false\n" +
				"Paths\\gamedirs\\4\\deep_scan=true\n" +
				"Paths\\gamedirs\\size=4\n",
		},
		{
			name: "ppsspp, a gap edited by hand", emulator: PPSSPP{}, file: "ppsspp/PSP/SYSTEM/ppsspp.ini",
			in:   "[PinnedPaths]\nPath0=/mine\nPath2=/other\nPath3=/r/ROMs/wii\n",
			want: "[PinnedPaths]\nPath0=/mine\nPath2=/other\nPath3=/r/ROMs/wii\nPath4=/r/ROMs/gamecube\n",
		},
		{
			name: "ppsspp", emulator: PPSSPP{}, file: "ppsspp/PSP/SYSTEM/ppsspp.ini",
			in:   "[PinnedPaths]\nPath0=/mine\nPath1=/r/ROMs/wii\n",
			want: "[PinnedPaths]\nPath0=/mine\nPath1=/r/ROMs/wii\nPath2=/r/ROMs/gamecube\n",
		},
	}
	dirs := []string{"/r/ROMs/gamecube", "/r/ROMs/wii/"}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := Home{Config: t.TempDir(), Data: t.TempDir()}
			path := filepath.Join(home.Config, tt.file)
			if tt.data {
				path = filepath.Join(home.Data, tt.file)
			}
			if tt.in != "" {
				writeFile(t, path, tt.in)
			}
			for range 2 { // the second adds nothing
				if err := tt.emulator.AddGameDirs(home, dirs); err != nil {
					t.Fatal(err)
				}
			}
			if got, _ := os.ReadFile(path); string(got) != tt.want {
				t.Errorf("got\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

// Nothing to add leaves the file as it was, or missing.
func TestAddGameDirsWithNoneWritesNothing(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	for _, e := range []GameDirs{Dolphin{}, ARMSX2{}, PCSX2{}, DuckStation{}, Eden{}, Azahar{}, PPSSPP{}} {
		if err := e.AddGameDirs(home, nil); err != nil {
			t.Fatal(err)
		}
	}
	for _, root := range []string{home.Config, home.Data} {
		if entries, _ := os.ReadDir(root); len(entries) != 0 {
			t.Errorf("%s holds %v, want nothing written", root, entries)
		}
	}
}
