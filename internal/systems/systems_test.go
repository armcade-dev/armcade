package systems

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

// TestEachSystemMatchesOnlyItsOwnFiles runs every system against every other's files: as systems share extensions
// (.iso will be GameCube, Wii, PS2, PSP and Xbox), the first match wins, so each must check content strictly.
func TestEachSystemMatchesOnlyItsOwnFiles(t *testing.T) {
	samples := map[ID][]struct {
		name string
		data []byte
	}{
		SwitchID: {{"game.nsp", systemstest.SwitchGame("0100152000022000")}, {"game.xci", systemstest.XCI()}},
		GameCubeID: {{"melee.iso", systemstest.Disc("GALE01", false)},
			{"melee.gcz", systemstest.GCZ(systemstest.Disc("GALE01", false), false)}},
		WiiID: {{"galaxy.iso", systemstest.Disc("RMGE01", true)},
			{"galaxy.wbfs", systemstest.WBFS(systemstest.Disc("RMGE01", true))}},
		PS2ID:  {{"gt4.iso", systemstest.PS2Disc("SCES_515.78")}},
		PS3ID:  {{"lbp.iso", systemstest.PS3Disc("BCES00611", "LittleBigPlanet")}},
		XboxID: {{"halo.iso", systemstest.XboxDisc(0x4D530004, "Halo")}},
	}
	for _, s := range []System{Switch{}, GameCube{}, Wii{}, PS2{}, PS3{}, Xbox{}} {
		for owner, files := range samples {
			for _, f := range files {
				_, ok, err := s.Match(bytes.NewReader(f.data), int64(len(f.data)), f.name)
				if err != nil || ok != (owner == s.ID()) {
					t.Errorf("%s on %s's %s: match %v, %v", s.ID(), owner, f.name, ok, err)
				}
			}
		}
	}
}

// folders is a system whose games are folders marked by GAME/ID.TXT, holding their ID: "?" is a folder it refuses,
// "!" one it cannot read.
type folders struct{}

func (folders) ID() ID               { return "folders" }
func (folders) Extensions() []string { return []string{".folder"} }
func (folders) Markers() []string    { return []string{"GAME/ID.TXT"} }

func (folders) Match(r io.ReaderAt, size int64, path string) (File, bool, error) {
	b := make([]byte, size)
	if _, err := r.ReadAt(b, 0); err != nil && !errors.Is(err, io.EOF) {
		return File{}, false, err
	}
	switch id := string(b); id {
	case "?":
		return File{}, false, nil
	case "!":
		return File{}, false, errors.New("broken")
	default:
		return File{Path: path, System: "folders", Kind: KindGame, Identity: identity("folders", id)}, true, nil
	}
}

// folder makes dir/name holding a marker file at marker with content, and returns it.
func folder(t *testing.T, dir, name, marker, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(filepath.Join(path, marker)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, marker), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestFolderCandidatesByMarkerInAnyCase(t *testing.T) {
	root := t.TempDir()
	among := []System{PS2{}, folders{}}
	for marker, want := range map[string][]ID{"GAME/ID.TXT": {"folders"}, "game/Id.txt": {"folders"}, "OTHER": {}} {
		dir := folder(t, root, marker, marker, "BLUS30187")
		if got := FolderCandidates(among, dir); got == nil || !slices.Equal(got, want) {
			t.Errorf("marker %s: got %#v, want %v", marker, got, want)
		}
	}
}

func TestRecogniseAFolderThroughItsMarker(t *testing.T) {
	root := t.TempDir()
	game := folder(t, root, "Blur", "GAME/ID.TXT", "BLUS30187")
	refused := folder(t, root, "Patch", "GAME/ID.TXT", "?")
	plain := folder(t, root, "Photos.2026", "a.jpg", "jpeg")
	among := []System{PS2{}, folders{}}
	if f, err := Recognise(among, game); err != nil || f.Identity != "folders:BLUS30187" || f.Path != game {
		t.Errorf("game folder: got %+v, %v", f, err)
	}
	for name, dir := range map[string]string{"refused": refused, "plain": plain} {
		if _, err := Recognise(among, dir); errs.CodeOf(err) != errs.CodeGameUnknown {
			t.Errorf("%s folder: got %v, want game_unknown", name, err)
		}
	}
	if _, err := Recognise([]System{PS2{}}, game); errs.CodeOf(err) != errs.CodeGameUnknown {
		t.Errorf("no system takes folders: got %v, want game_unknown", err)
	}
	if _, err := Recognise(among, filepath.Join(root, "gone.txt")); errs.CodeOf(err) != errs.CodeGameMissing {
		t.Errorf("missing path of no system's extension: got %v, want game_missing", err)
	}
}

func TestCandidatesAreTheSystemsTheNameAllows(t *testing.T) {
	for path, want := range map[string][]ID{
		"/roms/Patapon (Europe).chd": {PS2ID, PSPID, PSXID, SegaCDID, DreamcastID, XboxID},
		"/roms/Mario Kart.NSP":       {SwitchID},
		"/roms/notes.txt":            {},
	} {
		if got := Candidates(All(), path); got == nil || !slices.Equal(got, want) {
			t.Errorf("Candidates(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestMayTakeByNameAlone(t *testing.T) {
	for _, tc := range []struct {
		among []System
		path  string
		want  bool
	}{
		{All(), "/roms/Mario Kart.NSP", true},
		{All(), "/roms/notes.txt", false},
		{All(), "/roms/Tetris.zip", true}, // not opened: it may hold a cartridge
		{[]System{PS2{}}, "/roms/Tetris.zip", false},
		{[]System{PS2{}}, "/roms/Mario Kart.nsp", false},
	} {
		if got := MayTake(tc.among)(tc.path); got != tc.want {
			t.Errorf("MayTake(%d systems, %q) = %v, want %v", len(tc.among), tc.path, got, tc.want)
		}
	}
}

func TestOnlySwitchHasExtras(t *testing.T) {
	if !HasExtras(SwitchID) || HasExtras(PSPID) {
		t.Error("want extras for switch only")
	}
}
