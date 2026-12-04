package systems

import (
	"bytes"
	"encoding/binary"
	"reflect"
	"testing"

	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

func matchNDS(t *testing.T, rom []byte, path string) (File, bool) {
	t.Helper()
	f, ok, err := NDS{}.Match(bytes.NewReader(rom), int64(len(rom)), path)
	if err != nil {
		t.Fatalf("Match(%s) error: %v", path, err)
	}
	return f, ok
}

func TestNDSRecognisesARomByItsHeader(t *testing.T) {
	rom := systemstest.NDSHeader("AMCP", "MARIOKARTDS", 0)
	for _, path := range []string{"/g/Mario Kart DS.nds", "/g/X.NDS"} {
		f, ok := matchNDS(t, rom, path)
		want := File{Path: path, System: NDSID, Kind: KindGame, Identity: "nds:AMCP"}
		if !ok || !reflect.DeepEqual(f, want) {
			t.Errorf("%s: got %+v, %v; want %+v", path, f, ok, want)
		}
	}
}

func TestNDSRejects(t *testing.T) {
	badHeaderCRC := systemstest.NDSHeader("AMCP", "X", 0)
	badHeaderCRC[0x15E] ^= 0xFF
	badLogoCRC := systemstest.NDSHeader("AMCP", "X", 0)
	binary.LittleEndian.PutUint16(badLogoCRC[0x15C:], 0x1234)
	for name, rom := range map[string][]byte{
		"truncated":        systemstest.NDSHeader("AMCP", "X", 0)[:0x100],
		"wrong header CRC": badHeaderCRC,
		"wrong logo CRC":   badLogoCRC,
		"DSi only":         systemstest.NDSHeader("AMCP", "X", 3),
	} {
		if _, ok := matchNDS(t, rom, "/g/x.nds"); ok {
			t.Errorf("%s: recognised, want not a match", name)
		}
	}
}

func TestNDSAcceptsDSiEnhanced(t *testing.T) {
	if _, ok := matchNDS(t, systemstest.NDSHeader("AMCP", "X", 2), "/g/x.nds"); !ok {
		t.Error("unit code 2 (DSi enhanced) not recognised")
	}
}

func TestNDSGameCodeOutsideTheAlphabetHasNoIdentity(t *testing.T) {
	f, ok := matchNDS(t, systemstest.NDSHeader("\x00\x00\x00\x00", "X", 0), "/g/x.nds")
	if !ok || f.Identity != "" {
		t.Errorf("got %+v, %v; want a match without identity", f, ok)
	}
}
