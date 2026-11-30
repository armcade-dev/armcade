package switchfs_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/armcade-dev/armcade/internal/switchfs"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

const mk8 = 0x0100152000022000

func TestReadPFS0(t *testing.T) {
	nsp := systemstest.NSPOf(systemstest.Entry{Name: "a.nca", Data: []byte("aaaa")},
		systemstest.Entry{Name: "b.cnmt.nca", Data: []byte("bb")})
	entries, err := switchfs.ReadPFS0(bytes.NewReader(nsp), int64(len(nsp)))
	if err != nil || len(entries) != 2 {
		t.Fatalf("got %+v, %v", entries, err)
	}
	if b := entries[1]; b.Name != "b.cnmt.nca" || string(nsp[b.Offset:b.Offset+b.Size]) != "bb" {
		t.Errorf("entry %+v does not point at its data", b)
	}
}

func TestReadXCI(t *testing.T) {
	meta := systemstest.NCA(switchfs.Meta, mk8)
	xci := systemstest.XCI(systemstest.Entry{Name: "program.nca", Data: []byte("p")},
		systemstest.Entry{Name: "meta.cnmt.nca", Data: meta})
	entries, err := switchfs.ReadXCI(bytes.NewReader(xci), int64(len(xci)))
	if err != nil || len(entries) != 2 || entries[1].Name != "meta.cnmt.nca" {
		t.Fatalf("want the secure partition's files, got %+v, %v", entries, err)
	}
	h, err := switchfs.ReadNCAHeader(bytes.NewReader(xci), entries[1].Offset, systemstest.HeaderKey)
	if err != nil || h.ContentType != switchfs.Meta || h.ProgramID != mk8 {
		t.Errorf("got %+v, %v", h, err)
	}
}

func TestReadNCAHeaderWithAnotherKey(t *testing.T) {
	nca := systemstest.NCA(switchfs.Program, mk8)
	other := systemstest.HeaderKey
	other[0]++
	if _, err := switchfs.ReadNCAHeader(bytes.NewReader(nca), 0, other); !errors.Is(err, switchfs.ErrFormat) {
		t.Errorf("got %v, want %v", err, switchfs.ErrFormat)
	}
}

func TestRejectsWhatIsNotTheFormat(t *testing.T) {
	junk := []byte("PFS0 but nothing after the magic")
	tests := map[string]func(r *bytes.Reader, size int64) error{
		"pfs0": func(r *bytes.Reader, size int64) error { _, err := switchfs.ReadPFS0(r, size); return err },
		"xci":  func(r *bytes.Reader, size int64) error { _, err := switchfs.ReadXCI(r, size); return err },
		"nca": func(r *bytes.Reader, _ int64) error {
			_, err := switchfs.ReadNCAHeader(r, 0, systemstest.HeaderKey)
			return err
		},
	}
	for name, read := range tests {
		if err := read(bytes.NewReader(junk), int64(len(junk))); !errors.Is(err, switchfs.ErrFormat) {
			t.Errorf("%s: got %v, want %v", name, err, switchfs.ErrFormat)
		}
	}
}

func TestParseHeaderKey(t *testing.T) {
	k, ok := switchfs.ParseHeaderKey([]byte(systemstest.ProdKeys()))
	if !ok || k != systemstest.HeaderKey {
		t.Errorf("got %x, %v", k, ok)
	}
	if _, ok := switchfs.ParseHeaderKey([]byte("header_key = 12\n")); ok {
		t.Error("a short key was accepted")
	}
}

func FuzzReaders(f *testing.F) {
	f.Add(systemstest.XCI(systemstest.Entry{Name: "a.cnmt.nca", Data: systemstest.NCA(switchfs.Meta, mk8)}))
	f.Add(systemstest.NSP("a.nca"))
	f.Fuzz(func(_ *testing.T, data []byte) {
		r := bytes.NewReader(data)
		_, _ = switchfs.ReadPFS0(r, int64(len(data)))
		_, _ = switchfs.ReadXCI(r, int64(len(data)))
		_, _ = switchfs.ReadNCAHeader(r, 0, systemstest.HeaderKey)
	})
}
