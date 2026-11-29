package cli

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
)

func emulatorsList(t *testing.T, r result) []emulators.Status {
	t.Helper()
	var list []emulators.Status
	if err := json.Unmarshal(decode(t, r.stdout).Data, &list); err != nil {
		t.Fatal(err)
	}
	return list
}

func TestEmulatorsInstallFromFileThenList(t *testing.T) {
	dirs := testDirs(t)
	self, err := os.Executable() // an ELF for this machine's architecture
	if err != nil {
		t.Fatal(err)
	}

	before := emulatorsList(t, runIn(t, dirs, "--json", "emulators", "list"))
	if len(before) != 1 || before[0].ID != "eden" || before[0].Installed {
		t.Fatalf("before install: %+v", before)
	}

	if r := runIn(t, dirs, "emulators", "install", "eden", "--from", self, "--version", "v0.2.1"); r.code != ExitOK {
		t.Fatalf("install: code %d, stderr %q", r.code, r.stderr)
	}

	after := emulatorsList(t, runIn(t, dirs, "--json", "emulators", "list"))
	if !after[0].Installed || after[0].Current == nil || after[0].Current.Version != "v0.2.1" {
		t.Errorf("after install: %+v", after)
	}
	if p := after[0].Problems; len(p) != 1 || p[0].Code != errs.SystemFilesMissing {
		t.Errorf("after install, want only system files missing: %+v", p)
	}
}

func TestEmulatorsInstallUnknownEmulator(t *testing.T) {
	r := armcade(t, "--json", "emulators", "install", "cemu", "--from", "/x.AppImage")
	if d := decode(t, r.stdout); r.code != ExitError || d.Error.Code != errs.NotFound {
		t.Errorf("got code %d, envelope %+v", r.code, d)
	}
}

func TestEmulatorsInstallRequiresFrom(t *testing.T) {
	if r := armcade(t, "emulators", "install", "eden"); r.code != ExitUsage {
		t.Errorf("got code %d, want %d", r.code, ExitUsage)
	}
}
