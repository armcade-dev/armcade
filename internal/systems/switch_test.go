package systems

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
)

// nsp builds a minimal PFS0 container holding empty files with the given names.
func nsp(names ...string) []byte {
	var table bytes.Buffer
	offsets := make([]uint32, len(names))
	for i, n := range names {
		offsets[i] = uint32(table.Len())
		table.WriteString(n)
		table.WriteByte(0)
	}
	var b bytes.Buffer
	b.WriteString("PFS0")
	_ = binary.Write(&b, binary.LittleEndian, []uint32{uint32(len(names)), uint32(table.Len()), 0})
	for _, off := range offsets {
		_ = binary.Write(&b, binary.LittleEndian, struct {
			Offset, Size uint64
			Name, _      uint32
		}{Name: off})
	}
	b.Write(table.Bytes())
	return b.Bytes()
}

func xci() []byte {
	b := make([]byte, 0x200)
	copy(b[xciMagicOffset:], "HEAD")
	return b
}

func write(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSwitchRecognise(t *testing.T) {
	tests := []struct {
		name     string
		file     string
		data     []byte
		kind     Kind
		identity string
		base     string
	}{
		{"game with ticket", "Mario Kart 8 Deluxe.nsp",
			nsp("0100152000022000000000000000000a.tik", "abc.nca"), KindGame, "switch:0100152000022000", ""},
		{"update with ticket", "MK8D Update.nsp",
			nsp("0100152000022800000000000000000a.tik", "abc.nca"), KindUpdate,
			"switch:0100152000022800", "switch:0100152000022000"},
		{"dlc from file name", "MK8D Booster [0100152000023001][v0].nsp",
			nsp("abc.nca"), KindDLC, "switch:0100152000023001", "switch:0100152000022000"},
		{"bundle: the base game's ticket wins", "MK8D + update.nsp",
			nsp("0100152000022800000000000000000a.tik", "0100152000022000000000000000000a.tik", "abc.nca"),
			KindGame, "switch:0100152000022000", ""},
		{"nsp without any title id", "Homebrew.nsp", nsp("abc.nca"), KindGame, "", ""},
		{"xci with title id in name", "Super Mario Odyssey [0100000000010000].XCI",
			xci(), KindGame, "switch:0100000000010000", ""},
		{"xci without title id", "Super Mario Odyssey.xci", xci(), KindGame, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := write(t, tt.file, tt.data)
			f, err := Recognise(All(), path)
			if err != nil {
				t.Fatal(err)
			}
			want := File{Path: path, System: "switch", Kind: tt.kind, Identity: tt.identity, Base: tt.base}
			if f != want {
				t.Errorf("got %+v, want %+v", f, want)
			}
		})
	}
}

func TestRecogniseRejectsJunk(t *testing.T) {
	tests := map[string][]byte{
		"empty.nsp":      nil,
		"random.nsp":     []byte("definitely not a PFS0 container"),
		"truncated.nsp":  nsp("abc.nca")[:20],
		"huge count.nsp": append([]byte("PFS0"), 0xff, 0xff, 0xff, 0xff, 0, 0, 0, 0, 0, 0, 0, 0),
		"short.xci":      []byte("HEAD"),
		"notes.txt":      []byte("hello"),
	}
	for name, data := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := Recognise(All(), write(t, name, data))
			if e, ok := errors.AsType[*errs.Error](err); !ok || e.Code != errs.GameUnknown {
				t.Errorf("got %v, want %s", err, errs.GameUnknown)
			}
		})
	}
}

func TestRecogniseMissingFile(t *testing.T) {
	_, err := Recognise(All(), filepath.Join(t.TempDir(), "gone.nsp"))
	if e, ok := errors.AsType[*errs.Error](err); !ok || e.Code != errs.GameMissing {
		t.Errorf("got %v, want %s", err, errs.GameMissing)
	}
}

// errReader fails every read, like a dying SD card.
type errReader struct{}

func (errReader) ReadAt([]byte, int64) (int, error) { return 0, errors.New("input/output error") }

func TestSwitchMatchReportsIOErrors(t *testing.T) {
	for _, name := range []string{"a.nsp", "a.xci"} {
		if _, _, err := (Switch{}).Match(errReader{}, 1<<20, name); err == nil {
			t.Errorf("%s: want the I/O error", name)
		}
	}
}

// FuzzSwitchMatch feeds arbitrary bytes to the parser: it must never panic nor fail on an in-memory reader.
func FuzzSwitchMatch(f *testing.F) {
	f.Add(nsp("0100152000022000000000000000000a.tik", "abc.nca"))
	f.Add(nsp())
	f.Add(xci())
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, name := range []string{"f.nsp", "f.xci"} {
			if _, _, err := (Switch{}).Match(bytes.NewReader(data), int64(len(data)), name); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		}
	})
}
