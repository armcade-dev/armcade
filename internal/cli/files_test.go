package cli

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems"
)

// A build reads system files from its own Home: files add installs them there, and check looks for them there.
func TestFilesGoToTheBuildNamed(t *testing.T) {
	env := testEnv(testDirs(t))
	flatpak := withFlatpak(t, env, "duckstation-flatpak", "duckstation", "org.duckstation.DuckStation")
	bios := filepath.Join(t.TempDir(), "SCPH-5501.bin")
	write(t, bios, string(make([]byte, 512<<10)))
	psx := func() systemCheck {
		t.Helper()
		out := doctor(t, env)
		i := slices.IndexFunc(out.Systems, func(c systemCheck) bool { return c.System == systems.PSXID })
		return out.Systems[i]
	}
	if c := psx(); c.Emulator != "duckstation-flatpak" || len(c.Problems) != 1 ||
		c.Problems[0].Code != errs.CodeSystemFilesMissing {
		t.Fatalf("before: %+v, want the Flatpak missing its BIOS", c)
	}
	if r := runEnv(t, env, nil, "emulators", "files", "add", "duckstation-flatpak", "bios="+bios); r.code != ExitOK {
		t.Fatalf("files add: code %d, stderr %q", r.code, r.stderr)
	}
	if !exists(filepath.Join(flatpak.Config, "duckstation", "bios", "SCPH-5501.bin")) {
		t.Error("the BIOS is not in the Flatpak's DuckStation folder")
	}
	if _, err := os.Stat(filepath.Join(env.Dirs.UserData, "duckstation")); err == nil {
		t.Error("the BIOS went to armcade's data too")
	}
	if c := psx(); len(c.Problems) != 0 {
		t.Errorf("after: %+v, want the Flatpak's BIOS found", c.Problems)
	}
}
