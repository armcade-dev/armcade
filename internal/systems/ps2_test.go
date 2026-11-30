package systems

import (
	"testing"

	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

func TestPS2(t *testing.T) {
	tests := []struct {
		name     string
		data     []byte
		ok       bool
		identity string
	}{
		{"a game", systemstest.PS2Disc("SLUS_200.62"), true, "ps2:SLUS-20062"},
		{"a european game", systemstest.PS2Disc("SCES_503.30"), true, "ps2:SCES-50330"},
		{"an odd boot path", systemstest.ISO("PLAYSTATION", map[string]string{"SYSTEM.CNF": "BOOT2 = cdrom0:\\GAME.ELF;1"}),
			true, ""},
		{"a playstation 1 disc", systemstest.ISO("PLAYSTATION", map[string]string{"SYSTEM.CNF": "BOOT = cdrom:\\SCUS_944.26;1"}),
			false, ""},
		{"another console's iso", systemstest.ISO("WIN32", map[string]string{"SYSTEM.CNF": "BOOT2 = x"}), false, ""},
		{"no system.cnf", systemstest.ISO("PLAYSTATION", map[string]string{"README.TXT": "hi"}), false, ""},
	}
	for _, tt := range tests {
		f, err := Recognise([]System{PS2{}}, write(t, "game.iso", tt.data))
		if ok := err == nil; ok != tt.ok || f.Identity != tt.identity || (ok && f.System != PS2ID) {
			t.Errorf("%s: got %+v, %v; want ok %v, %q", tt.name, f, err, tt.ok, tt.identity)
		}
	}
}
