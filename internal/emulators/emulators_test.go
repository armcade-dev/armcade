package emulators

import (
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/armcade-dev/armcade/internal/catalog"

	"github.com/armcade-dev/armcade/internal/errs"

	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/systems"
)

func TestEveryEmulatorHasAUniqueIDAndASystem(t *testing.T) {
	seen := map[string]bool{}
	for _, e := range All() {
		if e.ID() == "" || seen[e.ID()] || (len(e.Systems()) == 0 && e.ID() != retroarchID) {
			t.Errorf("emulator %q: empty or duplicate ID, or no systems", e.ID())
		}
		seen[e.ID()] = true
	}
}

// aarch64Only are the adapters with no x86_64 build yet, and why. A system, or a file format, all of whose adapters
// are here has no emulator on x86_64: nothing else is exempt.
var aarch64Only = map[string]string{
	"armsx2":         "ARM alone: PCSX2 is PS2's on x86_64",
	"melonds":        "waits for an x86_64 build with the bottom-screen lease",
	"azahar":         "waits for upstream Azahar's AppImage",
	"banana-native":  "aarch64 alone",
	"peanuts-native": "aarch64 alone",
	"xendroid-plus":  "tuned for Adreno GPUs: Xenia Edge is the Xbox 360's on x86_64",
}

// builtFor tells whether adapter e is meant to have a build for arch.
func builtFor(e Emulator, arch platform.Arch) bool {
	_, pending := aarch64Only[e.ID()]
	return arch != platform.AMD64 || !pending
}

// readers are the adapters that run system's games and read files of format ("" for a system that gives none).
func readers(system systems.ID, format systems.Format) []Emulator {
	return slices.DeleteFunc(All(), func(e Emulator) bool {
		b := Build{Emulator: e}
		return !b.Runs(system) || !b.Reads(format)
	})
}

// Every system has an emulator on each arch one of its adapters is built for.
func TestEverySystemHasAnEmulatorWhereOneIsBuilt(t *testing.T) {
	c, err := catalog.Embedded{}.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	builds := NewBuilds(c, Finder{})
	for _, arch := range platform.Supported() {
		for _, s := range systems.All() {
			runners := slices.DeleteFunc(All(), func(e Emulator) bool { return !Build{Emulator: e}.Runs(s.ID()) })
			want := slices.ContainsFunc(runners, func(e Emulator) bool { return builtFor(e, arch) })
			if _, ok := builds.Default(s.ID(), arch, nil); ok != want {
				t.Errorf("system %q on %s: an emulator %v, want %v", s.ID(), arch, ok, want)
			}
		}
	}
}

// Every format a system gives its files (systems.FormatsOf) has an adapter that reads it, and an emulator on each
// arch such an adapter is built for: a format added to a system without a reader fails here.
func TestEveryFormatHasAReaderWhereOneIsBuilt(t *testing.T) {
	c, err := catalog.Embedded{}.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	builds := NewBuilds(c, Finder{})
	for _, s := range systems.All() {
		for _, format := range systems.FormatsOf(s.ID()) {
			reading := readers(s.ID(), format)
			if len(reading) == 0 {
				t.Errorf("no adapter reads %s games in %q files", s.ID(), format)
				continue
			}
			for _, arch := range platform.Supported() {
				want := slices.ContainsFunc(reading, func(e Emulator) bool { return builtFor(e, arch) })
				if _, ok := builds.DefaultFor(systems.File{System: s.ID(), Format: format}, arch, nil); ok != want {
					t.Errorf("%s games in %q files on %s: an emulator %v, want %v", s.ID(), format, arch, ok, want)
				}
			}
		}
	}
}

// A format an adapter declares is one a system it runs gives: a typo would read nothing.
func TestAdaptersDeclareFormatsTheirSystemsGive(t *testing.T) {
	for _, e := range All() {
		r, ok := e.(FormatReader)
		if !ok {
			continue
		}
		for _, f := range r.Formats() {
			if !slices.ContainsFunc(e.Systems(), func(s systems.ID) bool { return slices.Contains(systems.FormatsOf(s), f) }) {
				t.Errorf("%s reads %q, which none of its systems gives", e.ID(), f)
			}
		}
	}
}

func TestTheCatalogBuildsEveryAdapterForEveryArch(t *testing.T) {
	c, err := catalog.Embedded{}.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	everything := func(name string) (string, error) { return "/usr/bin/" + name, nil } // the system has them all
	for _, arch := range platform.Supported() {
		builds := NewBuilds(c, Finder{LookPath: everything, Arch: arch, Flatpaks: []FlatpakRoot{flatpakRootWithAll(t, c, arch)}})
		if len(builds.All()) != len(c.Emulators) {
			t.Errorf("%d builds of %d catalog entries: one names an unknown adapter", len(builds.All()), len(c.Emulators))
		}
		for _, e := range All() {
			if !builtFor(e, arch) {
				continue
			}
			if !slices.ContainsFunc(builds.Available(arch), func(b Build) bool { return b.Emulator.ID() == e.ID() }) {
				t.Errorf("%s: no build for %s", e.ID(), arch)
			}
		}
		for id, entry := range c.Emulators {
			if entry.Install.Type != catalog.InstallTypeFlatpak {
				continue
			}
			if b, ok := builds.Find(id); !ok || b.Flatpak == nil || b.Flatpak.Arch != arch {
				t.Errorf("%s: not found as a Flatpak on %s: %+v, %v", id, arch, b, ok)
			}
		}
	}
}

// flatpakRootWithAll is a Flatpak installation holding every Flatpak the catalog names, for arch.
func flatpakRootWithAll(t *testing.T, c catalog.Catalog, arch platform.Arch) FlatpakRoot {
	t.Helper()
	root := t.TempDir()
	for _, e := range c.Emulators {
		if e.Install.Type != catalog.InstallTypeFlatpak {
			continue
		}
		app := filepath.Join(root, "app", e.Install.AppID)
		mkdirAll(t, filepath.Join(app, string(arch), "stable", "abc123", "files"))
		symlink(t, "abc123", filepath.Join(app, string(arch), "stable", "active"))
		symlink(t, filepath.Join(string(arch), "stable"), filepath.Join(app, "current"))
	}
	return FlatpakRoot{Dir: root}
}

func TestDefaults(t *testing.T) {
	onARM := []catalog.Origin{{Type: "forgejo", Files: map[platform.Arch]*regexp.Regexp{platform.ARM64: regexp.MustCompile("x")}}}
	c := catalog.Catalog{
		Emulators: map[string]catalog.Entry{
			"eden":     {Adapter: "eden", Install: catalog.Install{Type: catalog.InstallTypeAppImage, Origins: onARM}},
			"eden-gcc": {Adapter: "eden", Install: catalog.Install{Type: catalog.InstallTypeAppImage, Origins: onARM}},
			"cemu":     {Adapter: "cemu"}, // an adapter this armcade lacks
		},
		Defaults: map[string]map[platform.Arch]string{"switch": {platform.ARM64: "eden-gcc", platform.AMD64: "eden-gcc"}},
	}
	builds := NewBuilds(c, Finder{})
	if _, ok := builds.Find("cemu"); ok {
		t.Error("a build of an unknown adapter was kept")
	}
	if b, ok := builds.Default(systems.SwitchID, platform.ARM64, nil); !ok || b.ID != "eden-gcc" {
		t.Errorf("aarch64: got %+v", b)
	}
	if b, ok := builds.Default(systems.SwitchID, platform.AMD64, nil); ok { // eden-gcc has no x86_64 build
		t.Errorf("x86_64: got %+v, want none", b)
	}
}

func TestEdenCommandKeepsThePathAsOneArgument(t *testing.T) {
	game := "/run/media/armada/SD/ROMs/switch/Luigi's Mansion 3 (Europe) [v1.0].nsp"
	for _, arch := range platform.Supported() {
		cmd := Eden{}.Command(LaunchRequest{Executable: "/data/eden.AppImage", Game: game, Arch: arch})
		want := []string{"/data/eden.AppImage", "-f", "-g", game}
		if !slices.Equal(cmd.Args, want) || !slices.Contains(cmd.Env, "VK_LOADER_DRIVERS_DISABLE=*lvp*") ||
			!slices.Contains(cmd.Env, "DISABLE_AUTO_UPDATES=1") {
			t.Errorf("%s: got %+v", arch, cmd)
		}
	}
}

func TestMissingSystemFiles(t *testing.T) {
	tests := map[string]struct {
		installed map[string]string
		want      []string
	}{
		"nothing":      {nil, []string{"prod_keys", "firmware"}},
		"keys only":    {map[string]string{"prod_keys": "/k"}, []string{"firmware"}},
		"all required": {map[string]string{"prod_keys": "/k", "firmware": "/fw"}, nil},
	}
	for name, tt := range tests {
		problem := MissingSystemFiles(Build{ID: "eden", Emulator: Eden{}}, tt.installed)
		if tt.want == nil {
			if problem != nil {
				t.Errorf("%s: got %v, want no problem", name, problem)
			}
			continue
		}
		if problem == nil || problem.Code != errs.CodeSystemFilesMissing ||
			!slices.Equal(problem.Params["keys"].([]string), tt.want) {
			t.Errorf("%s: got %+v, want missing %v", name, problem, tt.want)
		}
	}
}

func TestDolphinCommandRunsTheGameAloneFullscreen(t *testing.T) {
	game := "/run/media/armada/SD/ROMs/gc/Super Smash Bros. Melee (USA).rvz"
	cmd := Dolphin{}.Command(LaunchRequest{Executable: "/data/dolphin.AppImage", Game: game})
	want := []string{"/data/dolphin.AppImage", "-b", "-C", "Dolphin.Display.Fullscreen=True",
		"-C", "Dolphin.Analytics.PermissionAsked=True", "-C", "Dolphin.Interface.ConfirmStop=False",
		"-C", "Dolphin.Interface.UsePanicHandlers=False", "-C", "Dolphin.Interface.SkipNKitWarning=True",
		"-C", "Dolphin.Core.AutoDiscChange=True", "-e", game}
	if !slices.Equal(cmd.Args, want) {
		t.Errorf("got %v", cmd.Args)
	}
}

// A build of an install type this armcade does not know, or of none, is not a build: it cannot be installed or run.
func TestBuildsLeaveOutUnknownInstallTypes(t *testing.T) {
	c := catalog.Catalog{Emulators: map[string]catalog.Entry{
		"dolphin-snap":  {Adapter: "dolphin", Install: catalog.Install{Type: "snap"}},
		"dolphin-empty": {Adapter: "dolphin"},
	}}
	finder := Finder{LookPath: func(name string) (string, error) { return "/usr/bin/" + name, nil }, Arch: platform.ARM64}
	builds := NewBuilds(c, finder)
	if all := builds.All(); len(all) != 0 {
		t.Errorf("got %+v, want no builds", all)
	}
	for _, arch := range platform.Supported() {
		if got := builds.Available(arch); len(got) != 0 {
			t.Errorf("%s: available %+v", arch, got)
		}
	}
}
