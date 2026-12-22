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

func TestPSPRecognisesADLCFolder(t *testing.T) {
	tests := []struct {
		name, folder string
		files        map[string]string
		ok           bool
		base, title  string
	}{
		{"as on the memory stick", "ULUS10418", systemstest.PSPDLCFiles("ULUS10418", "Kryptonite: Rock Band Song"),
			true, "psp:ULUS10418", "Kryptonite: Rock Band Song"},
		{"renamed: its PARAM.SFO names the game", "Rock Band DLC", systemstest.PSPDLCFiles("ULUS10418", "Song"),
			true, "psp:ULUS10418", "Song"},
		{"no DISC_ID: its name does", "ULJS00354", systemstest.PSPDLCFiles("", "Railgun DLC"),
			true, "psp:ULJS00354", "Railgun DLC"},
		{"copied from exFAT: another case", "ULUS10418", map[string]string{
			"param.pbp": string(systemstest.PSPDLC("ULUS10418", "Song"))}, true, "psp:ULUS10418", "Song"},
		{"nothing names its game", "DLC", systemstest.PSPDLCFiles("", "Song"), false, "", ""},
		{"a PSN game in the same folder", "NPUH10001", map[string]string{"EBOOT.PBP": "game",
			"PARAM.PBP": string(systemstest.PSPDLC("NPUH10001", "Song"))}, false, "", ""},
		{"a title of two lines, with its marks", "ULUS10418", systemstest.PSPDLCFiles("ULUS10418", "Rock Band™\nSong"),
			true, "psp:ULUS10418", "Rock Band Song"},
		{"no PBP", "ULUS10418", map[string]string{"PARAM.PBP": "not a pbp"}, false, "", ""},
		{"a PBP out of bounds", "ULUS10418", map[string]string{"PARAM.PBP": "\x00PBP\x00\x00\x01\x00" +
			"\x28\x00\x00\x00\xff\xff\x00\x00" + string(make([]byte, 24))}, false, "", ""},
	}
	for _, tt := range tests {
		dir := jbFolder(t, tt.folder, tt.files)
		f, err := Recognise([]System{PS3{}, PSP{}}, dir)
		if ok := err == nil; ok != tt.ok || f.Base != tt.base || f.Title != tt.title ||
			(ok && (f.Kind != KindDLC || f.System != PSPID || f.Path != dir || f.Identity != "")) {
			t.Errorf("%s: got %+v, %v; want ok %v, base %q", tt.name, f, err, tt.ok, tt.base)
		}
	}
}

func TestPSPNameKindOfADLCFolder(t *testing.T) {
	for path, base := range map[string]string{
		"/roms/psp/ULUS10418":     "psp:ULUS10418",
		"/roms/psp/ULUS10418_DLC": "psp:ULUS10418",
		"/roms/psp/Rock Band DLC": "",
	} {
		if kind, got := PSPNameKind(path); kind != KindDLC || got != base {
			t.Errorf("%s: got %s %q, want dlc %q", path, kind, got, base)
		}
	}
}
