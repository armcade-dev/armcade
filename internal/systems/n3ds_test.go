package systems

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

const mk7 = 0x0004000000030800

func matchN3DS(data []byte, name string) (File, bool, error) {
	return N3DS{}.Match(bytes.NewReader(data), int64(len(data)), name)
}

func TestN3DSRecognisesCartridgeDumps(t *testing.T) {
	for _, name := range []string{"Mario Kart 7.3ds", "game.CCI"} {
		f, ok, err := matchN3DS(systemstest.NCSD(mk7, true), name)
		if err != nil || !ok || f.Identity != "n3ds:0004000000030800" || f.System != N3DSID || f.Kind != KindGame {
			t.Errorf("%s: got %+v, %v, %v", name, f, ok, err)
		}
	}
}

func TestN3DSRecognisesExecutables(t *testing.T) {
	for _, name := range []string{"a.cxi", "a.app"} {
		f, ok, err := matchN3DS(systemstest.NCCH(mk7, true), name)
		if err != nil || !ok || f.Identity != "n3ds:0004000000030800" || f.System != N3DSID {
			t.Errorf("%s: got %+v, %v, %v", name, f, ok, err)
		}
	}
}

func TestN3DSRecognisesHomebrewAndCompressed(t *testing.T) {
	homebrew := append([]byte("3DSX"), make([]byte, 64)...)
	for _, tc := range []struct {
		name, want string
		data       []byte
	}{
		{"a.3dsx", "", homebrew},
		{"a.zcci", "n3ds:0004000000030700", systemstest.Z3DS("NCSD", 0x0004000000030700)},
		{"a.zcci", "", systemstest.Z3DS("NCSD", 0)},
		{"a.zcxi", "n3ds:0004000000030700", systemstest.Z3DS("NCCH", 0x0004000000030700)},
		{"a.z3dsx", "", append([]byte("Z3DS3DSX"), make([]byte, 0x40)...)},
	} {
		f, ok, err := matchN3DS(tc.data, tc.name)
		if err != nil || !ok || f.Identity != tc.want || f.System != N3DSID {
			t.Errorf("%s: got %+v, %v, %v; want identity %q", tc.name, f, ok, err, tc.want)
		}
	}
}

func TestN3DSMalformedMetadataKeepsTheMatch(t *testing.T) {
	z := systemstest.Z3DS("NCSD", 0)
	binary.LittleEndian.PutUint32(z[0xC:], 1<<30) // a metadata_size past the file
	f, ok, err := matchN3DS(z, "a.zcci")
	if err != nil || !ok || f.Identity != "" {
		t.Errorf("got %+v, %v, %v", f, ok, err)
	}
	z = systemstest.Z3DS("NCSD", mk7)
	z[0x20+1+1] = 200 // titleinfo name length past the metadata
	if _, ok, err := matchN3DS(z, "a.zcci"); err != nil || !ok {
		t.Errorf("got %v, %v", ok, err)
	}
}

func TestN3DSRejects(t *testing.T) {
	beyond := systemstest.NCSD(mk7, true)
	binary.LittleEndian.PutUint32(beyond[0x120:], 100)
	empty := systemstest.NCSD(mk7, true)
	binary.LittleEndian.PutUint32(empty[0x124:], 0)
	for name, tc := range map[string]struct {
		file string
		data []byte
	}{
		"app of random bytes":    {"a.app", bytes.Repeat([]byte{0xA5, 0x17}, 0x200)},
		"short 3ds":              {"a.3ds", make([]byte, 0x100)},
		"ncch in a 3ds":          {"a.3ds", systemstest.NCCH(mk7, true)},
		"partition past the end": {"a.3ds", beyond},
		"partition of size 0":    {"a.cci", empty},
		"compressed cia":         {"a.zcci", systemstest.Z3DS("CIA\x00", mk7)},
	} {
		if f, ok, err := matchN3DS(tc.data, tc.file); ok || err != nil {
			t.Errorf("%s: got %+v, %v, %v", name, f, ok, err)
		}
	}
}

func TestN3DSEncrypted(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		name string
		data []byte
		want bool
	}{
		{"enc.3ds", systemstest.NCSD(mk7, false), true},
		{"enc.cxi", systemstest.NCCH(mk7, false), true},
		{"dec.3ds", systemstest.NCSD(mk7, true), false},
		{"dec.cxi", systemstest.NCCH(mk7, true), false},
		{"a.3dsx", []byte("3DSX\x00\x00\x00\x00"), false},
		{"a.zcci", systemstest.Z3DS("NCSD", mk7), false},
	} {
		path := filepath.Join(dir, tc.name)
		if err := os.WriteFile(path, tc.data, 0o600); err != nil {
			t.Fatal(err)
		}
		if got := N3DSEncrypted(path); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
	if N3DSEncrypted(filepath.Join(dir, "missing.3ds")) {
		t.Error("a missing file reported encrypted")
	}
}
