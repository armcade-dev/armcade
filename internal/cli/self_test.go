package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
)

func TestSelfUninstall(t *testing.T) {
	dirs := testDirs(t)
	installEden(t, dirs)
	runIn(t, dirs, "config", "set", "--emulator", "eden", "language", "es-ES")
	runIn(t, dirs, "systems", "use", "switch", "eden")
	eden := filepath.Join(dirs.UserConfig, "eden", "qt-config.ini")

	if d := decode(t, runIn(t, dirs, "--json", "self", "uninstall").stdout); d.Error == nil || d.Error.Code != errs.CodeUsage {
		t.Fatalf("without --yes: %+v", d)
	}
	if _, err := os.Stat(dirs.Data); err != nil {
		t.Fatal("without --yes, armcade's data must stay")
	}
	if r := runIn(t, dirs, "self", "uninstall", "--yes"); r.code != ExitOK {
		t.Fatalf("code %d, stderr %q", r.code, r.stderr)
	}
	for _, dir := range []string{dirs.Config, dirs.Data} {
		if _, err := os.Stat(dir); err == nil {
			t.Errorf("%s is still there", dir)
		}
	}
	if _, err := os.Stat(eden); err != nil {
		t.Errorf("Eden's own config must stay: %v", err)
	}
	if r := runIn(t, dirs, "self", "uninstall", "--yes"); r.code != ExitOK || r.stdout != "nothing to remove\n" {
		t.Errorf("again: code %d, stdout %q", r.code, r.stdout)
	}
}
