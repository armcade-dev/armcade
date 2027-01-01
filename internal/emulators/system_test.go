package emulators

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/systems"
)

// withSystemDolphin is a catalog of Dolphin as armcade installs it (aarch64 only) and as the system does.
var withSystemDolphin = catalog.Catalog{Emulators: map[string]catalog.Entry{
	"dolphin": {Adapter: "dolphin", Install: catalog.Install{Type: catalog.InstallTypeAppImage, Origins: []catalog.Origin{{
		Type: catalog.OriginTypeDolphin, Files: map[platform.Arch]*regexp.Regexp{platform.ARM64: regexp.MustCompile("x")}}}}},
	"dolphin-system": {Adapter: "dolphin", Name: "Dolphin (system)", Install: catalog.Install{
		Type: catalog.InstallTypeSystem, Commands: []string{"dolphin-emu-qt", "dolphin-emu"}}},
}}

// found is a PATH lookup that finds the commands of paths, by name.
func found(paths map[string]string) func(string) (string, error) {
	return func(name string) (string, error) {
		if p, ok := paths[name]; ok {
			return p, nil
		}
		return "", errors.New(name + ": not found")
	}
}

func TestASystemBuildExistsWhileOneOfItsCommandsIsInPATH(t *testing.T) {
	builds := NewBuilds(withSystemDolphin, Finder{LookPath: found(map[string]string{"dolphin-emu": "/usr/bin/dolphin-emu"})})
	b, ok := builds.Find("dolphin-system")
	if !ok || b.Path != "/usr/bin/dolphin-emu" || b.Name != "Dolphin (system)" {
		t.Fatalf("got %+v, %v", b, ok)
	}
	for _, arch := range platform.Supported() { // whatever the system installed runs on it
		if !b.RunsOn(arch) {
			t.Errorf("%s: not available", arch)
		}
	}

	builds = NewBuilds(withSystemDolphin, Finder{LookPath: found(nil)})
	if _, ok := builds.Find("dolphin-system"); ok {
		t.Error("listed with none of its commands in PATH")
	}
	if _, ok := builds.Find("dolphin"); !ok {
		t.Error("the build armcade installs is gone too")
	}
}

func TestInstallationsOfASystemBuild(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "dolphin-emu")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 10, 1, 8, 0, 0, 0, time.UTC)
	if err := os.Chtimes(exe, at, at); err != nil {
		t.Fatal(err)
	}
	b, _ := NewBuilds(withSystemDolphin, Finder{LookPath: found(map[string]string{"dolphin-emu": exe})}).Find("dolphin-system")
	installed := NewInstallations(testStore(t))

	v, ok, err := installed.Installed(b)
	if err != nil || !ok || v.Version != SystemVersion || !v.InstalledAt.Equal(at) {
		t.Errorf("installed: %+v, %v, %v", v, ok, err)
	}
	if got, err := installed.CurrentExecutable(b); err != nil || got != exe {
		t.Errorf("runs %q, %v; want %q", got, err, exe)
	}
	statuses, err := installed.Statuses([]Build{b})
	if err != nil || len(statuses) != 1 || !statuses[0].Installed || statuses[0].Install != catalog.InstallTypeSystem {
		t.Errorf("status: %+v, %v", statuses, err)
	}

	if err := os.Remove(exe); err != nil { // uninstalled since the builds were read
		t.Fatal(err)
	}
	if _, ok, err := installed.Installed(b); err != nil || ok {
		t.Errorf("gone: installed %v, %v", ok, err)
	}
	if _, err := installed.CurrentExecutable(b); errs.CodeOf(err) != errs.CodeEmulatorMissing {
		t.Errorf("gone: got %v, want %s", err, errs.CodeEmulatorMissing)
	}
}

// appImageOn is how armcade installs a build published for archs.
func appImageOn(archs ...platform.Arch) catalog.Install {
	files := make(map[platform.Arch]*regexp.Regexp, len(archs))
	for _, a := range archs {
		files[a] = regexp.MustCompile("x")
	}
	return catalog.Install{Type: catalog.InstallTypeAppImage, Origins: []catalog.Origin{{Type: catalog.OriginTypeForgejo, Files: files}}}
}

// dolphinEverywhere is a catalog of Dolphin as armcade installs it (aarch64 only), as the system does and as a
// Flatpak, armcade's the default for GameCube games on aarch64.
func dolphinEverywhere() catalog.Catalog {
	c := catalog.Catalog{Emulators: maps.Clone(withSystemDolphin.Emulators),
		Defaults: map[string]map[platform.Arch]string{"gc": {platform.ARM64: "dolphin"}}}
	maps.Copy(c.Emulators, withFlatpakDolphin.Emulators)
	return c
}

// dolphinFinder finds the system's Dolphin when system, and its Flatpak when flatpak, on aarch64.
func dolphinFinder(t *testing.T, system, flatpak bool) Finder {
	t.Helper()
	paths := map[string]string{"flatpak": "/usr/bin/flatpak"}
	if system {
		paths["dolphin-emu"] = "/usr/bin/dolphin-emu"
	}
	find := Finder{LookPath: found(paths), Arch: platform.ARM64}
	if flatpak {
		root := t.TempDir()
		deploy(t, root, string(platform.ARM64), "stable", "abc123")
		find.Flatpaks = []FlatpakRoot{{Dir: root}}
	}
	return find
}

// The build armcade installed runs a system's games before one installed outside it, the system's before a
// Flatpak; with none, the catalog's default is downloaded.
func TestArmcadesBuildRunsBeforeExternalOnes(t *testing.T) {
	tests := map[string]struct {
		installed       map[string]bool
		system, flatpak bool
		want            string
	}{
		"all of them":          {map[string]bool{"dolphin": true}, true, true, "dolphin"},
		"without armcade's":    {nil, true, true, "dolphin-system"},
		"only the Flatpak":     {nil, false, true, "dolphin-flatpak"},
		"nothing":              {nil, false, false, "dolphin"},
		"another one's":        {map[string]bool{"eden": true}, true, false, "dolphin-system"},
		"armcade's, no others": {map[string]bool{"dolphin": true}, false, false, "dolphin"},
	}
	for name, tt := range tests {
		b, ok := NewBuilds(dolphinEverywhere(), dolphinFinder(t, tt.system, tt.flatpak)).
			Default(systems.GameCubeID, platform.ARM64, tt.installed)
		if !ok || b.ID != tt.want {
			t.Errorf("%s: got %q, %v; want %q", name, b.ID, ok, tt.want)
		}
	}
	// On x86_64, which has no default: what is installed outside armcade, else nothing to download.
	if b, ok := NewBuilds(withSystemDolphin, Finder{LookPath: found(map[string]string{"dolphin-emu": "/x"})}).
		Default(systems.GameCubeID, platform.AMD64, nil); !ok || b.ID != "dolphin-system" {
		t.Errorf("x86_64, the system has one: got %q, %v", b.ID, ok)
	}
	if b, ok := NewBuilds(withSystemDolphin, Finder{LookPath: found(nil)}).
		Default(systems.GameCubeID, platform.AMD64, nil); ok {
		t.Errorf("x86_64, nobody has one: got %q", b.ID)
	}
	// An external build runs only the systems its adapter does.
	if b, ok := NewBuilds(dolphinEverywhere(), dolphinFinder(t, true, true)).
		Default(systems.SwitchID, platform.ARM64, nil); ok {
		t.Errorf("switch: got %q, want none", b.ID)
	}
}

func TestAnotherArmcadeBuildOfTheAdapter(t *testing.T) {
	c := catalog.Catalog{
		Emulators: map[string]catalog.Entry{
			"eden":         {Adapter: "eden", Install: appImageOn(platform.ARM64)},
			"eden-gcc":     {Adapter: "eden", Install: appImageOn(platform.ARM64)},
			"eden-nightly": {Adapter: "eden", Install: appImageOn(platform.ARM64)},
			"eden-system":  {Adapter: "eden", Install: catalog.Install{Type: catalog.InstallTypeSystem, Commands: []string{"eden"}}},
		},
		Defaults: map[string]map[platform.Arch]string{"switch": {platform.ARM64: "eden"}},
	}
	builds := NewBuilds(c, Finder{LookPath: found(map[string]string{"eden": "/usr/bin/eden"})})
	tests := map[string]struct {
		installed map[string]bool
		want      string
	}{
		"only a nightly":             {map[string]bool{"eden-nightly": true}, "eden-nightly"},
		"the default among them":     {map[string]bool{"eden-nightly": true, "eden": true}, "eden"},
		"by ID without the default":  {map[string]bool{"eden-nightly": true, "eden-gcc": true}, "eden-gcc"},
		"none: the system's instead": {nil, "eden-system"},
	}
	for name, tt := range tests {
		if b, ok := builds.Default(systems.SwitchID, platform.ARM64, tt.installed); !ok || b.ID != tt.want {
			t.Errorf("%s: got %q, %v; want %q", name, b.ID, ok, tt.want)
		}
	}
}

// RetroArch, whoever installed it, does not take PlayStation games from DuckStation: DuckStation is downloaded.
func TestAFrontendDoesNotTakeOtherSystems(t *testing.T) {
	c := catalog.Catalog{
		Emulators: map[string]catalog.Entry{
			"duckstation":      {Adapter: "duckstation", Install: appImageOn(platform.ARM64)},
			"retroarch":        {Adapter: "retroarch", Install: appImageOn(platform.ARM64)},
			"retroarch-system": {Adapter: "retroarch", Install: catalog.Install{Type: catalog.InstallTypeSystem, Commands: []string{"retroarch"}}},
		},
		Defaults: map[string]map[platform.Arch]string{"psx": {platform.ARM64: "duckstation"}},
	}
	builds := NewBuilds(c, Finder{LookPath: found(map[string]string{"retroarch": "/usr/bin/retroarch"})})
	if r, _ := builds.Find("retroarch-system"); !r.Runs(systems.PSXID) {
		t.Fatal("RetroArch runs no PlayStation games: the test proves nothing")
	}
	if b, ok := builds.Default(systems.PSXID, platform.ARM64, map[string]bool{"retroarch": true}); !ok || b.ID != "duckstation" {
		t.Errorf("got %q, %v; want duckstation", b.ID, ok)
	}
}

// A system without a default on the device takes what is installed outside armcade, the system's before a Flatpak,
// else the first build that runs it, downloaded.
func TestSystemWithoutADefault(t *testing.T) {
	c, err := catalog.Embedded{}.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	melonds := found(map[string]string{"melonDS": "/usr/bin/melonDS"})
	b, ok := NewBuilds(c, Finder{LookPath: melonds}).Default(systems.NDSID, platform.AMD64, nil)
	if !ok || b.ID != "melonds-system" {
		t.Errorf("nds, the system's melonDS: got %q, %v", b.ID, ok)
	}
	if b, ok := NewBuilds(c, Finder{}).Default(systems.NDSID, platform.AMD64, nil); ok {
		t.Errorf("nds, nothing: got %q, want none", b.ID)
	}

	noDefault := dolphinEverywhere()
	noDefault.Defaults = nil
	noDefault.Emulators["dolphin"] = catalog.Entry{Adapter: "dolphin", Install: appImageOn(platform.ARM64, platform.AMD64)}
	tests := map[string]struct {
		system, flatpak bool
		want            string
	}{
		"both":             {true, true, "dolphin-system"},
		"only the Flatpak": {false, true, "dolphin-flatpak"},
		"nothing":          {false, false, "dolphin"}, // the first available, downloaded
	}
	for name, tt := range tests {
		b, ok := NewBuilds(noDefault, dolphinFinder(t, tt.system, tt.flatpak)).
			Default(systems.GameCubeID, platform.ARM64, nil)
		if !ok || b.ID != tt.want {
			t.Errorf("%s: got %q, %v; want %q", name, b.ID, ok, tt.want)
		}
	}
}

// Without a default, a build armcade installed runs a system's games before one installed outside it, and before
// another of armcade's is downloaded.
func TestSystemWithoutADefaultTakesArmcadesInstalledBuild(t *testing.T) {
	c := catalog.Catalog{Emulators: map[string]catalog.Entry{
		"dolphin":        {Adapter: "dolphin", Install: appImageOn(platform.ARM64)},
		"dolphin-dev":    {Adapter: "dolphin", Install: appImageOn(platform.ARM64)},
		"dolphin-system": withSystemDolphin.Emulators["dolphin-system"],
	}}
	installed := map[string]bool{"dolphin-dev": true}
	for name, system := range map[string]bool{"an external one found": true, "nothing external": false} {
		b, ok := NewBuilds(c, dolphinFinder(t, system, false)).Default(systems.GameCubeID, platform.ARM64, installed)
		if !ok || b.ID != "dolphin-dev" {
			t.Errorf("%s: got %q, %v; want dolphin-dev", name, b.ID, ok)
		}
	}
}

// appImageOnly are the adapters no distribution packages, and why: they have no system build.
var appImageOnly = map[string]string{
	"banana-native":  "its AppImage is the only way it is published",
	"peanuts-native": "an Android app upstream: only armcade builds it for Linux",
	"xendroid-plus":  "an Android app upstream: only armcade builds it for Linux",
}

// Whatever program the system installed can be used: every adapter a distribution packages has a system build.
func TestEveryAdapterHasASystemBuild(t *testing.T) {
	c, err := catalog.Embedded{}.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	builds := NewBuilds(c, Finder{LookPath: func(name string) (string, error) { return "/usr/bin/" + name, nil }})
	for _, e := range All() {
		if _, ok := appImageOnly[e.ID()]; ok {
			continue
		}
		if b, ok := builds.Find(e.ID() + "-system"); !ok || b.Emulator.ID() != e.ID() || b.Path == "" {
			t.Errorf("%s: no system build", e.ID())
		}
	}
}
