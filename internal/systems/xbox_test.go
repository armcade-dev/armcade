package systems

import (
	"encoding/binary"
	"errors"
	"os"
	"testing"

	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

func TestXbox(t *testing.T) {
	halo := systemstest.XboxDisc(0x4D530004, "Halo")
	tests := []struct {
		name, file string
		data       []byte
		ok         bool
		identity   string
		title      string
	}{
		{"an xiso", "halo.iso", halo, true, "xbox:4D530004", "Halo"},
		{"a dvd chd", "halo.chd", systemstest.CHD(halo, ""), true, "xbox:4D530004", "Halo"},
		{"a name in another script", "game.iso", systemstest.XboxDisc(0x53450001, "パンツァードラグーン"), true,
			"xbox:53450001", "パンツァードラグーン"},
		{"an executable that is no xbe", "game.iso", systemstest.XISO("default.xbe", []byte("MZ")), true, "", ""},
		{"homebrew without a title id", "game.iso", systemstest.XboxDisc(0, "XBMC"), true, "", "XBMC"},
		{"homebrew with every bit of it set", "game.iso", systemstest.XboxDisc(0xFFFFFFFF, "Dash"), true, "", "Dash"},
		{"a certificate before the executable", "game.iso", systemstest.XISO("default.xbe", xbeWithCertAt(0xFFFF0000)),
			true, "", ""},
		{"a certificate past its end", "game.iso", systemstest.XISO("default.xbe", xbeWithCertAt(0x10000+1<<20)), true,
			"", ""},
		{"an xbox 360 disc", "game.iso", systemstest.XISO("default.xex", systemstest.XBE(1, "x")), false, "", ""},
		{"a playstation 2 disc", "game.iso", systemstest.PS2Disc("SLUS_200.62"), false, "", ""},
		{"a chd of another console", "game.chd", systemstest.CHD(systemstest.PS2Disc("SLUS_200.62"), ""), false, "", ""},
		{"a chd that is not one", "game.chd", []byte("not a chd"), false, "", ""},
		{"an empty file", "game.iso", nil, false, "", ""},
	}
	for _, tt := range tests {
		f, err := Recognise([]System{Xbox{}}, write(t, tt.file, tt.data))
		if ok := err == nil; ok != tt.ok || f.Identity != tt.identity || f.Title != tt.title ||
			(ok && f.System != XboxID) {
			t.Errorf("%s: got %+v, %v; want ok %v, %q, %q", tt.name, f, err, tt.ok, tt.identity, tt.title)
		}
	}
}

// xbeWithCertAt returns an XBE loaded at 0x10000 that says its certificate is at address.
func xbeWithCertAt(address uint32) []byte {
	xbe := systemstest.XBE(0x4D530004, "Halo")
	binary.LittleEndian.PutUint32(xbe[xbeCertAt:], address)
	return xbe
}

// TestXboxAmongTheOtherDiscs checks an Xbox disc is no other console's, tried first as they are.
func TestXboxAmongTheOtherDiscs(t *testing.T) {
	for _, file := range []string{"halo.iso", "halo.chd"} {
		data := systemstest.XboxDisc(0x4D530004, "Halo")
		if file == "halo.chd" {
			data = systemstest.CHD(data, "")
		}
		f, err := Recognise(All(), write(t, file, data))
		if err != nil || f.System != XboxID {
			t.Errorf("%s: got %+v, %v", file, f, err)
		}
	}
}

// A whole disc starts with the DVD-Video partition a player sees, an ISO 9660 volume the systems tried first read:
// none takes it, and the game partition after it is the Xbox's.
func TestAWholeXboxDiscIsNoOtherConsoles(t *testing.T) {
	path := write(t, "halo.iso", systemstest.ISO("", map[string]string{"VIDEO_TS/VIDEO_TS.IFO": "DVDVIDEO-VMG"}))
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteAt(systemstest.XboxDisc(0x4D530004, "Halo"), 0x18300000) // sparse: the gap takes no room
	if err := errors.Join(err, f.Close()); err != nil {
		t.Fatal(err)
	}
	got, err := Recognise(All(), path)
	if err != nil || got.System != XboxID || got.Identity != "xbox:4D530004" {
		t.Errorf("got %+v, %v", got, err)
	}
}
