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
