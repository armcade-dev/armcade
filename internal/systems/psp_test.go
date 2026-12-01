package systems

import (
	"testing"

	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

func TestPSP(t *testing.T) {
	tactics := systemstest.PSPDisc("ULES00307")
	tests := []struct {
		name, file string
		data       []byte
		ok         bool
		identity   string
	}{
		{"an iso", "game.iso", systemstest.PSPDisc("ULUS10041"), true, "psp:ULUS10041"},
		{"a cso", "game.cso", systemstest.CSO(tactics), true, "psp:ULES00307"},
		{"a chd", "game.chd", systemstest.CHD(tactics, ""), true, "psp:ULES00307"},
		{"an odd disc id", "game.iso", systemstest.ISO("PSP GAME", map[string]string{
			"PSP_GAME/PARAM.SFO": string(systemstest.ParamSFO(map[string]string{"DISC_ID": "HOMEBREW"})),
		}), true, ""},
		{"no param.sfo", "game.iso", systemstest.ISO("PSP GAME", map[string]string{"UMD_DATA.BIN": "x"}), false, ""},
		{"a ps2 disc", "game.iso", systemstest.PS2Disc("SLUS_200.62"), false, ""},
		{"a cso that is not one", "game.cso", []byte("not a cso"), false, ""},
	}
	for _, tt := range tests {
		f, err := Recognise([]System{PSP{}}, write(t, tt.file, tt.data))
		if ok := err == nil; ok != tt.ok || f.Identity != tt.identity || (ok && f.System != PSPID) {
			t.Errorf("%s: got %+v, %v; want ok %v, %q", tt.name, f, err, tt.ok, tt.identity)
		}
	}
}

func TestParamSFOReadsTextAndSkipsTheRest(t *testing.T) {
	sfo := systemstest.ParamSFO(map[string]string{"DISC_ID": "ULUS10041", "TITLE": "Tactics"})
	if got := paramSFO(sfo); got["DISC_ID"] != "ULUS10041" || got["TITLE"] != "Tactics" {
		t.Errorf("got %v", got)
	}
	for _, bad := range [][]byte{nil, []byte("\x00PSF"), sfo[:30]} {
		if got := paramSFO(bad); got["DISC_ID"] != "" {
			t.Errorf("%q read %v", bad, got)
		}
	}
}
