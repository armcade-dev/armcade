package chd_test

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/armcade-dev/armcade/internal/chd"
	"github.com/armcade-dev/armcade/internal/iso9660"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

func write(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "disc.chd")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadsTheSectorsOfADVDAndOfACD(t *testing.T) {
	iso := systemstest.PS2Disc("SLUS_200.62")
	for _, track := range []string{"", "MODE1", "MODE1_RAW", "MODE2_RAW", "MODE2_FORM1"} {
		d, err := chd.Open(write(t, systemstest.CHD(iso, track)))
		if err != nil {
			t.Fatalf("%q: %v", track, err)
		}
		got := make([]byte, len(iso))
		if n, err := d.ReadAt(got, 0); err != nil || n != len(iso) || !bytes.Equal(got, iso) {
			t.Errorf("%q: read %d bytes, %v; equal %v", track, n, err, bytes.Equal(got, iso))
		}
		im, err := iso9660.Open(d)
		if err != nil {
			t.Fatalf("%q: %v", track, err)
		}
		if cnf, err := fs.ReadFile(im, "SYSTEM.CNF"); err != nil || !bytes.HasPrefix(cnf, []byte("BOOT2")) {
			t.Errorf("%q: SYSTEM.CNF %q, %v", track, cnf, err)
		}
		d.Close()
	}
}

func TestOpenRejectsWhatIsNotACHDDisc(t *testing.T) {
	for name, data := range map[string][]byte{"not a chd": []byte("hello"), "an iso": systemstest.PS2Disc("SLUS_200.62")} {
		if _, err := chd.Open(write(t, data)); !errors.Is(err, chd.ErrFormat) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := chd.Open(filepath.Join(t.TempDir(), "missing.chd")); err == nil || errors.Is(err, chd.ErrFormat) {
		t.Errorf("a missing file: %v", err)
	}
}

func TestAGDROMIsToldFromACD(t *testing.T) {
	image := systemstest.PS2Disc("SLUS_200.62")
	for name, tt := range map[string]struct {
		data []byte
		want bool
	}{
		"a gd-rom":  {systemstest.GDROM(image), true},
		"a cd":      {systemstest.CHD(image, "MODE1_RAW"), false},
		"a dvd":     {systemstest.CHD(image, ""), false},
		"not a chd": {[]byte("hello"), false},
	} {
		if got, err := chd.IsGDROM(write(t, tt.data)); err != nil || got != tt.want {
			t.Errorf("%s: got %v, %v; want %v", name, got, err, tt.want)
		}
	}
	if _, err := chd.Open(write(t, systemstest.GDROM(image))); !errors.Is(err, chd.ErrFormat) {
		t.Errorf("Open on a gd-rom: %v, want ErrFormat", err)
	}
	if _, err := chd.IsGDROM(filepath.Join(t.TempDir(), "missing.chd")); err == nil {
		t.Error("a missing file: no error")
	}
}

func TestReadingPastTheEnd(t *testing.T) {
	d, err := chd.Open(write(t, systemstest.CHD(systemstest.PS2Disc("SLUS_200.62"), "")))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.ReadAt(make([]byte, 2048), 1<<30); err == nil {
		t.Error("read past the end")
	}
}
