package systems

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

func TestPS3RecognisesAnISOByItsParamSFO(t *testing.T) {
	disc := systemstest.PS3Disc("BCES00611", "LittleBigPlanet™\nGame of the Year")
	f, ok, err := PS3{}.Match(bytes.NewReader(disc), int64(len(disc)), "/roms/lbp.iso")
	want := File{Path: "/roms/lbp.iso", System: PS3ID, Kind: KindGame, Identity: "ps3:BCES00611",
		Title: "LittleBigPlanet Game of the Year"}
	if err != nil || !ok || !reflect.DeepEqual(f, want) {
		t.Errorf("got %+v, %v, %v; want %+v", f, ok, err, want)
	}
}

func TestPS3SkipsADiscThatIsNoGame(t *testing.T) {
	for name, disc := range map[string][]byte{
		"a movie":         systemstest.ISO("", map[string]string{"PS3_DISC.SFB": ".SFB"}),
		"another console": systemstest.ISO("", map[string]string{"PS3_GAME/PARAM.SFO": "x", "PS3_DISC.SFB": "PSP"}),
	} {
		if f, ok, err := (PS3{}).Match(bytes.NewReader(disc), int64(len(disc)), "x.iso"); ok || err != nil {
			t.Errorf("%s: got %+v, %v, %v", name, f, ok, err)
		}
	}
}

// jbFolder writes files (path → content) as a JB folder named name under a new folder, and returns it.
func jbFolder(t *testing.T, name string, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	for rel, data := range files {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestPS3RecognisesAJBFolder(t *testing.T) {
	dir := jbFolder(t, "Blur", systemstest.PS3Files("BLUS30187", "Blur®"))
	f, err := Recognise([]System{PS2{}, PS3{}}, dir)
	if err != nil || f.Identity != "ps3:BLUS30187" || f.Title != "Blur" || f.Path != dir || f.System != PS3ID {
		t.Errorf("got %+v, %v", f, err)
	}
	other := jbFolder(t, "LittleBigPlanet", map[string]string{ // copied from exFAT: another case
		"ps3_game/param.sfo": string(systemstest.ParamSFO(map[string]string{"TITLE_ID": "BCES00611", "CATEGORY": "DG"})),
	})
	if f, err := Recognise([]System{PS3{}}, other); err != nil || f.Identity != "ps3:BCES00611" {
		t.Errorf("marker in another case: got %+v, %v", f, err)
	}
}

func TestPS3RefusesAFolderThatIsNotADiscGame(t *testing.T) {
	dir := jbFolder(t, "BLUS30187", map[string]string{ // a patch dumped from the console's drive
		"PS3_GAME/PARAM.SFO": string(systemstest.ParamSFO(map[string]string{"TITLE_ID": "BLUS30187", "CATEGORY": "GD"})),
	})
	if _, err := Recognise([]System{PS3{}}, dir); errs.CodeOf(err) != errs.CodeGameUnknown {
		t.Errorf("got %v, want game_unknown", err)
	}
}

func TestPS3DiscKeyMissing(t *testing.T) {
	// A Redump ISO's first sector lists its plain regions: two or more leave encrypted ones between them.
	encrypted := systemstest.PS3Disc("BLUS30187", "Blur")
	copy(encrypted, []byte{0, 0, 0, 2})
	watermarked := slices.Clone(encrypted)
	copy(watermarked[0xF70:], "Encrypted 3K BLD")
	for name, tt := range map[string]struct {
		data    []byte
		sibling string
		want    bool
	}{
		"encrypted, no key":       {encrypted, "", true},
		"encrypted, a .dkey":      {encrypted, "Blur.dkey", false},
		"encrypted, a .key":       {encrypted, "Blur.key", false},
		"a 3k3y watermark":        {watermarked, "", false},
		"plain (no region table)": {systemstest.PS3Disc("BLUS30187", "Blur"), "", false},
	} {
		dir := t.TempDir()
		iso := filepath.Join(dir, "Blur.iso")
		if err := os.WriteFile(iso, tt.data, 0o600); err != nil {
			t.Fatal(err)
		}
		if tt.sibling != "" {
			if err := os.WriteFile(filepath.Join(dir, tt.sibling), []byte("key"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if got := DiscKeyMissing(iso); got != tt.want {
			t.Errorf("%s: got %v, want %v", name, got, tt.want)
		}
	}
	if DiscKeyMissing(t.TempDir()) {
		t.Error("a folder game has no disc key to miss")
	}
}
