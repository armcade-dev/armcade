package cue_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/armcade-dev/armcade/internal/cue"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

func write(t *testing.T, dir, name, data string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadsTheFirstTracksData(t *testing.T) {
	iso := systemstest.PSXDisc("SCUS_944.26")
	for name, tt := range map[string]struct {
		bin  []byte
		mode string
	}{
		"raw mode 2": {systemstest.RawBin(iso), "MODE2/2352"},
		"cooked":     {iso, "MODE1/2048"},
	} {
		dir := t.TempDir()
		write(t, dir, "Crash Bandicoot (USA).bin", string(tt.bin))
		sheet := write(t, dir, "Crash Bandicoot (USA).cue", "FILE \"Crash Bandicoot (USA).bin\" BINARY\r\n"+
			"  TRACK 01 "+tt.mode+"\r\n    INDEX 01 00:00:00\r\n  TRACK 02 AUDIO\r\n    INDEX 00 01:00:00\r\n")
		d, err := cue.Open(sheet)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got := make([]byte, 3000) // across sectors
		if _, err := d.ReadAt(got, 16*2048-100); err != nil || !bytes.Equal(got, iso[16*2048-100:16*2048+2900]) {
			t.Errorf("%s: read %v", name, err)
		}
		d.Close()
	}
}

func TestRefusesWhatIsNotADataDisc(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.bin", "x")
	for name, sheet := range map[string]string{
		"an audio cd": "FILE \"a.bin\" BINARY\n  TRACK 01 AUDIO\n    INDEX 01 00:00:00\n",
		"not a sheet": "hello",
		"no index":    "FILE \"a.bin\" BINARY\n  TRACK 01 MODE2/2352\n",
	} {
		if _, err := cue.Open(write(t, dir, "a.cue", sheet)); !errors.Is(err, cue.ErrFormat) {
			t.Errorf("%s: got %v, want ErrFormat", name, err)
		}
	}
	missing := write(t, dir, "b.cue", "FILE \"gone.bin\" BINARY\n  TRACK 01 MODE2/2352\n    INDEX 01 00:00:00\n")
	if _, err := cue.Open(missing); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a missing .bin: %v", err)
	}
	escape := write(t, dir, "c.cue", "FILE \"../a.bin\" BINARY\n  TRACK 01 MODE2/2352\n    INDEX 01 00:00:00\n")
	if d, err := cue.Open(escape); err != nil {
		t.Errorf("a path out of the folder reads the folder's own file: %v", err)
	} else {
		d.Close()
	}
}
