package systems

import (
	"testing"

	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

func TestGameCubeAndWiiTellTheirDiscsApart(t *testing.T) {
	both := []System{GameCube{}, Wii{}}
	tests := []struct {
		file     string
		data     []byte
		system   ID
		identity string
	}{
		{"Melee.iso", systemstest.Disc("GALE01", false), GameCubeID, "gc:GALE01"},
		{"Galaxy.rvz", systemstest.RVZ("RVZ\x01", systemstest.Disc("RMGE01", true)), WiiID, "wii:RMGE01"},
		{"Homebrew.iso", systemstest.Disc("ga le!", false), GameCubeID, ""},
	}
	for _, tt := range tests {
		f, err := Recognise(both, write(t, tt.file, tt.data))
		if err != nil || f.System != tt.system || f.Identity != tt.identity || f.Kind != KindGame {
			t.Errorf("%s: got %+v, %v; want %s %q", tt.file, f, err, tt.system, tt.identity)
		}
	}
}
