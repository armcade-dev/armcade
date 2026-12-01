package systems

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

func TestPSX(t *testing.T) {
	crash := systemstest.PSXDisc("SCUS_944.26")
	tests := []struct {
		name, file string
		data       []byte
		ok         bool
		identity   string
	}{
		{"an iso", "game.iso", crash, true, "psx:SCUS-94426"},
		{"a cd chd", "game.chd", systemstest.CHD(crash, "MODE2_RAW"), true, "psx:SCUS-94426"},
		{"a boot path without a backslash", "game.iso", systemstest.ISO("PLAYSTATION", map[string]string{
			"SYSTEM.CNF": "BOOT = cdrom:SLUS_000.67;1\r\nTCB = 4\r\n"}), true, "psx:SLUS-00067"},
		{"an early game", "game.iso", systemstest.ISO("PLAYSTATION", map[string]string{"PSX.EXE": "x"}), true, ""},
		{"a ps2 disc", "game.iso", systemstest.PS2Disc("SLUS_200.62"), false, ""},
		{"no executable", "game.iso", systemstest.ISO("PLAYSTATION", map[string]string{"README.TXT": "x"}), false, ""},
	}
	for _, tt := range tests {
		f, err := Recognise([]System{PSX{}}, write(t, tt.file, tt.data))
		if ok := err == nil; ok != tt.ok || f.Identity != tt.identity || (ok && f.System != PSXID) {
			t.Errorf("%s: got %+v, %v; want ok %v, %q", tt.name, f, err, tt.ok, tt.identity)
		}
	}
}

func TestPSXReadsABinCueByItsSheet(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Crash.bin"), systemstest.RawBin(systemstest.PSXDisc("SCES_003.44")),
		0o600); err != nil {
		t.Fatal(err)
	}
	sheet := filepath.Join(dir, "Crash.cue")
	if err := os.WriteFile(sheet, []byte("FILE \"Crash.bin\" BINARY\n  TRACK 01 MODE2/2352\n    INDEX 01 00:00:00\n"),
		0o600); err != nil {
		t.Fatal(err)
	}
	if f, err := Recognise([]System{PSX{}}, sheet); err != nil || f.Identity != "psx:SCES-00344" {
		t.Errorf("got %+v, %v", f, err)
	}
	if _, err := Recognise([]System{PSX{}}, filepath.Join(dir, "Crash.bin")); err == nil {
		t.Error("the .bin is recognised on its own: it would be listed next to its .cue")
	}
}
