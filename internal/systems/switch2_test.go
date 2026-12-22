package systems

import (
	"reflect"
	"slices"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

func TestRecogniseNUP(t *testing.T) {
	const (
		base, update, addon = 0, 1, 2
		standalone          = 1
	)
	type pkg = systemstest.NUPPackage
	tests := []struct {
		name     string
		packages []pkg
		system   ID
		identity string
		version  int // the highest of the game's base and update packages
	}{
		{"switch base", []pkg{{TitleID: 0x0100152000022000, Kind: base}}, SwitchID, "switch:0100152000022000", 0},
		{"switch 2 base", []pkg{{TitleID: 0x0400AB0012345000, Kind: base}}, Switch2ID, "switch2:0400AB0012345000", 0},
		{"a base that carries a version", []pkg{{TitleID: 0x0400AB0012345000, Version: 65536, Kind: base}},
			Switch2ID, "switch2:0400AB0012345000", 65536},
		{"the base wins over its updates and add-ons", []pkg{
			{TitleID: 0x0400AB0012346001, Version: 983040, Kind: addon},
			{TitleID: 0x0400AB0012345000, Version: 65536, Kind: update, Flags: standalone},
			{TitleID: 0x0400AB0012345000, Kind: base},
		}, Switch2ID, "switch2:0400AB0012345000", 65536},
		{"a base and the update it needs", []pkg{
			{TitleID: 0x0400AB0012345000, Kind: base},
			{TitleID: 0x0400AB0012345000, Version: 131072, Kind: update},
		}, Switch2ID, "switch2:0400AB0012345000", 131072},
		{"an update named with the update bit", []pkg{
			{TitleID: 0x0400AB0012345000, Version: 65536, Kind: base},
			{TitleID: 0x0400AB0012345800, Version: 131072, Kind: update},
		}, Switch2ID, "switch2:0400AB0012345000", 131072},
		{"another game's update does not count", []pkg{
			{TitleID: 0x0400AB0012345000, Kind: base},
			{TitleID: 0x0400AB0099999000, Version: 131072, Kind: update},
		}, Switch2ID, "switch2:0400AB0012345000", 0},
		{"a standalone update alone", []pkg{{TitleID: 0x0400AB0012345000, Version: 917504, Kind: update, Flags: standalone}},
			Switch2ID, "switch2:0400AB0012345000", 917504},
		{"the newest standalone update", []pkg{
			{TitleID: 0x0400AB0012345000, Version: 65536, Kind: update, Flags: standalone},
			{TitleID: 0x0400AB0012345000, Version: 458752, Kind: update, Flags: standalone},
		}, Switch2ID, "switch2:0400AB0012345000", 458752},
		// A Switch update's title ID carries the update bit: the game is its base's.
		{"a switch standalone update alone", []pkg{
			{TitleID: 0x0100152000022800, Version: 1507328, Kind: update, Flags: standalone},
		}, SwitchID, "switch:0100152000022000", 1507328},
		// The record's kind decides, not the title ID's digits: this one would read as an update's.
		{"a base whose title ID ends like an update's", []pkg{{TitleID: 0x0100152000022800, Kind: base}},
			SwitchID, "switch:0100152000022800", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// The bracketed ID is another game's: a NUP file's name tells nothing.
			path := write(t, "Game [0100000000010800].nup", systemstest.NUP(tt.packages...))
			f, err := Recognise(All(), path)
			if err != nil {
				t.Fatal(err)
			}
			want := File{Path: path, System: tt.system, Kind: KindGame, Format: FormatNUP, Identity: tt.identity,
				Version: &tt.version}
			if !reflect.DeepEqual(f, want) {
				t.Errorf("got %+v, want %+v", f, want)
			}
		})
	}
}

func TestRecogniseNUPWithoutAGamePackage(t *testing.T) {
	good := systemstest.NUP(systemstest.NUPPackage{TitleID: 0x0400AB0012345000})
	tests := map[string][]byte{
		"updates of a base it lacks": systemstest.NUP(systemstest.NUPPackage{TitleID: 0x0400AB0012345000, Version: 65536, Kind: 1}),
		"add-ons only":               systemstest.NUP(systemstest.NUPPackage{TitleID: 0x0400AB0012346001, Kind: 2}),
		"not a NUP file":             []byte("definitely not a NUP file"),
		"empty":                      nil,
		"cut off":                    good[:len(good)-8],
	}
	for name, data := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := Recognise(All(), write(t, "game.nup", data)); errs.CodeOf(err) != errs.CodeGameUnknown {
				t.Errorf("got %v, want %s", err, errs.CodeGameUnknown)
			}
		})
	}
}

func TestNUPByName(t *testing.T) {
	if got, want := Candidates(All(), "Game.NUP"), []ID{SwitchID, Switch2ID}; !slices.Equal(got, want) {
		t.Errorf("Candidates = %v, want %v", got, want)
	}
	if kind, base := SwitchNameKind("Game [0100152000022800].nup"); kind != KindGame || base != "" {
		t.Errorf("SwitchNameKind = %s, %q; want a game", kind, base)
	}
	if HasExtras(Switch2ID) {
		t.Error("a Switch 2 game has no extras next to it yet")
	}
}

func TestNUPMatchReportsIOErrors(t *testing.T) {
	for _, s := range []System{Switch{}, Switch2{}} {
		if _, _, err := s.Match(errReader{}, 1<<20, "a.nup"); err == nil {
			t.Errorf("%s: want the I/O error", s.ID())
		}
	}
}
