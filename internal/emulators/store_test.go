package emulators

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/catalog"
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

// elfOfThisArch returns an ELF executable for the running architecture: the test binary itself, which extracts
// itself as an AppImage does (see emulatorstest).
func elfOfThisArch(t *testing.T) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return self
}

// installVersions installs the test binary as each of versions in turn.
func installVersions(t *testing.T, s Store, versions ...string) {
	t.Helper()
	for _, v := range versions {
		if _, err := s.InstallFile(eden, elfOfThisArch(t), v); err != nil {
			t.Fatal(err)
		}
	}
}

// onDisk returns the names in eden's folder, but for current-<arch>.
func onDisk(t *testing.T, s Store) []string {
	t.Helper()
	entries, err := os.ReadDir(s.dir("eden"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		if e.Name() != "current-"+string(s.Arch) {
			names = append(names, e.Name())
		}
	}
	return names
}

func TestInstallFileExtractsIt(t *testing.T) {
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
	if info, err := os.Stat(exe); err != nil || info.Mode().Perm()&0o111 == 0 {
		t.Errorf("%s missing or not executable: %v", exe, err)
	}
	name := "eden-" + v.Version + "-" + string(s.Arch) // the process list shows what runs
	if filepath.Base(exe) != "AppRun" || filepath.Base(filepath.Dir(exe)) != name {
		t.Errorf("runs %s, want %s/AppRun", exe, name)
	}
	if target, _ := os.Readlink(s.currentLink("eden")); target != name {
		t.Errorf("current -> %q, want %q", target, name)
	}
	if got := onDisk(t, s); !slices.Equal(got, []string{name}) {
		t.Errorf("on disk: %v, want only %s (no AppImage once extracted)", got, name)
	}
}

func TestInstallReplacesTheInstalledVersion(t *testing.T) {
	s := testStore(t)
	installVersions(t, s, "v1", "v2")
	v, ok, err := s.Installed(eden)
	if err != nil || !ok || v.Version != "v2" {
		t.Errorf("got %+v, ok=%v, err=%v", v, ok, err)
	}
	if got := onDisk(t, s); !slices.Equal(got, []string{"eden-v2-" + string(s.Arch)}) {
		t.Errorf("on disk: %v, want only v2", got)
	}
}

func TestInstallTheSameVersionAgainReplacesItsFiles(t *testing.T) {
	s := testStore(t)
	installVersions(t, s, "v1")
	stale := filepath.Join(s.versionDir("eden", "v1"), "stale")
	if err := os.WriteFile(stale, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	installVersions(t, s, "v1")
	if exists(stale) || !exists(s.Executable("eden", "v1")) {
		t.Error("want v1's folder replaced by the new install")
	}
	assertNoLeftovers(t, s)
}

func TestInstallRejectsOtherArchitecture(t *testing.T) {
	s := testStore(t)
	s.Arch = "sparc64"
	_, err := s.InstallFile(eden, elfOfThisArch(t), "")
	if errs.CodeOf(err) != errs.CodeArchMismatch {
		t.Errorf("got %v, want %s", err, errs.CodeArchMismatch)
	}
	if _, ok, _ := s.Installed(eden); ok {
		t.Error("a rejected build must not be installed")
	}
	assertNoLeftovers(t, s)
}

func TestInstallRejectsBadFiles(t *testing.T) {
	notELF := filepath.Join(t.TempDir(), "Eden.AppImage")
	if err := os.WriteFile(notELF, []byte("not an ELF"), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := map[string]errs.Code{
		notELF: errs.CodeInvalidFile,
		filepath.Join(t.TempDir(), "missing.AppImage"): errs.CodeNotFound,
	}
	for src, code := range tests {
		s := testStore(t)
		if _, err := s.InstallFile(eden, src, ""); errs.CodeOf(err) != code {
			t.Errorf("%s: got %v, want %s", filepath.Base(src), err, code)
		}
		assertNoLeftovers(t, s)
	}
}

// assertNoLeftovers checks an install left no staged file or extraction behind.
func assertNoLeftovers(t *testing.T, s Store) {
	t.Helper()
	for _, pattern := range []string{stagePattern, extractPattern} {
		if left, _ := filepath.Glob(filepath.Join(s.dir("eden"), pattern)); len(left) > 0 {
			t.Errorf("left behind: %v", left)
		}
	}
}

func TestInstallRejectsUnsafeVersionNames(t *testing.T) {
	for _, version := range []string{"../../escaped", "a/b", ".hidden", "v 1"} {
		s := testStore(t)
		if _, err := s.InstallFile(eden, elfOfThisArch(t), version); errs.CodeOf(err) != errs.CodeVersionInvalid {
			t.Errorf("%q: got %v, want %s", version, err, errs.CodeVersionInvalid)
		}
		if entries, _ := os.ReadDir(s.Dirs.Data); len(entries) != 0 {
			t.Errorf("%q: files written: %v", version, entries)
		}
	}
}

func TestInstallSweepsLeftoversOfAnInterruptedInstall(t *testing.T) {
	s := testStore(t)
	if err := os.MkdirAll(filepath.Join(s.dir("eden"), ".extract-123", "squashfs-root"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.dir("eden"), ".install-123.AppImage"), []byte("half"), 0o600); err != nil {
		t.Fatal(err)
	}
	installVersions(t, s, "v1")
	assertNoLeftovers(t, s)
}

func TestCurrentExecutableWhenItsFilesWereDeleted(t *testing.T) {
	s := testStore(t)
	installVersions(t, s, "v1")
	if err := os.Remove(s.Executable("eden", "v1")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CurrentExecutable(eden); errs.CodeOf(err) != errs.CodeEmulatorMissing {
		t.Errorf("got %v, want %s", err, errs.CodeEmulatorMissing)
	}
}

func TestCurrentExecutableWhenNotInstalled(t *testing.T) {
	if _, err := testStore(t).CurrentExecutable(eden); errs.CodeOf(err) != errs.CodeEmulatorMissing {
		t.Errorf("got %v, want %s", err, errs.CodeEmulatorMissing)
	}
}

func TestStatuses(t *testing.T) {
	s := testStore(t)
	installVersions(t, s, "v1")
	got, err := NewInstallations(s).Statuses([]Build{eden, {ID: "eden-nightly", Name: "Eden nightly", Emulator: Eden{}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !got[0].Installed || got[0].Current.Version != "v1" || got[0].Adapter != "eden" ||
		got[1].Installed || got[1].Current != nil {
		t.Errorf("got %+v", got)
	}
}

// The icon is the file .DirIcon leads to inside the version's folder; none, or one outside it, is no icon.
func TestInstalledGivesTheIconItsAppImageCarries(t *testing.T) {
	s := testStore(t)
	installVersions(t, s, "v1")
	dir := s.versionDir(eden.ID, "v1")
	icon := func() string {
		v, _, err := s.Installed(eden)
		if err != nil {
			t.Fatal(err)
		}
		return v.Icon
	}
	want, err := filepath.EvalSymlinks(filepath.Join(dir, "emulator.png"))
	if err != nil {
		t.Fatal(err)
	}
	if got := icon(); got != want {
		t.Errorf("icon %q, want %q", got, want)
	}
	link := filepath.Join(dir, dirIcon)
	outside := filepath.Join(t.TempDir(), "other.png")
	if err := os.WriteFile(outside, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]string{"outside its folder": outside, "missing": "nope.png", "a folder": "."} {
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		if got := icon(); got != "" {
			t.Errorf("icon %s: got %q, want none", name, got)
		}
	}
}

func TestRemove(t *testing.T) {
	s := testStore(t)
	installVersions(t, s, "v1")
	installPacked(t, s, "v0", false) // left by an older armcade

	if err := s.Remove(eden); err != nil {
		t.Fatal(err)
	}
	if got := onDisk(t, s); len(got) != 0 || exists(s.currentLink("eden")) {
		t.Errorf("left in the emulator's folder: %v", got)
	}
	if _, found, _ := s.Installed(eden); found {
		t.Error("still installed")
	}
	if err := s.Remove(eden); errs.CodeOf(err) != errs.CodeEmulatorMissing {
		t.Errorf("again: got %v, want %s", err, errs.CodeEmulatorMissing)
	}
}

func TestEachArchSeesItsOwnBuilds(t *testing.T) {
	s := testStore(t)
	other := s
	other.Arch = "riscv64" // a folder copied from a machine of another architecture
	installVersions(t, s, "v1")
	if err := os.Mkdir(other.versionDir("eden", "v9"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := other.Installed(eden); ok {
		t.Error("a build for another architecture counts as installed")
	}
	installVersions(t, s, "v2")
	if v, ok, _ := s.Installed(eden); !ok || v.Version != "v2" || !exists(other.versionDir("eden", "v9")) {
		t.Errorf("got %+v; want v2 installed and the other architecture's build left alone", v)
	}
}

func TestVersionsWithDashesKeepTheirName(t *testing.T) {
	s := testStore(t)
	installVersions(t, s, "v0.2.0-rc1")
	if v, _, _ := s.Installed(eden); v.Version != "v0.2.0-rc1" {
		t.Errorf("got %+v", v)
	}
}

// installPacked installs the test binary as an older armcade did: version's AppImage, current when current is set.
func installPacked(t *testing.T, s Store, version string, current bool) {
	t.Helper()
	if err := os.MkdirAll(s.dir("eden"), 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(elfOfThisArch(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.packedFile("eden", version), data, 0o555); err != nil {
		t.Fatal(err)
	}
	if current {
		if err := os.Symlink(filepath.Base(s.packedFile("eden", version)), s.currentLink("eden")); err != nil {
			t.Fatal(err)
		}
	}
}

func TestReadyTidiesUpWhatAnOlderArmcadeInstalled(t *testing.T) {
	s := testStore(t)
	installPacked(t, s, "v0", false) // a rollback it kept
	installPacked(t, s, "v1", true)
	if err := os.MkdirAll(s.versionDir("eden", "v-1"), 0o755); err != nil {
		t.Fatal(err)
	}
	before, ok, err := s.Installed(eden)
	if err != nil || !ok || before.Version != "v1" || !before.packed {
		t.Fatalf("an AppImage installed before must count: %+v, %v, %v", before, ok, err)
	}

	if err := s.Ready(eden); err != nil {
		t.Fatal(err)
	}
	after, _, _ := s.Installed(eden)
	if after.Version != "v1" || after.packed || !after.InstalledAt.Equal(before.InstalledAt) {
		t.Errorf("got %+v; want v1 extracted, installed when its AppImage was", after)
	}
	if got := onDisk(t, s); !slices.Equal(got, []string{s.versionName("eden", "v1")}) || !exists(s.Executable("eden", "v1")) {
		t.Errorf("on disk: %v, want only v1's files", got)
	}
	if target, _ := os.Readlink(s.currentLink("eden")); target != s.versionName("eden", "v1") {
		t.Errorf("current -> %q", target)
	}
	if err := s.Ready(eden); err != nil { // nothing left to do
		t.Fatal(err)
	}
	if err := testStore(t).Ready(eden); err != nil { // nothing installed
		t.Fatal(err)
	}
}

func TestRemoveAllDeletesReadOnlyFolders(t *testing.T) {
	root := filepath.Join(t.TempDir(), "eden-v1")
	if err := os.MkdirAll(filepath.Join(root, "usr", "share"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(root, "usr"), 0o555); err != nil { // as an AppImage may hold
		t.Fatal(err)
	}
	if err := removeAll(root); err != nil || exists(root) {
		t.Errorf("got %v, exists=%v", err, exists(root))
	}
}

// duck is a build that must run from its AppImage, as DuckStation's official ones.
var duck = Build{ID: "duckstation", Name: "DuckStation", Emulator: DuckStation{}, Entry: catalog.Entry{
	Install: catalog.Install{Type: catalog.InstallTypeAppImage, Run: catalog.RunTypeMounted},
}}

// names returns what is in the folder of the emulator id, but for current-<arch>.
func names(t *testing.T, s Store, id string) []string {
	t.Helper()
	entries, err := os.ReadDir(s.dir(id))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		if e.Name() != "current-"+string(s.Arch) {
			names = append(names, e.Name())
		}
	}
	return names
}

func TestInstallKeepsTheAppImageOfAMountedBuild(t *testing.T) {
	s := testStore(t)
	if _, err := s.InstallFile(duck, elfOfThisArch(t), "v1"); err != nil {
		t.Fatal(err)
	}
	name := "duckstation-v1-" + string(s.Arch) + ".AppImage"
	exe, err := s.CurrentExecutable(duck)
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(exe); err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		t.Errorf("%s is not an executable file: %v", exe, err)
	}
	if filepath.Base(exe) != name {
		t.Errorf("runs %s, want %s", exe, name)
	}
	if got := names(t, s, duck.ID); !slices.Equal(got, []string{name}) {
		t.Errorf("on disk: %v, want only %s", got, name)
	}
	if v, ok, err := s.Installed(duck); err != nil || !ok || v.Version != "v1" {
		t.Errorf("installed: %+v, %v, %v", v, ok, err)
	}
}

func TestInstallReplacesTheAppImageOfAMountedBuild(t *testing.T) {
	s := testStore(t)
	for _, v := range []string{"v1", "v2", "v2"} {
		if _, err := s.InstallFile(duck, elfOfThisArch(t), v); err != nil {
			t.Fatal(err)
		}
	}
	if got := names(t, s, duck.ID); !slices.Equal(got, []string{"duckstation-v2-" + string(s.Arch) + ".AppImage"}) {
		t.Errorf("on disk: %v, want only v2's AppImage", got)
	}
}

func TestReadyLeavesTheAppImageOfAMountedBuild(t *testing.T) {
	s := testStore(t)
	if _, err := s.InstallFile(duck, elfOfThisArch(t), "v1"); err != nil {
		t.Fatal(err)
	}
	if err := s.Ready(duck); err != nil {
		t.Fatal(err)
	}
	if got := names(t, s, duck.ID); !slices.Equal(got, []string{"duckstation-v1-" + string(s.Arch) + ".AppImage"}) {
		t.Errorf("on disk: %v, want its AppImage still", got)
	}
}

// A mounted build an armcade that extracted every AppImage installed cannot run: it reads as not installed, so run
// installs it again, and that install clears the extracted files.
func TestAMountedBuildFoundExtractedIsNotInstalled(t *testing.T) {
	s := testStore(t)
	extracted := Build{ID: duck.ID, Name: duck.Name, Emulator: duck.Emulator}
	if _, err := s.InstallFile(extracted, elfOfThisArch(t), "v1"); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.Installed(duck); err != nil || ok {
		t.Errorf("installed: %v, %v; want not installed", ok, err)
	}
	if err := s.Ready(duck); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CurrentExecutable(duck); errs.CodeOf(err) != errs.CodeEmulatorMissing {
		t.Errorf("got %v, want %s", err, errs.CodeEmulatorMissing)
	}
	if _, err := s.InstallFile(duck, elfOfThisArch(t), "v1"); err != nil {
		t.Fatal(err)
	}
	if got := names(t, s, duck.ID); !slices.Equal(got, []string{"duckstation-v1-" + string(s.Arch) + ".AppImage"}) {
		t.Errorf("on disk: %v, want only the AppImage", got)
	}
}

func TestRemoveDeletesTheAppImageOfAMountedBuild(t *testing.T) {
	s := testStore(t)
	if _, err := s.InstallFile(duck, elfOfThisArch(t), "v1"); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(duck); err != nil {
		t.Fatal(err)
	}
	if got := names(t, s, duck.ID); len(got) != 0 || exists(s.currentLink(duck.ID)) {
		t.Errorf("left in the emulator's folder: %v", got)
	}
}
