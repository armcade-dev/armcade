package check

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/armcade-dev/armcade/internal/choices"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/platform"
)

const prodKeys = "header_key = 00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff\n"

type fixture struct {
	store    emulators.Store
	userData string
	bios     string // a folder with Switch keys and firmware
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	root := t.TempDir()
	dirs := paths.Dirs{Config: filepath.Join(root, "config"), Data: filepath.Join(root, "data", "armcade"),
		UserData: filepath.Join(root, "data")}
	bios := filepath.Join(root, "BIOS")
	write(t, filepath.Join(bios, "prod.keys"), prodKeys)
	for i := range 30 {
		write(t, filepath.Join(bios, "firmware", fmt.Sprintf("%02d.nca", i)), "x")
	}
	return fixture{
		store:    emulators.Store{Dirs: dirs, Arch: platform.Current()},
		userData: dirs.UserData,
		bios:     bios,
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

// eden is the Eden build the fixtures install.
var eden = emulators.Build{ID: "eden", Name: "Eden", Emulator: emulators.Eden{}}

func (f fixture) installEden(t *testing.T) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.InstallFile(eden, self, "v1"); err != nil {
		t.Fatal(err)
	}
}

// installFiles installs the keys and firmware in f.bios into Eden's folders.
func (f fixture) installFiles(t *testing.T) {
	t.Helper()
	for key, path := range map[string]string{"prod_keys": filepath.Join(f.bios, "prod.keys"),
		"firmware": filepath.Join(f.bios, "firmware")} {
		if err := (emulators.Eden{}).InstallSystemFile(emulators.Home{Data: f.userData}, key, path); err != nil {
			t.Fatal(err)
		}
	}
}

func codes(t *testing.T, f fixture) []string {
	t.Helper()
	problems, err := New(f.store, emulators.Home{Data: f.userData}).Emulator(eden)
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
		install, files bool
		want           []string
	}{
		"nothing done":           {false, false, []string{errs.EmulatorMissing, errs.SystemFilesMissing}},
		"installed, no files":    {true, false, []string{errs.SystemFilesMissing}},
		"files, not installed":   {false, true, []string{errs.EmulatorMissing}},
		"installed, files there": {true, true, []string{}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			if tt.install {
				f.installEden(t)
			}
			if tt.files {
				f.installFiles(t)
			}
			if got := codes(t, f); !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPickWithAVersionNotInstalled(t *testing.T) {
	f := newFixture(t)
	f.installEden(t) // v1
	f.installFiles(t)
	c := New(f.store, emulators.Home{Data: f.userData})
	for version, want := range map[string][]string{"": {}, "v1": {}, "v9": {errs.EmulatorMissing}} {
		problems, err := c.Pick(choices.Pick{Build: eden, Version: version})
		var got []string
		for _, p := range problems {
			got = append(got, p.Code)
		}
		if err != nil || len(got) != len(want) || (len(want) == 1 && problems[0].Params["version"] != version) {
			t.Errorf("%q: got %v, %v; want %v", version, problems, err, want)
		}
	}
}
