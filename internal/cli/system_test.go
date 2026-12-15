package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
)

// systemDolphinEnv is an environment whose system has Dolphin installed, as a package gives it.
func systemDolphinEnv(t *testing.T) *Env {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "dolphin-emu")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := testEnv(testDirs(t))
	env.LookPath = func(name string) (string, error) {
		if name == "dolphin-emu" {
			return exe, nil
		}
		return "", errors.New(name + ": not found")
	}
	return env
}

func TestEmulatorsListShowsWhatTheSystemInstalled(t *testing.T) {
	list := func(env *Env) map[string]emulators.Status {
		var out emulatorsListOutput
		if err := json.Unmarshal(decode(t, runEnv(t, env, nil, "--json", "emulators", "list").stdout).Data, &out); err != nil {
			t.Fatal(err)
		}
		byID := map[string]emulators.Status{}
		for _, e := range out.Emulators {
			byID[e.ID] = e
		}
		return byID
	}
	got := list(systemDolphinEnv(t))
	system, ok := got["dolphin-system"]
	if !ok || !system.Installed || system.Install != catalog.InstallTypeSystem || len(system.Problems) != 0 ||
		system.Current == nil || system.Current.Version != emulators.SystemVersion {
		t.Errorf("dolphin-system: %+v (listed: %v)", system, ok)
	}
	if managed := got["dolphin"]; managed.Installed || managed.Install != catalog.InstallTypeAppImage {
		t.Errorf("dolphin: %+v; want it listed, to install beside the system's", managed)
	}
	if _, ok := list(testEnv(testDirs(t)))["dolphin-system"]; ok {
		t.Error("dolphin-system listed on a system without Dolphin")
	}
}

// withFlatpak adds the build id of adapter to env's catalog, a Flatpak of appID deployed in a Flatpak root of its
// own, gives env a home folder and returns where the build keeps its config and data: ~/.var/app/<appID>.
func withFlatpak(t *testing.T, env *Env, id, adapter, appID string) emulators.Home {
	t.Helper()
	c, err := env.Catalog.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Emulators[id]; !ok { // an embedded entry stays as it is; others are made up
		c.Emulators[id] = catalog.Entry{Adapter: adapter, Name: id, Install: catalog.Install{
			Type: catalog.InstallTypeFlatpak, AppID: appID}}
	}
	env.Catalog = fixedCatalog(c)
	arch := string(env.Arch)
	root := t.TempDir()
	app := filepath.Join(root, "app", appID)
	if err := os.MkdirAll(filepath.Join(app, arch, "stable", "abc123", "files"), 0o755); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{
		filepath.Join(app, "current"):                filepath.Join(arch, "stable"),
		filepath.Join(app, arch, "stable", "active"): "abc123",
	} {
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
	env.Flatpaks = append(env.Flatpaks, emulators.FlatpakRoot{Dir: root})
	lookPath := env.LookPath
	env.LookPath = func(name string) (string, error) {
		if name == "flatpak" {
			return "/usr/bin/flatpak", nil
		}
		if lookPath == nil {
			return "", errors.New(name + ": not found")
		}
		return lookPath(name)
	}
	if env.Dirs.Home == "" {
		env.Dirs.Home = t.TempDir()
	}
	home := filepath.Join(env.Dirs.Home, ".var", "app", appID)
	return emulators.Home{Config: filepath.Join(home, "config"), Data: filepath.Join(home, "data"),
		Install: catalog.InstallTypeFlatpak}
}

// Without a home folder there is no ~/.var/app for a Flatpak to keep its files in: none is found.
func TestNoFlatpakWithoutAHomeFolder(t *testing.T) {
	env := testEnv(testDirs(t))
	withFlatpak(t, env, "dolphin-flatpak", "dolphin", "org.DolphinEmu.dolphin-emu")
	env.Dirs.Home = ""
	if _, ok := mustBuilds(t, env).Find("dolphin-flatpak"); ok {
		t.Error("found a Flatpak with no home folder")
	}
}

// mustBuilds returns env's builds.
func mustBuilds(t *testing.T, env *Env) emulators.Builds {
	t.Helper()
	builds, err := env.builds(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return builds
}

// The system's package manager installs, updates and removes what it installed.
func TestASystemEmulatorIsNotArmcadesToChange(t *testing.T) {
	env := systemDolphinEnv(t)
	for _, args := range [][]string{
		{"emulators", "install", "dolphin-system"},
		{"emulators", "update", "dolphin-system"},
		{"emulators", "remove", "dolphin-system"},
	} {
		d := decode(t, runEnv(t, env, nil, append([]string{"--json"}, args...)...).stdout)
		if d.Error == nil || d.Error.Code != errs.CodeEmulatorUnmanaged {
			t.Errorf("%v: got %+v, want %s", args, d, errs.CodeEmulatorUnmanaged)
		}
	}
	var all updateOutput
	if err := json.Unmarshal(decode(t, runEnv(t, env, nil, "--json", "emulators", "update", "--check").stdout).Data, &all); err != nil {
		t.Fatal(err)
	}
	if len(all.Emulators) != 0 {
		t.Errorf("update of everything installed: %+v, want the system's left out", all.Emulators)
	}
}

// A system emulator is never installed by armcade, so what a first install sets (player 1 on Steam's pad) is set
// before its first run instead, once: a controller the user unsets afterwards stays unset.
func TestASystemEmulatorGetsItsFirstInstallSettingsOnce(t *testing.T) {
	env := systemDolphinEnv(t)
	builds, err := env.builds(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	dolphin, _ := builds.Find("dolphin-system")
	controller := func() string {
		return configValue(t, runEnv(t, env, nil, "--json", "config", "get", "--emulator", "dolphin", "controller")).Value
	}
	if got := controller(); got != "" {
		t.Fatalf("before any run: controller %q", got)
	}
	if err := adopt(env, dolphin); err != nil {
		t.Fatal(err)
	}
	if got := controller(); got != "steam" {
		t.Errorf("after its first run: controller %q, want steam", got)
	}
	if r := runEnv(t, env, nil, "config", "unset", "--emulator", "dolphin", "controller"); r.code != ExitOK {
		t.Fatal(r.stderr)
	}
	if err := adopt(env, dolphin); err != nil {
		t.Fatal(err)
	}
	if got := controller(); got != "" {
		t.Errorf("after a later run: controller %q, want it left unset", got)
	}

	eden, _ := builds.Find("eden") // armcade's own: set when it is installed, not here
	if err := adopt(env, eden); err != nil {
		t.Fatal(err)
	}
	if v := configValue(t, runEnv(t, env, nil, "--json", "config", "get", "--emulator", "eden", "controller")); v.Value != "" {
		t.Errorf("eden: controller %q, want untouched", v.Value)
	}
}

// A Flatpak is another tool's to install, update and remove, and says which in the error.
func TestAFlatpakEmulatorIsNotArmcadesToChange(t *testing.T) {
	env := testEnv(testDirs(t))
	withFlatpak(t, env, "dolphin-flatpak", "dolphin", "org.DolphinEmu.dolphin-emu")

	for _, args := range [][]string{
		{"emulators", "install", "dolphin-flatpak"},
		{"emulators", "update", "dolphin-flatpak"},
		{"emulators", "remove", "dolphin-flatpak"},
	} {
		d := decode(t, runEnv(t, env, nil, append([]string{"--json"}, args...)...).stdout)
		if d.Error == nil || d.Error.Code != errs.CodeEmulatorUnmanaged || d.Error.Params["install"] != "flatpak" ||
			d.Error.Params["emulator"] != "dolphin-flatpak" {
			t.Errorf("%v: got %+v, want %s for a flatpak", args, d.Error, errs.CodeEmulatorUnmanaged)
		}
	}
	var all updateOutput
	if err := json.Unmarshal(decode(t, runEnv(t, env, nil, "--json", "emulators", "update", "--check").stdout).Data, &all); err != nil {
		t.Fatal(err)
	}
	if len(all.Emulators) != 0 {
		t.Errorf("update of everything installed: %+v, want the Flatpak left out", all.Emulators)
	}
}
