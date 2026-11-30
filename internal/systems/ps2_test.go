package systems

import (
	"testing"

	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

func TestPS2(t *testing.T) {
	gt4 := systemstest.PS2Disc("SCES_515.78")
	tests := []struct {
		name, file string
		data       []byte
		ok         bool
		identity   string
	}{
		{"a game", "game.iso", systemstest.PS2Disc("SLUS_200.62"), true, "ps2:SLUS-20062"},
		{"a dvd chd", "game.chd", systemstest.CHD(gt4, ""), true, "ps2:SCES-51578"},
		{"a cd chd", "game.chd", systemstest.CHD(gt4, "MODE2_RAW"), true, "ps2:SCES-51578"},
		{"an odd boot path", "game.iso",
			systemstest.ISO("PLAYSTATION", map[string]string{"SYSTEM.CNF": "BOOT2 = cdrom0:\\GAME.ELF;1"}), true, ""},
		{"a playstation 1 disc", "game.iso",
			systemstest.ISO("PLAYSTATION", map[string]string{"SYSTEM.CNF": "BOOT = cdrom:\\SCUS_944.26;1"}), false, ""},
		{"another console's iso", "game.iso", systemstest.ISO("WIN32", map[string]string{"SYSTEM.CNF": "BOOT2 = x"}),
			false, ""},
		{"no system.cnf", "game.iso", systemstest.ISO("PLAYSTATION", map[string]string{"README.TXT": "hi"}), false, ""},
		{"a chd that is not one", "game.chd", []byte("not a chd"), false, ""},
	}
	for _, tt := range tests {
		f, err := Recognise([]System{PS2{}}, write(t, tt.file, tt.data))
		if ok := err == nil; ok != tt.ok || f.Identity != tt.identity || (ok && f.System != PS2ID) {
			t.Errorf("%s: got %+v, %v; want ok %v, %q", tt.name, f, err, tt.ok, tt.identity)
		}
	}
}
