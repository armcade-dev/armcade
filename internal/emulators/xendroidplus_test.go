package emulators

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/toml"
)

func TestXendroidPlusStartsGamesOnItsOwnRoot(t *testing.T) {
	home := Home{Data: "/d"}
	for identity, want := range map[string][]string{
		"xbox360:41560845": {"--async_shader_compilation=false"}, // Blur
		"xbox360:4D530AA4": nil,                                  // Forza Horizon 2: full speed as it is
	} {
		cmd := XendroidPlus{}.Command(LaunchRequest{Executable: "/e/AppRun", Game: "/g/a.zar", Identity: identity,
			Home: home, Adreno: 0x44050000})
		args := append([]string{"/e/AppRun", "--storage_root=/d/Xendroid-Plus", "--fullscreen=true"}, want...)
		if !slices.Equal(cmd.Args, append(args, "/g/a.zar")) || !slices.Equal(cmd.Env, []string{"TU_DEBUG=sysmem"}) {
			t.Errorf("%s: command %+v", identity, cmd)
		}
	}
}

// Each drops the settings it does not know from its config: neither may write the other's.
func TestXendroidPlusLeavesXeniaEdgesFilesAlone(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	if err := (XendroidPlus{}).Prepare(home); err != nil {
		t.Fatal(err)
	}
	for _, game := range []string{"", "xbox360:4D5307E6"} {
		at := Place{Game: game}
		if err := (XendroidPlus{}).ApplySettings(home, at, map[string]string{config.RenderScale: "2"}); err != nil {
			t.Fatal(err)
		}
		if got, err := (XendroidPlus{}).ReadSettings(home, at); err != nil || got[config.RenderScale] != "2" {
			t.Errorf("%q: read %v, %v", game, got, err)
		}
	}
	if _, err := os.Stat(xeniaEdge.toml(home)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Xenia Edge's config: %v", err)
	}
}

func TestXendroidPlusUsesXeniaEdgesSaves(t *testing.T) {
	for name, test := range map[string]struct{ edge, own, want string }{
		"Edge's":              {want: "Xenia/content"},
		"where Edge has them": {edge: "elsewhere", want: "Xenia/elsewhere"},
		"its own, if set":     {own: "mine", want: "Xendroid-Plus/mine"},
	} {
		home := Home{Config: t.TempDir(), Data: t.TempDir()}
		for path, root := range map[string]string{xeniaEdge.toml(home): test.edge, xendroidPlus.toml(home): test.own} {
			if root != "" {
				writeXeniaFile(t, path, "[Storage]\ncontent_root = \""+root+"\"\n")
			}
		}
		want := filepath.Join(home.Data, test.want)
		writeXeniaProfile(t, want, "E030000012345678", "Me")
		if err := (XendroidPlus{}).Prepare(home); err != nil {
			t.Fatal(err)
		}
		f, err := toml.Load(xendroidPlus.toml(home))
		if err != nil {
			t.Fatal(err)
		}
		signed, _ := f.Get("Profiles", "logged_profile_slot_0_xuid")
		if got := xendroidPlus.content(home, f); got != want || toml.Unquote(signed) != "E030000012345678" {
			t.Errorf("%s: content %s, signed in %s; want %s", name, got, signed, want)
		}
	}
}
