package systems

import (
	"bytes"
	"testing"

	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

// TestEachSystemMatchesOnlyItsOwnFiles runs every system against every other's files: as systems share extensions
// (.iso will be GameCube, Wii, PS2, PSP and Xbox), the first match wins, so each must check content strictly.
func TestEachSystemMatchesOnlyItsOwnFiles(t *testing.T) {
	samples := map[ID][]struct {
		name string
		data []byte
	}{
		SwitchID: {{"game.nsp", systemstest.SwitchGame("0100152000022000")}, {"game.xci", systemstest.XCI()}},
		GameCubeID: {{"melee.iso", systemstest.Disc("GALE01", false)},
			{"melee.gcz", systemstest.GCZ(systemstest.Disc("GALE01", false), false)}},
		WiiID: {{"galaxy.iso", systemstest.Disc("RMGE01", true)},
			{"galaxy.wbfs", systemstest.WBFS(systemstest.Disc("RMGE01", true))}},
		PS2ID: {{"gt4.iso", systemstest.PS2Disc("SCES_515.78")}},
	}
	for _, s := range []System{Switch{}, GameCube{}, Wii{}, PS2{}} {
		for owner, files := range samples {
			for _, f := range files {
				_, ok, err := s.Match(bytes.NewReader(f.data), int64(len(f.data)), f.name)
				if err != nil || ok != (owner == s.ID()) {
					t.Errorf("%s on %s's %s: match %v, %v", s.ID(), owner, f.name, ok, err)
				}
			}
		}
	}
}
