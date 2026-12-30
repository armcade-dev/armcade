package cli

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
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

// A Mega-CD BIOS is asked for by Mega-CD's row, page and games, not by the other systems of the same core.
func TestAFileNeededForOneOfACoresSystems(t *testing.T) {
	env := newBuildbot(t).env(t)
	dir := t.TempDir()
	game := filepath.Join(dir, "Sonic CD (Europe).iso")
	write(t, game, string(systemstest.SegaCDTrack()))
	for _, system := range []string{"segacd", "megadrive"} {
		if r := runEnv(t, env, nil, "systems", "use", system, "retroarch", "--core", "genesis_plus_gx"); r.code != ExitOK {
			t.Fatalf("systems use %s: %s", system, r.stderr)
		}
	}
	needsFiles := func(problems []*errs.Error) bool {
		return slices.ContainsFunc(problems, func(p *errs.Error) bool { return p.Code == errs.CodeSystemFilesMissing })
	}
	check := func(when string, want bool) {
		t.Helper()
		for _, c := range doctor(t, env).Systems {
			if c.Core == "genesis_plus_gx" && needsFiles(c.Problems) != (want && c.System == systems.SegaCDID) {
				t.Errorf("%s, doctor on %s: %+v", when, c.System, c.Problems)
			}
		}
		var show gameShowOutput
		if err := jsonData(t, runEnv(t, env, nil, "--json", "games", "show", game), &show); err != nil {
			t.Fatal(err)
		}
		if needsFiles(show.Problems) != want {
			t.Errorf("%s, games show: %+v", when, show.Problems)
		}
	}
	check("without a BIOS", true)
	if got := decode(t, runEnv(t, env, nil, "--json", "run", game).stdout); got.Error == nil ||
		got.Error.Code != errs.CodeSystemFilesMissing || got.Error.Params["core"] != "genesis_plus_gx" {
		t.Errorf("run without a BIOS: %+v, want system_files_missing", got.Error)
	}
	bios := filepath.Join(dir, "mpr-14088.bin")
	write(t, bios, "a BIOS")
	if r := runEnv(t, env, nil, "emulators", "files", "add", "retroarch", "segacd_bios_eu="+bios); r.code != ExitOK {
		t.Fatalf("files add: %s", r.stderr)
	}
	check("with one", false)
}

func TestFilesListRejectsABadSystem(t *testing.T) {
	env := newBuildbot(t).env(t)
	for name, tt := range map[string]struct {
		args []string
		code errs.Code
	}{
		"no core":                {[]string{"--system", "segacd"}, errs.CodeUsage},
		"no such system":         {[]string{"--core", "genesis_plus_gx", "--system", "x"}, errs.CodeNotFound},
		"a core that is no file": {[]string{"--core", "../x", "--system", "psx"}, errs.CodeUsage},
	} {
		r := runEnv(t, env, nil, append([]string{"--json", "emulators", "files", "list", "retroarch"}, tt.args...)...)
		if got := decode(t, r.stdout); got.Error == nil || got.Error.Code != tt.code {
			t.Errorf("%s: got %q, want %s", name, r.stdout, tt.code)
		}
	}
}

// systems use takes any core, so doctor can name one armcade does not recommend for the system: it needs no file
// armcade knows of.
func TestFilesListOfACoreChosenForAnotherSystem(t *testing.T) {
	env := newBuildbot(t).env(t)
	if r := runEnv(t, env, nil, "systems", "use", "segacd", "retroarch", "--core", "gambatte"); r.code != ExitOK {
		t.Fatalf("systems use: %s", r.stderr)
	}
	var out filesOutput
	r := runEnv(t, env, nil, "--json", "emulators", "files", "list", "retroarch", "--core", "gambatte", "--system", "segacd")
	if err := jsonData(t, r, &out); err != nil {
		t.Fatal(err)
	}
	if out.System != systems.SegaCDID || out.Files == nil || len(out.Files) != 0 {
		t.Errorf("got %+v, want no files for segacd", out)
	}
}
