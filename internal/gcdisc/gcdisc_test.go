package gcdisc_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/armcade-dev/armcade/internal/gcdisc"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

func read(data []byte) (gcdisc.Header, error) {
	return gcdisc.Read(bytes.NewReader(data), int64(len(data)))
}

func TestReadEveryFormat(t *testing.T) {
	melee := systemstest.Disc("GALE01", false)
	galaxy := systemstest.Disc("RMGE01", true)
	tests := map[string]struct {
		data []byte
		want gcdisc.Header
	}{
		"gamecube iso":   {melee, gcdisc.Header{Console: gcdisc.GameCube, GameID: "GALE01", Disc: 1}},
		"wii iso":        {galaxy, gcdisc.Header{Console: gcdisc.Wii, GameID: "RMGE01", Disc: 1}},
		"rvz":            {systemstest.RVZ("RVZ\x01", galaxy), gcdisc.Header{Console: gcdisc.Wii, GameID: "RMGE01", Disc: 1}},
		"wia":            {systemstest.RVZ("WIA\x01", melee), gcdisc.Header{Console: gcdisc.GameCube, GameID: "GALE01", Disc: 1}},
		"gcz":            {systemstest.GCZ(melee, false), gcdisc.Header{Console: gcdisc.GameCube, GameID: "GALE01", Disc: 1}},
		"gcz stored raw": {systemstest.GCZ(melee, true), gcdisc.Header{Console: gcdisc.GameCube, GameID: "GALE01", Disc: 1}},
		"wbfs":           {systemstest.WBFS(galaxy), gcdisc.Header{Console: gcdisc.Wii, GameID: "RMGE01", Disc: 1}},
		"ciso":           {systemstest.CISO(galaxy), gcdisc.Header{Console: gcdisc.Wii, GameID: "RMGE01", Disc: 1}},
		"no game id":     {systemstest.Disc("ga le!", false), gcdisc.Header{Console: gcdisc.GameCube, Disc: 1}},
	}
	second := systemstest.Disc("GALE01", false)
	second[6] = 1 // the disc number, from 0
	tests["second disc"] = struct {
		data []byte
		want gcdisc.Header
	}{second, gcdisc.Header{Console: gcdisc.GameCube, GameID: "GALE01", Disc: 2}}
	for name, tt := range tests {
		if got, err := read(tt.data); err != nil || got != tt.want {
			t.Errorf("%s: got %+v, %v; want %+v", name, got, err, tt.want)
		}
	}
}

func TestRejectsWhatIsNotADisc(t *testing.T) {
	gcz := systemstest.GCZ(systemstest.Disc("GALE01", false), false)
	for name, data := range map[string][]byte{
		"no magic":            make([]byte, 0x400),
		"too short":           []byte("GALE01"),
		"gcz with junk":       append(gcz[:44:44], "not zlib"...),
		"gcz block past end":  append(gcz[:32:32], 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x7f),
		"a switch game":       systemstest.SwitchGame("0100152000022000"),
		"wbfs with no sector": append([]byte("WBFS\x00\x00\x00\x00\x40"), make([]byte, 0x10)...),
	} {
		if h, err := read(data); !errors.Is(err, gcdisc.ErrFormat) {
			t.Errorf("%s: got %+v, %v; want %v", name, h, err, gcdisc.ErrFormat)
		}
	}
}

type failing struct{}

func (failing) ReadAt([]byte, int64) (int, error) { return 0, errors.New("disk on fire") }

func TestReportsIOErrors(t *testing.T) {
	if _, err := gcdisc.Read(failing{}, 1<<20); err == nil || errors.Is(err, gcdisc.ErrFormat) {
		t.Errorf("got %v, want the I/O error", err)
	}
}

func FuzzRead(f *testing.F) {
	melee := systemstest.Disc("GALE01", false)
	for _, seed := range [][]byte{melee, systemstest.GCZ(melee, false), systemstest.RVZ("RVZ\x01", melee),
		systemstest.WBFS(melee), systemstest.CISO(melee)} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if _, err := read(data); err != nil && !errors.Is(err, gcdisc.ErrFormat) {
			t.Errorf("an in-memory reader cannot fail: %v", err)
		}
	})
}

// failingAfter reads like data until off, then fails: a disk dying inside a GCZ block.
type failingAfter struct {
	data []byte
	off  int64
}

func (f failingAfter) ReadAt(p []byte, off int64) (int, error) {
	if off+int64(len(p)) > f.off {
		return 0, errors.New("disk on fire")
	}
	return bytes.NewReader(f.data).ReadAt(p, off)
}

func TestReportsIOErrorsInsideACompressedBlock(t *testing.T) {
	gcz := systemstest.GCZ(systemstest.Disc("GALE01", false), false)
	if _, err := gcdisc.Read(failingAfter{gcz, 50}, int64(len(gcz))); err == nil || errors.Is(err, gcdisc.ErrFormat) {
		t.Errorf("got %v, want the I/O error", err)
	}
}
