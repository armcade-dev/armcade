package emulators

import (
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

// Every emulator but Banana Native has an interface a controller drives: its launcher asks with dialogs none answers.
func TestEveryEmulatorButBananaNativeIsOpenable(t *testing.T) {
	for _, e := range All() {
		b := Build{ID: e.ID(), Emulator: e}
		if got, want := b.Openable(), e.ID() != "banana-native"; got != want {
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
	qt := []string{"eden", "dolphin", "armsx2", "duckstation", "rpcs3", "melonds", "azahar"}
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
	if want := []string{"/e/AppRun", "--storage_root=" + xeniaRoot(home)}; !slices.Equal(open.Args, want) {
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
