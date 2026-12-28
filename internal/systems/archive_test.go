package systems

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/armcade-dev/armcade/internal/archive/archivetest"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

// zipSystems are the systems the archive tests recognise among: NDS takes its games archived, PS2 does not.
var zipSystems = []System{NDS{}, PS2{}}

// writeFile writes data to name in a new folder and returns its path.
func writeFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func ndsZip(entry string) []byte {
	return systemstest.Zip(map[string]string{entry: string(systemstest.NDSHeader("AMCP", "MARIOKARTDS", 0))})
}

func TestZipOfOneRomIsACandidateOfItsSystem(t *testing.T) {
	withDir := systemstest.Zip(map[string]string{
		"roms/":      "",
		"roms/X.nds": string(systemstest.NDSHeader("AMCP", "X", 0)),
	})
	for name, data := range map[string][]byte{
		"Mario Kart DS.zip": ndsZip("Mario Kart DS (Europe).nds"),
		"X.ZIP":             ndsZip("GAME.NDS"),
		"WithDir.zip":       withDir,
		"Mario Kart DS.7z":  archivetest.SevenZip(t, "lzma2.7z"),
	} {
		if got := Candidates(zipSystems, writeFile(t, name, data)); !slices.Equal(got, []ID{NDSID}) {
			t.Errorf("%s: candidates %v, want [nds]", name, got)
		}
	}
}

func TestZipThatIsNotOneGameIsNoCandidate(t *testing.T) {
	rom := string(systemstest.NDSHeader("AMCP", "X", 0))
	for name, data := range map[string][]byte{
		"two roms":       systemstest.Zip(map[string]string{"a.nds": rom, "b.nds": rom}),
		"rom and readme": systemstest.Zip(map[string]string{"a.nds": rom, "readme.txt": "hi"}),
		"ps2 iso":        systemstest.Zip(map[string]string{"a.iso": "disc"}),
		"empty":          systemstest.Zip(map[string]string{}),
		"not a zip":      []byte("not a zip"),
	} {
		got := Candidates(zipSystems, writeFile(t, "g.zip", data))
		if got == nil || len(got) != 0 {
			t.Errorf("%s: candidates %#v, want []", name, got)
		}
	}
}

func TestRecogniseAZippedRom(t *testing.T) {
	path := writeFile(t, "Mario Kart DS.zip", ndsZip("Mario Kart DS (Europe).nds"))
	f, err := Recognise(zipSystems, path)
	want := File{Path: path, System: NDSID, Kind: KindGame, Identity: "nds:AMCP"}
	if err != nil || !reflect.DeepEqual(f, want) {
		t.Errorf("got %+v, %v; want %+v", f, err, want)
	}

	bad := systemstest.NDSHeader("AMCP", "X", 0)
	bad[0x15E] ^= 0xFF
	path = writeFile(t, "Bad.zip", systemstest.Zip(map[string]string{"Bad.nds": string(bad)}))
	if _, err := Recognise(zipSystems, path); errs.CodeOf(err) != errs.CodeGameUnknown {
		t.Errorf("bad CRC: got %v, want game_unknown", err)
	}
}

func TestRecogniseARomInASevenZip(t *testing.T) {
	path := writeFile(t, "Mario Kart DS.7z", archivetest.SevenZip(t, "lzma2.7z"))
	f, err := Recognise(zipSystems, path)
	want := File{Path: path, System: NDSID, Kind: KindGame, Identity: "nds:AMCP"}
	if err != nil || !reflect.DeepEqual(f, want) {
		t.Errorf("got %+v, %v; want %+v", f, err, want)
	}
}

// Its directory can be read, so it is listed; its game cannot, which is no verdict on what it is.
func TestASevenZipOfAnotherCodecIsACandidateThatCannotBeRead(t *testing.T) {
	for _, name := range []string{"ppmd.7z", "bzip2.7z", "deflate.7z", "encrypted.7z"} {
		path := writeFile(t, name, archivetest.SevenZip(t, name))
		if got := Candidates(zipSystems, path); !slices.Equal(got, []ID{NDSID}) {
			t.Errorf("%s: candidates %v, want [nds]", name, got)
		}
		if _, err := Recognise(zipSystems, path); errs.CodeOf(err) != errs.CodeIOFailed {
			t.Errorf("%s: got %v, want io_failed", name, err)
		}
	}
}
