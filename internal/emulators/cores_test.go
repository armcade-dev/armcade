package emulators

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/emulators/emulatorstest"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

// coreZip is the buildbot's zip of core, built for arch.
func coreZip(core string, arch platform.Arch) []byte {
	return systemstest.Zip(map[string]string{CoreFile(core): string(emulatorstest.ELF(arch))})
}

func testCores(t *testing.T, arch platform.Arch) CoreStore {
	t.Helper()
	return CoresOf(RetroArch{}, Home{Data: t.TempDir()}, arch)
}

func installCore(t *testing.T, s CoreStore, core, version string) {
	t.Helper()
	if _, err := s.Install(core, bytes.NewReader(coreZip(core, s.Arch)), version); err != nil {
		t.Fatal(err)
	}
}

func TestCoresAreInstalledOneVersionEachInRetroArchsDataFolder(t *testing.T) {
	s := testCores(t, platform.Current())
	if got, err := s.List(); err != nil || len(got) != 0 {
		t.Errorf("none installed: got %v, %v", got, err)
	}
	if _, err := s.Path("snes9x"); errs.CodeOf(err) != errs.CodeCoreMissing {
		t.Errorf("a core not installed: got %v, want core_missing", err)
	}
	installCore(t, s, "snes9x", "2026-12-01")
	installCore(t, s, "mesen-s", "2026-12-02")
	installCore(t, s, "snes9x", "2026-12-04") // an update
	cores, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(cores))
	for _, c := range cores {
		got = append(got, c.ID+" "+c.Version)
	}
	if want := []string{"mesen-s 2026-12-02", "snes9x 2026-12-04"}; !slices.Equal(got, want) {
		t.Errorf("installed %v, want %v", got, want)
	}
	path, err := s.Path("snes9x")
	want := filepath.Join(filepath.Dir(s.Dir), "cores", "snes9x-2026-12-04-"+string(s.Arch), "snes9x_libretro.so")
	if err != nil || path != want || filepath.Base(filepath.Dir(s.Dir)) != "retroarch" {
		t.Errorf("snes9x: got %s, %v; want %s", path, err, want)
	}
	if entries, _ := os.ReadDir(s.Dir); len(entries) != 2 {
		t.Errorf("on disk %v, want one folder per core", entries)
	}
	other := s
	other.Arch = platform.AMD64
	if s.Arch == platform.AMD64 {
		other.Arch = platform.ARM64
	}
	if got, _ := other.List(); len(got) != 0 {
		t.Errorf("another arch's cores: %v, want none", got)
	}
}

func TestCoreStatusesAreTheRecommendedInOrderThenTheOtherInstalled(t *testing.T) {
	s := testCores(t, platform.AMD64) // where the buildbot builds every recommended core
	installCore(t, s, "snes9x", "2026-01-02")
	installCore(t, s, "2048", "2026-01-03")
	got, err := s.Statuses()
	if err != nil {
		t.Fatal(err)
	}
	want := RetroArch{}.Cores()
	if len(got) != len(want)+1 {
		t.Fatalf("got %d cores, want the %d recommended and 2048", len(got), len(want))
	}
	for i, c := range want {
		if got[i].ID != c.ID || got[i].Name != c.Name || !slices.Equal(got[i].Systems, c.Systems) {
			t.Errorf("core %d: got %+v, want %+v", i, got[i], c)
		}
	}
	i := slices.IndexFunc(got, func(c CoreStatus) bool { return c.ID == "snes9x" })
	if got[i].Installed != "2026-01-02" {
		t.Errorf("snes9x: got installed %q, want 2026-01-02", got[i].Installed)
	}
	if last := got[len(got)-1]; last.ID != "2048" || last.Name != "2048" || last.Systems != nil ||
		last.Installed != "2026-01-03" {
		t.Errorf("the other installed core: got %+v", last)
	}
}

func TestCoreStatusesLeaveOutTheCoresNotBuiltForTheDevice(t *testing.T) {
	s := testCores(t, platform.ARM64)
	installCore(t, s, "sameboy", "2026-01-02") // copied by hand: shown, as any installed core
	got, err := s.Statuses()
	if err != nil {
		t.Fatal(err)
	}
	has := func(id string) bool { return slices.ContainsFunc(got, func(c CoreStatus) bool { return c.ID == id }) }
	if has("bsnes_hd_beta") || !has("sameboy") || !has("snes9x") {
		t.Errorf("aarch64 offers %v", got)
	}
}

func TestInstallCoreRejectsWhatIsNoCoreOfTheDevice(t *testing.T) {
	s := testCores(t, platform.Current())
	other := platform.AMD64
	if s.Arch == platform.AMD64 {
		other = platform.ARM64
	}
	damaged := coreZip("snes9x", s.Arch)
	damaged[len(damaged)/3] ^= 0xff
	tests := map[string]struct {
		core, version string
		zip           []byte
		code          errs.Code
	}{
		"another arch's":            {"snes9x", "2026-12-04", coreZip("snes9x", other), errs.CodeArchMismatch},
		"a zip of another core":     {"snes9x", "2026-12-04", coreZip("mgba", s.Arch), errs.CodeInvalidFile},
		"a damaged zip":             {"snes9x", "2026-12-04", damaged, errs.CodeInvalidFile},
		"not a zip":                 {"snes9x", "2026-12-04", []byte("core"), errs.CodeInvalidFile},
		"a version that is no date": {"snes9x", "../x", coreZip("snes9x", s.Arch), errs.CodeVersionInvalid},
		"a name out of its folder":  {"../snes9x", "2026-12-04", coreZip("../snes9x", s.Arch), errs.CodeUsage},
	}
	for name, tt := range tests {
		if _, err := s.Install(tt.core, bytes.NewReader(tt.zip), tt.version); errs.CodeOf(err) != tt.code {
			t.Errorf("%s: got %v, want %s", name, err, tt.code)
		}
	}
	if entries, _ := os.ReadDir(s.Dir); len(entries) != 0 {
		t.Errorf("left on disk: %v", entries)
	}
}

// retroarch_cores.json: cores named as files can be, each recommended for some system, no system recommended twice
// the same core.
func TestRetroArchsCores(t *testing.T) {
	cores := RetroArch{}.Cores()
	if len(cores) == 0 {
		t.Fatal("no cores")
	}
	seen := map[string]bool{}
	for _, c := range cores {
		if CheckCore(c.ID) != nil || c.Name == "" || len(c.Systems) == 0 || seen[c.ID] {
			t.Errorf("core %+v", c)
		}
		seen[c.ID] = true
	}
	got := RecommendedCores(RetroArch{}, systems.ID("psx"))
	if len(got) < 2 || got[0].ID != "swanstation" || got[1].ID != "pcsx_rearmed" {
		t.Errorf("psx: %+v, want SwanStation then PCSX-ReARMed", got)
	}
}

// Every system RetroArch runs by default has a core recommended, and every system a core is recommended for is one
// armcade recognises.
func TestRetroArchsCoresCoverItsSystems(t *testing.T) {
	c, err := catalog.Embedded{}.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	known := map[systems.ID]bool{}
	for _, s := range systems.All() {
		known[s.ID()] = true
	}
	for _, core := range (RetroArch{}).Cores() {
		for _, s := range core.Systems {
			if !known[s] {
				t.Errorf("%s: system %q unknown", core.ID, s)
			}
		}
	}
	for system, byArch := range c.Defaults {
		for arch, id := range byArch {
			if b, ok := c.Emulators[id]; ok && b.Adapter == retroarchID &&
				len(RecommendedCores(RetroArch{}, systems.ID(system))) == 0 {
				t.Errorf("%s on %s: RetroArch with no core recommended", system, arch)
			}
		}
	}
	if c.Defaults["psx"][platform.ARM64] != "duckstation" {
		t.Error("PSX games run with DuckStation unless chosen otherwise")
	}
}
