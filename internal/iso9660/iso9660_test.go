package iso9660_test

import (
	"bytes"
	"errors"
	"io/fs"
	"testing"

	"github.com/armcade-dev/armcade/internal/iso9660"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

func TestReadFile(t *testing.T) {
	img := systemstest.ISO("PLAYSTATION", map[string]string{"SYSTEM.CNF": "BOOT2 = cdrom0:\\SLUS_200.62;1\r\n"})
	im, err := iso9660.Open(bytes.NewReader(img))
	if err != nil || im.SystemID != "PLAYSTATION" {
		t.Fatalf("got %+v, %v", im, err)
	}
	for _, name := range []string{"SYSTEM.CNF", "system.cnf", "/SYSTEM.CNF"} {
		if data, err := im.ReadFile(name, 4096); err != nil || !bytes.HasPrefix(data, []byte("BOOT2")) {
			t.Errorf("%s: got %q, %v", name, data, err)
		}
	}
	if _, err := im.ReadFile("NOPE.TXT", 4096); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing file: %v", err)
	}
	if _, err := im.ReadFile("SYSTEM.CNF", 4); !errors.Is(err, iso9660.ErrFormat) {
		t.Errorf("a file over the limit: %v", err)
	}
}

func TestOpenRejectsWhatIsNotAnISO(t *testing.T) {
	for name, data := range map[string][]byte{"empty": nil, "zeros": make([]byte, 40000),
		"a gamecube disc": systemstest.Disc("GALE01", false)} {
		if _, err := iso9660.Open(bytes.NewReader(data)); !errors.Is(err, iso9660.ErrFormat) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func FuzzReadFile(f *testing.F) {
	f.Add(systemstest.PS2Disc("SLUS_200.62"))
	f.Fuzz(func(t *testing.T, data []byte) {
		im, err := iso9660.Open(bytes.NewReader(data))
		if err != nil {
			return
		}
		if _, err := im.ReadFile("SYSTEM.CNF", 1<<16); err != nil && !errors.Is(err, iso9660.ErrFormat) &&
			!errors.Is(err, fs.ErrNotExist) {
			t.Errorf("an in-memory reader cannot fail: %v", err)
		}
	})
}
