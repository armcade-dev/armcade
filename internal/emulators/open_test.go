package emulators

import (
	"slices"
	"testing"
)

// Every adapter opens its own interface: its executable, no game and none of a game's flags, in the environment
// its games run in.
func TestOpenCommandStartsTheEmulatorsOwnInterface(t *testing.T) {
	home := Home{Config: "/home/armada/.config", Data: "/home/armada/.local/share"}
	game := LaunchRequest{Executable: "/e/AppRun", Game: "/g/game.iso", Core: "/c/core.so", Home: home}
	for _, e := range All() {
		open := e.OpenCommand(LaunchRequest{Executable: "/e/AppRun", Home: home})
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

// Dolphin asks whether to report usage statistics on each start until answered, with a dialog no pad answers.
func TestDolphinOpensWithoutAskingForUsageStatistics(t *testing.T) {
	open := Dolphin{}.OpenCommand(LaunchRequest{Executable: "/e/AppRun"})
	if want := []string{"/e/AppRun", "-C", "Dolphin.Analytics.PermissionAsked=True"}; !slices.Equal(open.Args, want) {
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
