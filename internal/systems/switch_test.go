package systems

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/switchfs"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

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
		format   Format
		file     string
		data     []byte
		kind     Kind
		identity string
		base     string
	}{
		{"game with ticket", FormatNSP, "Mario Kart 8 Deluxe.nsp",
			systemstest.NSP("0100152000022000000000000000000a.tik", "abc.nca"), KindGame, "switch:0100152000022000", ""},
		{"update with ticket", FormatNSP, "MK8D Update.nsp",
			systemstest.NSP("0100152000022800000000000000000a.tik", "abc.nca"), KindUpdate,
			"switch:0100152000022800", "switch:0100152000022000"},
		{"dlc from file name", FormatNSP, "MK8D Booster [0100152000023001][v0].nsp",
			systemstest.NSP("abc.nca"), KindDLC, "switch:0100152000023001", "switch:0100152000022000"},
		{"bundle: the base game's ticket wins", FormatNSP, "MK8D + update.nsp",
			systemstest.NSP("0100152000022800000000000000000a.tik", "0100152000022000000000000000000a.tik", "abc.nca"),
			KindGame, "switch:0100152000022000", ""},
		{"game without ticket, with content metadata", FormatNSP, "Celeste.nsp",
			systemstest.NSPOf(systemstest.ContentMeta("01002b30028f6000"), systemstest.Entry{Name: "abc.nca"}),
			KindGame, "switch:01002B30028F6000", ""},
		{"bundle: the base game's metadata wins", FormatNSP, "Celeste + update.nsp",
			systemstest.NSPOf(systemstest.ContentMeta("01002b30028f6800"), systemstest.ContentMeta("01002b30028f6000")),
			KindGame, "switch:01002B30028F6000", ""},
		{"nsp without any title id", FormatNSP, "Homebrew.nsp", systemstest.NSP("abc.nca"), KindGame, "", ""},
		{"unreadable metadata is skipped", FormatNSP, "Homebrew.nsp",
			systemstest.NSPOf(systemstest.Entry{Name: "x.cnmt.xml", Data: []byte("<Id>nope")}), KindGame, "", ""},
		{"xci with title id in name", FormatXCI, "Super Mario Odyssey [0100000000010000].XCI",
			systemstest.XCI(), KindGame, "switch:0100000000010000", ""},
		{"xci without title id", FormatXCI, "Super Mario Odyssey.xci", systemstest.XCI(), KindGame, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := write(t, tt.file, tt.data)
			f, err := Recognise(All(), path)
			if err != nil {
				t.Fatal(err)
			}
			want := File{Path: path, System: "switch", Kind: tt.kind, Format: tt.format, Identity: tt.identity, Base: tt.base}
			if !reflect.DeepEqual(f, want) {
				t.Errorf("got %+v, want %+v", f, want)
			}
		})
	}
}

// The container is told by what the file holds, whatever it is named: a name is no reason to hand a file to an
// emulator that cannot read it.
func TestSwitchTellsTheFormatByContent(t *testing.T) {
	ncz := systemstest.Entry{Name: "abc.ncz"}
	tests := []struct {
		file string
		data []byte
		want Format
	}{
		{"plain.nsp", systemstest.NSP("abc.nca"), FormatNSP},
		{"compressed.nsz", systemstest.NSPOf(ncz), FormatNSZ},
		{"compressed, named plain.nsp", systemstest.NSPOf(ncz), FormatNSZ},
		{"plain, named compressed.nsz", systemstest.NSP("abc.nca"), FormatNSP},
		{"plain.xci", systemstest.XCI(systemstest.Entry{Name: "abc.nca"}), FormatXCI},
		{"compressed.xcz", systemstest.XCI(ncz), FormatXCZ},
		{"compressed, named plain.xci", systemstest.XCI(ncz), FormatXCZ},
		{"a card named as a package.nsp", systemstest.XCI(), FormatXCI},
		{"a package named as a card.xci", systemstest.NSP("abc.nca"), FormatNSP},
		{"a package named as a NUP file.nup", systemstest.NSP("abc.nca"), FormatNSP},
		{"a NUP file named as a package.nsp", systemstest.NUP(systemstest.NUPPackage{TitleID: 0x0100152000022000}), FormatNUP},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			f, err := Recognise(All(), write(t, tt.file, tt.data))
			if err != nil || f.System != SwitchID || f.Format != tt.want {
				t.Errorf("got %s of %s, %v; want %s of switch", f.Format, f.System, err, tt.want)
			}
		})
	}
}

func TestSwitchReadsAnUpdatesVersionFromItsMetadata(t *testing.T) {
	update := systemstest.NSPOf(systemstest.Entry{Name: "0100152000022800000000000000000a.tik"},
		systemstest.ContentMetaOf("0100152000022800", 1376256))
	f, err := Recognise(All(), write(t, "Mario Kart 8 Deluxe [UPD][3.0.5].nsp", update))
	if err != nil {
		t.Fatal(err)
	}
	if f.Kind != KindUpdate || f.Version == nil || *f.Version != 1376256 {
		t.Errorf("got kind %s, version %v; want update 1376256", f.Kind, f.Version)
	}
	f, err = Recognise(All(), write(t, "Mario Kart 8 Deluxe [UPD].nsp", systemstest.NSP("0100152000022800000000000000000a.tik")))
	if err != nil {
		t.Fatal(err)
	}
	if f.Version != nil {
		t.Errorf("without metadata, got version %d; want none", *f.Version)
	}
}

func TestSwitchReadsTheTitleIDFromEncryptedMetadata(t *testing.T) {
	meta := func(name string, id uint64) systemstest.Entry {
		return systemstest.Entry{Name: name, Data: systemstest.NCA(switchfs.Meta, id)}
	}
	program := systemstest.Entry{Name: "program.nca", Data: systemstest.NCA(switchfs.Program, 0x0100152000022000)}
	tests := []struct {
		name, file string
		data       []byte
		identity   string
	}{
		{"xci", "Mario Kart 8 Deluxe.xci", systemstest.XCI(program, meta("a.cnmt.nca", 0x0100152000022000)),
			"switch:0100152000022000"},
		{"xci with its update: the game wins", "MK8D.xcz",
			systemstest.XCI(meta("u.cnmt.nca", 0x0100152000022800), meta("g.cnmt.nca", 0x0100152000022000)),
			"switch:0100152000022000"},
		{"nsp without ticket nor plain metadata", "MK8D.nsz",
			systemstest.NSPOf(program, meta("a.cnmt.ncz", 0x0100152000022000)), "switch:0100152000022000"},
	}
	key := systemstest.HeaderKey
	for _, tt := range tests {
		path := write(t, tt.file, tt.data)
		if f, err := Recognise([]System{Switch{HeaderKey: &key}}, path); err != nil || f.Identity != tt.identity {
			t.Errorf("%s: got %+v, %v; want %s", tt.name, f, err, tt.identity)
		}
		if f, err := Recognise([]System{Switch{}}, path); err != nil || f.Identity != "" || f.Kind != KindGame {
			t.Errorf("%s without keys: got %+v, %v; want a game of unknown identity", tt.name, f, err)
		}
	}
}

func TestRecogniseRejectsJunk(t *testing.T) {
	tests := map[string][]byte{
		"empty.nsp":      nil,
		"random.nsp":     []byte("definitely not a PFS0 container"),
		"truncated.nsp":  systemstest.NSP("abc.nca")[:20],
		"huge count.nsp": append([]byte("PFS0"), 0xff, 0xff, 0xff, 0xff, 0, 0, 0, 0, 0, 0, 0, 0),
		"short.xci":      []byte("HEAD"),
		"not a nup.nup":  []byte("definitely not a NUP file"),
		"notes.txt":      []byte("hello"),
	}
	for name, data := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := Recognise(All(), write(t, name, data))
			if errs.CodeOf(err) != errs.CodeGameUnknown {
				t.Errorf("got %v, want %s", err, errs.CodeGameUnknown)
			}
		})
	}
}

func TestRecogniseMissingFile(t *testing.T) {
	_, err := Recognise(All(), filepath.Join(t.TempDir(), "gone.nsp"))
	if errs.CodeOf(err) != errs.CodeGameMissing {
		t.Errorf("got %v, want %s", err, errs.CodeGameMissing)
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
	f.Add(systemstest.NSP("0100152000022000000000000000000a.tik", "abc.nca"))
	f.Add(systemstest.NSP())
	f.Add(systemstest.XCI(systemstest.Entry{Name: "a.cnmt.nca", Data: systemstest.NCA(switchfs.Meta, 1)}))
	key := systemstest.HeaderKey
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, name := range []string{"f.nsp", "f.xci"} {
			if _, _, err := (Switch{HeaderKey: &key}).Match(bytes.NewReader(data), int64(len(data)), name); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		}
	})
}
