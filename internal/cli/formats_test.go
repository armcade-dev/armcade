package cli

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

// formatFixture is a device of arch, with a home, and a folder of games written by content, whatever they are named.
type formatFixture struct {
	t    *testing.T
	env  *Env
	roms string
}

func newFormatFixture(t *testing.T, arch platform.Arch) formatFixture {
	t.Helper()
	dirs := testDirs(t)
	dirs.Home = filepath.Join(t.TempDir(), "home")
	env := testEnv(dirs)
	env.Arch = arch
	return formatFixture{t: t, env: env, roms: t.TempDir()}
}

// nup writes a NUP file holding the game titleID, named name.
func (f formatFixture) nup(name string, titleID uint64) string {
	f.t.Helper()
	path := filepath.Join(f.roms, name)
	write(f.t, path, string(systemstest.NUP(systemstest.NUPPackage{TitleID: titleID})))
	return path
}

func (f formatFixture) run(args ...string) (result, decoded) {
	f.t.Helper()
	r := runEnv(f.t, f.env, nil, append([]string{"--json"}, args...)...)
	return r, decode(f.t, r.stdout)
}

func (f formatFixture) show(game string) gameShowOutput {
	f.t.Helper()
	var g gameShowOutput
	_, d := f.run("games", "show", game)
	if err := json.Unmarshal(d.Data, &g); err != nil {
		f.t.Fatalf("games show: %v (%+v)", err, d)
	}
	return g
}

// listed are the problems games list --long gives of the only game in the folder.
func (f formatFixture) listed() []*errs.Error {
	f.t.Helper()
	r := runEnv(f.t, f.env, nil, "--json", "games", "list", "--long", f.roms)
	items, d := streamed(f.t, r.stdout)
	if !d.OK || len(items) != 1 {
		f.t.Fatalf("games list: %s", r.stdout)
	}
	var problems []*errs.Error
	if err := json.Unmarshal(items[0]["problems"], &problems); err != nil {
		f.t.Fatal(err)
	}
	return problems
}

const (
	wonderID  = 0x010015100B514000 // a Switch game
	bananzaID = 0x04000000000A0000 // a Switch 2 game
)

// wantFormatUnsupported fails unless p is format_unsupported with exactly params.
func wantFormatUnsupported(t *testing.T, what string, p *errs.Error, params errs.Params) {
	t.Helper()
	if p == nil {
		t.Errorf("%s: no error, want format_unsupported with %v", what, params)
	} else if p.Code != errs.CodeFormatUnsupported || !maps.Equal(p.Params, params) {
		t.Errorf("%s: got %s with %v, want format_unsupported with %v", what, p.Code, p.Params, params)
	}
}

func TestGamesUseRefusesAnEmulatorThatDoesNotReadTheFormat(t *testing.T) {
	f := newFormatFixture(t, platform.ARM64)
	_, d := f.run("games", "use", f.nup("Wonder.nup", wonderID), "eden")
	wantFormatUnsupported(t, "games use", d.Error,
		errs.Params{"emulator": "eden", "system": "switch", "format": "nup", "arch": "aarch64"})
}

// A NUP game always says its version: 0 for a base never updated.
func TestGamesShowGivesTheVersionANUPFileHolds(t *testing.T) {
	f := newFormatFixture(t, platform.ARM64)
	path := filepath.Join(f.roms, "Bananza.nup")
	write(t, path, string(systemstest.NUP(systemstest.NUPPackage{TitleID: bananzaID},
		systemstest.NUPPackage{TitleID: bananzaID, Version: 458752, Kind: 1})))
	if g := f.show(path); g.Version == nil || *g.Version != 458752 {
		t.Errorf("got version %v, want 458752", g.Version)
	}
}

func TestGamesShowGivesVersionZeroOfANUPBaseAlone(t *testing.T) {
	f := newFormatFixture(t, platform.ARM64)
	if g := f.show(f.nup("Wonder.nup", wonderID)); g.Version == nil || *g.Version != 0 {
		t.Errorf("got version %v, want 0", g.Version)
	}
}

// noReader is a game's file in a format no emulator reads on the device: games show, games list --long and run say
// the same of it, format_unsupported with params.
func noReader(t *testing.T, f formatFixture, game string, params errs.Params) {
	t.Helper()
	t.Run("games show", func(t *testing.T) {
		g := f.show(game)
		if len(g.Problems) != 1 || g.Emulator != "" {
			t.Fatalf("emulator %q, problems %+v; want none and one problem", g.Emulator, g.Problems)
		}
		wantFormatUnsupported(t, "games show", g.Problems[0], params)
	})
	t.Run("games list", func(t *testing.T) {
		problems := f.listed()
		if len(problems) != 1 {
			t.Fatalf("problems %+v, want one", problems)
		}
		wantFormatUnsupported(t, "games list", problems[0], params)
	})
	t.Run("run", func(t *testing.T) {
		r, d := f.run("run", game)
		if r.code != ExitError {
			t.Errorf("code %d", r.code)
		}
		wantFormatUnsupported(t, "run", d.Error, params)
	})
}

// A NUP file has no emulator, though its system has.
func TestAFormatNoEmulatorReadsOnTheDeviceIsToldSo(t *testing.T) {
	f := newFormatFixture(t, platform.AMD64)
	noReader(t, f, f.nup("Wonder.nup", wonderID), errs.Params{"system": "switch", "format": "nup", "arch": "x86_64"})
}

// The same of a system with no emulator at all there: the file's format is the game's own problem, whatever doctor
// says of its system.
func TestAFormatNoEmulatorReadsIsToldOfASystemWithoutAnEmulatorToo(t *testing.T) {
	f := newFormatFixture(t, platform.AMD64)
	noReader(t, f, f.nup("Bananza.nup", bananzaID), errs.Params{"system": "switch2", "format": "nup", "arch": "x86_64"})
}
