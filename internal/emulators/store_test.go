package emulators

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/platform"
)

var now = time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)

func testStore(t *testing.T) Store {
	t.Helper()
	root := t.TempDir()
	dirs := paths.Dirs{Config: filepath.Join(root, "config"), Data: filepath.Join(root, "data")}
	return Store{Dirs: dirs, Arch: platform.Current(), Now: func() time.Time { return now }}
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
	v, err := s.InstallFile(Eden{}, elfOfThisArch(t), "")
	if err != nil {
		t.Fatal(err)
	}
	if v.Version != "local-"+v.SHA256[:12] || v.Arch != s.Arch || v.Verified || !v.InstalledAt.Equal(now) {
		t.Errorf("got %+v", v)
	}

	exe, err := s.CurrentExecutable(Eden{})
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(exe); err != nil || info.Mode().Perm() != 0o555 {
		t.Errorf("%s missing, or not executable and read-only: %v", exe, err)
	}
	if target, _ := os.Readlink(filepath.Join(filepath.Dir(exe), "current")); target != filepath.Base(exe) {
		t.Errorf("current -> %q, want %q", target, filepath.Base(exe))
	}
}

func TestInstallSameVersionTwiceKeepsOneRecord(t *testing.T) {
	s := testStore(t)
	for range 2 {
		if _, err := s.InstallFile(Eden{}, elfOfThisArch(t), "v0.2.1"); err != nil {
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
	_, err := s.InstallFile(Eden{}, elfOfThisArch(t), "")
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
		if _, err := s.InstallFile(Eden{}, src, ""); errs.CodeOf(err) != code {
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
		if _, err := s.InstallFile(Eden{}, elfOfThisArch(t), version); errs.CodeOf(err) != errs.Usage {
			t.Errorf("%q: got %v, want %s", version, err, errs.Usage)
		}
		if entries, _ := os.ReadDir(s.Dirs.Data); len(entries) != 0 {
			t.Errorf("%q: files written: %v", version, entries)
		}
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
	if _, err := s.InstallFile(Eden{}, elfOfThisArch(t), "v1"); err != nil {
		t.Fatal(err)
	}
	assertNoLeftovers(t, s)
}

func TestInstallWithNewerStateTouchesNoFile(t *testing.T) {
	s := testStore(t)
	writeState(t, s, `{"schema_version": 99}`)
	if _, err := s.InstallFile(Eden{}, elfOfThisArch(t), "v2"); errs.CodeOf(err) != errs.StateNewer {
		t.Fatalf("got %v, want %s", err, errs.StateNewer)
	}
	if _, err := os.Stat(s.Executable("eden", "v2")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("v2 AppImage written despite the refused state: %v", err)
	}
	assertNoLeftovers(t, s)
}

func TestCurrentExecutableWhenTheAppImageWasDeleted(t *testing.T) {
	s := testStore(t)
	if _, err := s.InstallFile(Eden{}, elfOfThisArch(t), "v1"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(s.Executable("eden", "v1")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CurrentExecutable(Eden{}); errs.CodeOf(err) != errs.EmulatorMissing {
		t.Errorf("got %v, want %s", err, errs.EmulatorMissing)
	}
}

func TestNullEntryInStateIsNotInstalled(t *testing.T) {
	s := testStore(t)
	writeState(t, s, `{"schema_version": 1, "emulators": {"eden": null}}`)
	if _, ok, err := s.Installed("eden"); ok || err != nil {
		t.Errorf("got ok=%v, err=%v; want not installed", ok, err)
	}
}

func writeState(t *testing.T, s Store, content string) {
	t.Helper()
	if err := os.MkdirAll(s.Dirs.State(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.file(), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCurrentExecutableWhenNotInstalled(t *testing.T) {
	if _, err := testStore(t).CurrentExecutable(Eden{}); errs.CodeOf(err) != errs.EmulatorMissing {
		t.Errorf("got %v, want %s", err, errs.EmulatorMissing)
	}
}

func TestStateFromNewerArmcadeIsRefused(t *testing.T) {
	s := testStore(t)
	writeState(t, s, `{"schema_version": 99}`)
	if _, _, err := s.Installed("eden"); errs.CodeOf(err) != errs.StateNewer {
		t.Errorf("got %v, want %s", err, errs.StateNewer)
	}
}

func TestStatuses(t *testing.T) {
	s := testStore(t)
	if _, err := s.InstallFile(Eden{}, elfOfThisArch(t), "v1"); err != nil {
		t.Fatal(err)
	}
	got, err := s.Statuses([]Emulator{Eden{}, fakeEmulator{}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !got[0].Installed || got[0].Current.Version != "v1" || got[1].Installed || got[1].Current != nil {
		t.Errorf("got %+v", got)
	}
}

// fakeEmulator is a second, never installed emulator.
type fakeEmulator struct{ Eden }

func (fakeEmulator) ID() string { return "fake" }
