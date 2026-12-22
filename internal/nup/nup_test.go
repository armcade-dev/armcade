package nup_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"slices"
	"testing"

	"github.com/armcade-dev/armcade/internal/nup"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

func TestReadReturnsThePackages(t *testing.T) {
	data := systemstest.NUP(
		systemstest.NUPPackage{TitleID: 0x0100152000022000, Kind: 0},
		systemstest.NUPPackage{TitleID: 0x0100152000022000, Version: 458752, Kind: 1},
		systemstest.NUPPackage{TitleID: 0x0400AABBCCDD0000, Version: 65536, Kind: 1, Flags: 1},
		systemstest.NUPPackage{TitleID: 0x0100152000023001, Kind: 2},
	)
	want := []nup.Package{
		{Kind: nup.KindBase, TitleID: 0x0100152000022000},
		{Kind: nup.KindUpdate, TitleID: 0x0100152000022000, Version: 458752},
		{Kind: nup.KindUpdate, TitleID: 0x0400AABBCCDD0000, Version: 65536, Standalone: true},
		{Kind: nup.KindAddon, TitleID: 0x0100152000023001},
	}
	// Only the prefix is read: the rest of a real file may follow.
	data = append(data, make([]byte, 64)...)
	binary.LittleEndian.PutUint64(data[0x40:], uint64(len(data)))
	binary.LittleEndian.PutUint64(data[0x10:], uint64(len(data)-0x80))
	got, err := nup.Read(bytes.NewReader(data), int64(len(data)))
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("got %+v, %v; want %+v", got, err, want)
	}
}

func TestReadRejectsWhatIsNotAWholeNUP(t *testing.T) {
	good := systemstest.NUP(systemstest.NUPPackage{TitleID: 0x0100152000022000})
	change := func(off int, value ...byte) []byte {
		b := slices.Clone(good)
		copy(b[off:], value)
		return b
	}
	tests := []struct {
		name string
		data []byte
		want error
	}{
		{"empty", nil, nup.ErrFormat},
		{"another format", []byte("PFS0 and then some more bytes"), nup.ErrFormat},
		{"another format, long", change(0, 'P', 'F', 'S', '0'), nup.ErrFormat},
		{"a later format", change(3, 2), nup.ErrFormat},
		{"cut off in its superblock", good[:0x40], nup.ErrCorrupt},
		{"cut off in its package records", good[:0x80+0x30+8], nup.ErrCorrupt},
		{"size differs", change(0x40, 1), nup.ErrCorrupt},
		{"no packages", change(0x48, 0), nup.ErrCorrupt},
		{"more packages than the table holds", change(0x48, 2), nup.ErrCorrupt},
		{"bad table magic", change(0x80, 'X'), nup.ErrCorrupt},
		{"counts differ", change(0x84, 3), nup.ErrCorrupt},
		{"unknown kind", change(0x80+0x30+0x18, 5), nup.ErrCorrupt},
		{"unknown flags", change(0x80+0x30+0x19, 2), nup.ErrCorrupt},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := nup.Read(bytes.NewReader(tt.data), int64(len(tt.data))); !errors.Is(err, tt.want) {
				t.Errorf("got %v, want %v", err, tt.want)
			}
		})
	}
}

type errReader struct{}

func (errReader) ReadAt([]byte, int64) (int, error) { return 0, errors.New("input/output error") }

func TestReadReportsIOErrors(t *testing.T) {
	_, err := nup.Read(errReader{}, 1<<20)
	if err == nil || errors.Is(err, nup.ErrFormat) || errors.Is(err, nup.ErrCorrupt) {
		t.Errorf("got %v, want the I/O error", err)
	}
}
