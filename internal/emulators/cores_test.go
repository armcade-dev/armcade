package emulators

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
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
	if path, ok, err := s.Path("snes9x"); path != "" || ok || err != nil {
		t.Errorf("a core not installed: got %q, %v, %v; want none", path, ok, err)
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
	path, ok, err := s.Path("snes9x")
	want := filepath.Join(filepath.Dir(s.Dir), "cores", "snes9x-2026-12-04-"+string(s.Arch), "snes9x_libretro.so")
	if err != nil || !ok || path != want || filepath.Base(filepath.Dir(s.Dir)) != "retroarch" {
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

// coreTar is the archive hakuX-lr releases its core in for arch: the core and its .info in lib/libretro/, among
// other files.
func coreTar(arch platform.Arch) []byte {
	return emulatorstest.TarGz(
		emulatorstest.TarFile{Name: "hakux-lr-0.39.1/README.md", Data: []byte("read me")},
		emulatorstest.TarFile{Name: "hakux-lr-0.39.1/hakux-lr_libretro.so", Link: "/etc/passwd"},
		emulatorstest.TarFile{Name: "hakux-lr-0.39.1/lib/libretro/hakux-lr_libretro.so", Data: emulatorstest.ELF(arch)},
		emulatorstest.TarFile{Name: "hakux-lr-0.39.1/lib/libretro/hakux-lr_libretro.info", Data: []byte("corename")},
		emulatorstest.TarFile{Name: "../../escaped", Data: []byte("out")})
}

func TestACoreOfItsOwnProjectInstallsFromItsTarWithItsInfoAtItsReleasesVersion(t *testing.T) {
	s := testCores(t, platform.Current())
	c, err := s.Install("hakux-lr", bytes.NewReader(coreTar(s.Arch)), "0.39.1")
	if err != nil || c.ID != "hakux-lr" || c.Version != "0.39.1" {
		t.Fatalf("installed %+v, %v", c, err)
	}
	dir := filepath.Join(s.Dir, "hakux-lr-0.39.1-"+string(s.Arch))
	if path, _, err := s.Path("hakux-lr"); err != nil || path != filepath.Join(dir, "hakux-lr_libretro.so") {
		t.Errorf("its file: %s, %v", path, err)
	}
	entries, _ := os.ReadDir(dir)
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name()
	}
	if want := []string{"hakux-lr_libretro.info", "hakux-lr_libretro.so"}; !slices.Equal(names, want) {
		t.Errorf("unpacked %v, want only %v", names, want)
	}
	if _, err := s.Install("hakux-lr", bytes.NewReader(coreTar(s.Arch)), "0.40.0"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.List(); len(got) != 1 || got[0].Version != "0.40.0" {
		t.Errorf("after an update: %+v, want 0.40.0 alone", got)
	}
}

func TestInstallCoreRejectsATarThatIsNoCore(t *testing.T) {
	s := testCores(t, platform.Current())
	so := emulatorstest.TarFile{Name: "lib/hakux-lr_libretro.so", Data: emulatorstest.ELF(s.Arch)}
	whole := coreTar(s.Arch)
	for name, tar := range map[string][]byte{
		"without the core":    emulatorstest.TarGz(emulatorstest.TarFile{Name: "README.md", Data: []byte("read me")}),
		"with the core twice": emulatorstest.TarGz(so, emulatorstest.TarFile{Name: "old/hakux-lr_libretro.so", Data: so.Data}),
		"cut short":           whole[:len(whole)/2],
		"what is no core":     emulatorstest.TarGz(emulatorstest.TarFile{Name: so.Name, Data: []byte("text")}),
	} {
		if _, err := s.Install("hakux-lr", bytes.NewReader(tar), "0.39.1"); errs.CodeOf(err) != errs.CodeInvalidFile {
			t.Errorf("%s: got %v, want %s", name, err, errs.CodeInvalidFile)
		}
	}
	if entries, _ := os.ReadDir(s.Dir); len(entries) != 0 {
		t.Errorf("left on disk: %v", entries)
	}
}

// A core with an origin of its own is offered on the arches its origin names a file for.
func TestACoreOfItsOwnOriginIsBuiltForTheArchesItNamesFilesFor(t *testing.T) {
	cores := RecommendedCores(RetroArch{}, systems.XboxID)
	if len(cores) != 1 || cores[0].ID != "hakux-lr" || cores[0].Origin == nil {
		t.Fatalf("xbox: %+v, want hakuX-lr from its own origin", cores)
	}
	if c := cores[0]; !c.BuiltFor(platform.ARM64) || !c.BuiltFor(platform.AMD64) || c.BuiltFor("riscv64") {
		t.Errorf("built for: %+v", c.Origin.Files)
	}
}

// hakuX-lr's stable releases are followed, versioned by what a core's folder can be named with; not its nightlies nor
// its experimental builds.
func TestHakuXFollowsItsStableReleases(t *testing.T) {
	tags := RecommendedCores(RetroArch{}, systems.XboxID)[0].Origin.Tags
	if m := tags.FindStringSubmatch("linux-v0.39.1"); m == nil || !validCoreVer.MatchString(m[tags.SubexpIndex("version")]) ||
		m[tags.SubexpIndex("version")] != "0.39.1" {
		t.Errorf("linux-v0.39.1: %v, want version 0.39.1", m)
	}
	for _, tag := range []string{"nightly-2026-12-03", "linux-v0.18.1-exp.2", "android-v0.39.1", "v0.39.1"} {
		if tags.MatchString(tag) {
			t.Errorf("%s is followed", tag)
		}
	}
}

// Two versions of a core on disk, as an install cut short leaves them: the newest is the one installed, its
// numbers compared, not its text.
func TestTheNewestOfTwoVersionsOfACoreIsTheOneInstalled(t *testing.T) {
	s := testCores(t, platform.Current())
	for _, core := range [][3]string{{"hakux-lr", "0.9.0", "0.10.0"}, {"snes9x", "2026-09-30", "2026-10-01"},
		{"mgba", "1.2", "1.2.1"}} {
		for _, version := range core[1:] {
			dir := filepath.Join(s.Dir, core[0]+"-"+version+"-"+string(s.Arch))
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, CoreFile(core[0])), emulatorstest.ELF(s.Arch), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if got, _, err := s.Find(core[0]); err != nil || got.Version != core[2] {
			t.Errorf("%s: %+v, %v; want %s", core[0], got, err, core[2])
		}
	}
}

func TestInstallCoreRejectsATarWhoseCoreIsLargerThanAnyIs(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "hakux-lr_libretro.so", Mode: 0o755, Size: 5 << 30, Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil { // the header alone: the size it declares is refused before any of it is read
		t.Fatal(err)
	}
	s := testCores(t, platform.Current())
	if _, err := s.Install("hakux-lr", &buf, "0.39.1"); errs.CodeOf(err) != errs.CodeInvalidFile {
		t.Errorf("got %v, want %s", err, errs.CodeInvalidFile)
	}
	if entries, _ := os.ReadDir(s.Dir); len(entries) != 0 {
		t.Errorf("left on disk: %v", entries)
	}
}
