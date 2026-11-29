package emulators

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/platform"
)

// eden is the Eden build the store tests install.
var eden = Build{ID: "eden", Name: "Eden", Emulator: Eden{}}

func testStore(t *testing.T) Store {
	t.Helper()
	root := t.TempDir()
	dirs := paths.Dirs{Config: filepath.Join(root, "config"), Data: filepath.Join(root, "data")}
	return Store{Dirs: dirs, Arch: platform.Current()}
}

// elfOfThisArch returns an ELF executable for the running architecture: the test binary itself.
func elfOfThisArch(t *testing.T) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return self
}

func TestInstallFileMakesItCurrent(t *testing.T) {
	s := testStore(t)
	v, err := s.InstallFile(eden, elfOfThisArch(t), "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(v.Version, "local-") || len(v.Version) != len("local-")+12 || v.InstalledAt.IsZero() {
		t.Errorf("got %+v", v)
	}

	exe, err := s.CurrentExecutable(eden)
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(exe); err != nil || info.Mode().Perm() != 0o555 {
		t.Errorf("%s missing, or not executable and read-only: %v", exe, err)
	}
	if target, _ := os.Readlink(s.currentLink("eden")); target != filepath.Base(exe) {
		t.Errorf("current -> %q, want %q", target, filepath.Base(exe))
	}
}

func TestInstallSameVersionTwiceKeepsOneRecord(t *testing.T) {
	s := testStore(t)
	for range 2 {
		if _, err := s.InstallFile(eden, elfOfThisArch(t), "v0.2.1"); err != nil {
			t.Fatal(err)
		}
	}
	inst, ok, err := s.Installed("eden")
	if err != nil || !ok || inst.Current != "v0.2.1" || len(inst.Versions) != 1 {
		t.Errorf("got %+v, ok=%v, err=%v", inst, ok, err)
	}
}

func TestInstallRejectsOtherArchitecture(t *testing.T) {
	s := testStore(t)
	s.Arch = "sparc64"
	_, err := s.InstallFile(eden, elfOfThisArch(t), "")
	if errs.CodeOf(err) != errs.ArchMismatch {
		t.Errorf("got %v, want %s", err, errs.ArchMismatch)
	}
	if _, ok, _ := s.Installed("eden"); ok {
		t.Error("a rejected build must not be installed")
	}
	assertNoLeftovers(t, s)
}

func TestInstallRejectsBadFiles(t *testing.T) {
	notELF := filepath.Join(t.TempDir(), "Eden.AppImage")
	if err := os.WriteFile(notELF, []byte("not an ELF"), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := map[string]string{
		notELF: errs.InvalidFile,
		filepath.Join(t.TempDir(), "missing.AppImage"): errs.NotFound,
	}
	for src, code := range tests {
		s := testStore(t)
		if _, err := s.InstallFile(eden, src, ""); errs.CodeOf(err) != code {
			t.Errorf("%s: got %v, want %s", filepath.Base(src), err, code)
		}
		assertNoLeftovers(t, s)
	}
}

// assertNoLeftovers checks a failed install left no staged file behind.
func assertNoLeftovers(t *testing.T, s Store) {
	t.Helper()
	if left, _ := filepath.Glob(filepath.Join(s.dir("eden"), stagePattern)); len(left) > 0 {
		t.Errorf("staged files left behind: %v", left)
	}
}

func TestInstallRejectsUnsafeVersionNames(t *testing.T) {
	for _, version := range []string{"../../escaped", "a/b", ".hidden", "v 1"} {
		s := testStore(t)
		if _, err := s.InstallFile(eden, elfOfThisArch(t), version); errs.CodeOf(err) != errs.VersionInvalid {
			t.Errorf("%q: got %v, want %s", version, err, errs.VersionInvalid)
		}
		if entries, _ := os.ReadDir(s.Dirs.Data); len(entries) != 0 {
			t.Errorf("%q: files written: %v", version, entries)
		}
	}
}

func TestInstallAsideKeepsTheCurrentVersion(t *testing.T) {
	s := testStore(t)
	installVersions(t, s, "v1")
	in, err := os.Open(elfOfThisArch(t))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	if _, err := s.Install(eden, in, "nightly", false); err != nil {
		t.Fatal(err)
	}
	inst, _, _ := s.Installed("eden")
	if inst.Current != "v1" || len(inst.Versions) != 2 {
		t.Errorf("got %+v; want v1 current, nightly beside it", inst)
	}
}

func TestInstallSweepsLeftoversOfAnInterruptedInstall(t *testing.T) {
	s := testStore(t)
	if err := os.MkdirAll(s.dir("eden"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.dir("eden"), ".install-123.AppImage"), []byte("half"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.InstallFile(eden, elfOfThisArch(t), "v1"); err != nil {
		t.Fatal(err)
	}
	assertNoLeftovers(t, s)
}

func TestCurrentExecutableWhenTheAppImageWasDeleted(t *testing.T) {
	s := testStore(t)
	if _, err := s.InstallFile(eden, elfOfThisArch(t), "v1"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(s.Executable("eden", "v1")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CurrentExecutable(eden); errs.CodeOf(err) != errs.EmulatorMissing {
		t.Errorf("got %v, want %s", err, errs.EmulatorMissing)
	}
}

func TestCurrentExecutableWhenNotInstalled(t *testing.T) {
	if _, err := testStore(t).CurrentExecutable(eden); errs.CodeOf(err) != errs.EmulatorMissing {
		t.Errorf("got %v, want %s", err, errs.EmulatorMissing)
	}
}

func TestStatuses(t *testing.T) {
	s := testStore(t)
	if _, err := s.InstallFile(eden, elfOfThisArch(t), "v1"); err != nil {
		t.Fatal(err)
	}
	got, err := s.Statuses([]Build{eden, {ID: "eden-nightly", Name: "Eden nightly", Emulator: Eden{}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !got[0].Installed || got[0].Current.Version != "v1" || got[0].Adapter != "eden" ||
		got[1].Installed || got[1].Current != nil {
		t.Errorf("got %+v", got)
	}
}

// installVersions installs the test binary as each of versions, the last one ending current.
func installVersions(t *testing.T, s Store, versions ...string) {
	t.Helper()
	for _, v := range versions {
		if _, err := s.InstallFile(eden, elfOfThisArch(t), v); err != nil {
			t.Fatal(err)
		}
	}
}

func TestUseSwitchesTheCurrentVersion(t *testing.T) {
	s := testStore(t)
	installVersions(t, s, "v1", "v2")

	v, err := s.Use(eden, "v1")
	if err != nil || v.Version != "v1" {
		t.Fatalf("got %+v, %v", v, err)
	}
	if exe, _ := s.CurrentExecutable(eden); exe != s.Executable("eden", "v1") {
		t.Errorf("current executable %q", exe)
	}
	want := "eden-v1-" + string(s.Arch) + ".AppImage" // the process list shows what runs
	if target, _ := os.Readlink(filepath.Join(s.Dirs.Emulators(), "eden", "current-"+string(s.Arch))); target != want {
		t.Errorf("current -> %q", target)
	}
	if _, err := s.Use(eden, "v9"); errs.CodeOf(err) != errs.NotFound {
		t.Errorf("unknown version: got %v, want %s", err, errs.NotFound)
	}
	if err := os.Remove(s.Executable("eden", "v2")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Use(eden, "v2"); errs.CodeOf(err) != errs.NotFound {
		t.Errorf("deleted AppImage: got %v, want %s", err, errs.NotFound)
	}
}

func TestRemoveOneVersion(t *testing.T) {
	s := testStore(t)
	installVersions(t, s, "v1", "v2")

	if err := s.Remove(eden, "v2"); errs.CodeOf(err) != errs.VersionCurrent {
		t.Errorf("current version: got %v, want %s", err, errs.VersionCurrent)
	}
	if err := s.Remove(eden, "v9"); errs.CodeOf(err) != errs.NotFound {
		t.Errorf("unknown version: got %v, want %s", err, errs.NotFound)
	}
	if err := s.Remove(eden, "v1"); err != nil {
		t.Fatal(err)
	}
	if exists(s.Executable("eden", "v1")) || !exists(s.Executable("eden", "v2")) {
		t.Error("want v1's AppImage deleted and v2's kept")
	}
	if inst, _, _ := s.Installed("eden"); len(inst.Versions) != 1 || inst.Current != "v2" {
		t.Errorf("installed: %+v", inst)
	}
}

func TestRemoveEveryVersion(t *testing.T) {
	s := testStore(t)
	installVersions(t, s, "v1", "v2")

	if err := s.Remove(eden, ""); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(filepath.Join(s.Dirs.Emulators(), "eden")); len(entries) != 0 {
		t.Errorf("left in the emulator's folder: %v", entries)
	}
	if _, found, _ := s.Installed("eden"); found {
		t.Error("still installed")
	}
	if err := s.Remove(eden, ""); errs.CodeOf(err) != errs.EmulatorMissing {
		t.Errorf("again: got %v, want %s", err, errs.EmulatorMissing)
	}
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestEachArchSeesItsOwnBuilds(t *testing.T) {
	s := testStore(t)
	installVersions(t, s, "v1")
	other := s
	other.Arch = "riscv64" // a folder copied from a machine of another architecture
	if _, ok, _ := other.Installed("eden"); ok {
		t.Error("an AppImage for another architecture counts as installed")
	}
	if inst, ok, _ := s.Installed("eden"); !ok || inst.Current != "v1" {
		t.Errorf("got %+v", inst)
	}
}

func TestVersionsWithDashesKeepTheirName(t *testing.T) {
	s := testStore(t)
	installVersions(t, s, "v0.2.0-rc1")
	if inst, _, _ := s.Installed("eden"); inst.Current != "v0.2.0-rc1" {
		t.Errorf("got %+v", inst)
	}
}
