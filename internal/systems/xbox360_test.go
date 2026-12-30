package systems

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

func TestXbox360(t *testing.T) {
	halo3 := systemstest.Xbox360Disc(0x4D5307E6)
	tests := []struct {
		name, file string
		data       []byte
		ok         bool
		identity   string
	}{
		{"an xiso", "Halo 3 (USA).iso", halo3, true, "xbox360:4D5307E6"},
		{"an executable that is no xex", "game.iso", systemstest.XISO("default.xex", []byte("MZ")), true, ""},
		{"homebrew without a title id", "game.iso", systemstest.Xbox360Disc(0), true, ""},
		{"an execution info past the end", "game.iso", systemstest.XISO("default.xex", xexWithInfoAt(1<<20)), true,
			""},
		{"a zarchive", "halo3.zar", systemstest.Xbox360ZAR(0x4D5307E6), true, "xbox360:4D5307E6"},
		{"a zarchive whose data is damaged", "halo3.zar", damaged(systemstest.Xbox360ZAR(0x4D5307E6)), true, ""},
		{"a zarchive of an empty executable", "halo3.zar", systemstest.ZAR("$SystemUpdate/", "DEFAULT.XEX", "media/"), true, ""},
		{"a zarchive of a wii u game", "game.zar", systemstest.ZAR("code/", "content/", "meta/"), false, ""},
		{"a zarchive whose start is cut", "game.zar", systemstest.ZAR("default.xex")[20:], false, ""},
		{"a zarchive whose end is cut", "game.zar", cutEnd(systemstest.ZAR("default.xex"), 20), false, ""},
		{"an executable in a folder only", "game.zar", systemstest.ZAR("media/default.xex", "media/x.xex"), false,
			""},
		{"an xbox disc", "game.iso", systemstest.XboxDisc(0x4D530004, "Halo"), false, ""},
		{"a playstation 2 disc", "game.iso", systemstest.PS2Disc("SLUS_200.62"), false, ""},
		{"an empty file", "game.iso", nil, false, ""},
		{"an empty zarchive", "game.zar", nil, false, ""},
	}
	for _, tt := range tests {
		f, err := Recognise([]System{Xbox360{}}, write(t, tt.file, tt.data))
		if ok := err == nil; ok != tt.ok || f.Identity != tt.identity || (ok && (f.System != Xbox360ID || f.Title != "")) {
			t.Errorf("%s: got %+v, %v; want ok %v, %q", tt.name, f, err, tt.ok, tt.identity)
		}
	}
}

// A folder is a game by its default.xex, named in any case and whatever the folder's own name: its marker is the file
// as named on disk, the one an emulator opens.
func TestXbox360Folder(t *testing.T) {
	for _, tt := range []struct{ folder, xex string }{
		{"Halo 3", "default.xex"}, {"Halo 3", "DEFAULT.XEX"}, {"Halo 3.zar", "Default.xex"}, {"Halo 3.iso", "default.xex"},
	} {
		dir := filepath.Join(t.TempDir(), tt.folder)
		if err := os.MkdirAll(filepath.Join(dir, "media"), 0o755); err != nil {
			t.Fatal(err)
		}
		xex := filepath.Join(dir, tt.xex)
		if err := os.WriteFile(xex, systemstest.XEX(0x4D5307E6), 0o644); err != nil {
			t.Fatal(err)
		}
		f, err := Recognise([]System{Xbox360{}}, dir)
		if err != nil || f.Path != dir || f.Marker != xex || f.System != Xbox360ID || f.Identity != "xbox360:4D5307E6" {
			t.Errorf("%s/%s: got %+v, %v", tt.folder, tt.xex, f, err)
		}
	}
}

// TestXbox360AmongTheOtherDiscs checks an Xbox 360 disc is no other console's, tried first as they are.
func TestXbox360AmongTheOtherDiscs(t *testing.T) {
	f, err := Recognise(All(), write(t, "halo3.iso", systemstest.Xbox360Disc(0x4D5307E6)))
	if err != nil || f.System != Xbox360ID {
		t.Errorf("got %+v, %v", f, err)
	}
}

// damaged returns data with its first bytes gone.
func damaged(data []byte) []byte {
	clear(data[:4])
	return data
}

// cutEnd returns data without its last n bytes.
func cutEnd(data []byte, n int) []byte { return data[:len(data)-n] }

// xexWithInfoAt returns an XEX whose execution info header says it is at offset.
func xexWithInfoAt(offset uint32) []byte {
	xex := systemstest.XEX(0x4D5307E6)
	binary.BigEndian.PutUint32(xex[0x24:], offset)
	return xex
}
