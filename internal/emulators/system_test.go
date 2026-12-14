package emulators

import (
	"errors"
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

// What the system has installed runs a system's games before anything is downloaded.
func TestDefaultIsTheSystemBuildWhenThereIsOne(t *testing.T) {
	c := withSystemDolphin
	c.Defaults = map[string]map[platform.Arch]string{"gc": {platform.ARM64: "dolphin"}}
	tests := map[string]struct {
		paths map[string]string
		arch  platform.Arch
		want  string // "" for none
	}{
		"the system has it":           {map[string]string{"dolphin-emu": "/usr/bin/dolphin-emu"}, platform.ARM64, "dolphin-system"},
		"only the system has one":     {map[string]string{"dolphin-emu": "/usr/bin/dolphin-emu"}, platform.AMD64, "dolphin-system"},
		"the system has none":         {nil, platform.ARM64, "dolphin"},
		"nobody has one for the arch": {nil, platform.AMD64, ""},
	}
	for name, tt := range tests {
		b, ok := NewBuilds(c, Finder{LookPath: found(tt.paths)}).Default(systems.GameCubeID, tt.arch)
		if ok != (tt.want != "") || b.ID != tt.want {
			t.Errorf("%s: got %q, %v; want %q", name, b.ID, ok, tt.want)
		}
	}
	// It is a default like the catalog's: it runs only the systems its adapter does.
	if b, ok := NewBuilds(c, Finder{LookPath: found(map[string]string{"dolphin-emu": "/x"})}).Default(systems.SwitchID, platform.ARM64); ok {
		t.Errorf("switch: got %q, want none", b.ID)
	}
}

// Whatever program the system installed can be used: every adapter has a system build.
func TestEveryAdapterHasASystemBuild(t *testing.T) {
	c, err := catalog.Embedded{}.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	builds := NewBuilds(c, Finder{LookPath: func(name string) (string, error) { return "/usr/bin/" + name, nil }})
	for _, e := range All() {
		if b, ok := builds.Find(e.ID() + "-system"); !ok || b.Emulator.ID() != e.ID() || b.Path == "" {
			t.Errorf("%s: no system build", e.ID())
		}
	}
}
