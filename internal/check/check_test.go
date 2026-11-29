package check

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/systems"
)

const prodKeys = "header_key = 00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff\n"

type fixture struct {
	store  emulators.Store
	config config.Store
	bios   string // a folder with Switch keys and firmware
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	root := t.TempDir()
	dirs := paths.Dirs{Config: filepath.Join(root, "config"), Data: filepath.Join(root, "data")}
	bios := filepath.Join(root, "BIOS")
	write(t, filepath.Join(bios, "prod.keys"), prodKeys)
	for i := range 30 {
		write(t, filepath.Join(bios, "firmware", fmt.Sprintf("%02d.nca", i)), "x")
	}
	return fixture{
		store:  emulators.Store{Dirs: dirs, Arch: platform.Current(), Now: time.Now},
		config: config.Store{Dirs: dirs},
		bios:   bios,
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (f fixture) installEden(t *testing.T) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.InstallFile(emulators.Eden{}, self, "v1"); err != nil {
		t.Fatal(err)
	}
}

func (f fixture) setDir(t *testing.T, dir string) {
	t.Helper()
	if _, err := f.config.Set(config.GlobalTarget, config.SystemFilesDir, dir); err != nil {
		t.Fatal(err)
	}
}

func codes(t *testing.T, f fixture) []string {
	t.Helper()
	problems, err := New(f.store, f.config, systems.All()).Emulator(emulators.Eden{})
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, p := range problems {
		out = append(out, p.Code)
	}
	return out
}

func TestEmulatorProblems(t *testing.T) {
	tests := map[string]struct {
		install bool
		dir     func(f fixture) string // nil leaves system_files.dir unset
		want    []string
	}{
		"nothing done":             {false, nil, []string{errs.EmulatorMissing, errs.SystemFilesMissing}},
		"installed, no folder set": {true, nil, []string{errs.SystemFilesMissing}},
		"folder unplugged": {true, func(f fixture) string { return filepath.Join(f.bios, "gone") },
			[]string{errs.SystemFilesMissing}},
		"ready": {true, func(f fixture) string { return f.bios }, []string{}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			if tt.install {
				f.installEden(t)
			}
			if tt.dir != nil {
				f.setDir(t, tt.dir(f))
			}
			if got := codes(t, f); !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSystemFilesPerEmulatorFolderWins(t *testing.T) {
	f := newFixture(t)
	f.setDir(t, t.TempDir()) // global folder: empty
	if _, err := f.config.Set(config.EmulatorTarget("eden"), config.SystemFilesDir, f.bios); err != nil {
		t.Fatal(err)
	}
	found, err := New(f.store, f.config, systems.All()).SystemFiles(emulators.Eden{})
	if err != nil || len(found) != 2 {
		t.Errorf("got %v, %v; want keys and firmware from Eden's own folder", found, err)
	}
}
