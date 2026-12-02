package systems

import (
	"bytes"
	"errors"
	"io/fs"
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
		PS2ID: {{"gt4.iso", systemstest.PS2Disc("SCES_515.78")}},
	}
	for _, s := range []System{Switch{}, GameCube{}, Wii{}, PS2{}} {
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

// folders is a system whose games are folders holding a GAME.ID file with their ID; "?" reads as broken.
type folders struct{ PS2 }

func (folders) ID() ID { return "folders" }

func (folders) MatchDir(path string) (File, bool, error) {
	id, err := os.ReadFile(filepath.Join(path, "GAME.ID"))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return File{}, false, nil
	case err != nil:
		return File{}, false, err
	case string(id) == "?":
		return File{}, false, errors.New("broken")
	}
	return File{Path: path, System: "folders", Kind: KindGame, Identity: identity("folders", string(id))}, true, nil
}

func TestRecogniseAFolderGameThroughItsSystem(t *testing.T) {
	root := t.TempDir()
	game, plain := filepath.Join(root, "Blur"), filepath.Join(root, "Photos.2026")
	for _, dir := range []string{game, plain} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(game, "GAME.ID"), []byte("BLUS30187"), 0o600); err != nil {
		t.Fatal(err)
	}
	among := []System{PS2{}, folders{}}
	if f, err := Recognise(among, game); err != nil || f.Identity != "folders:BLUS30187" || f.Path != game {
		t.Errorf("game folder: got %+v, %v", f, err)
	}
	if _, err := Recognise(among, plain); errs.CodeOf(err) != errs.GameUnknown {
		t.Errorf("plain folder: got %v, want game_unknown", err)
	}
	if _, err := Recognise([]System{PS2{}}, game); errs.CodeOf(err) != errs.GameUnknown {
		t.Errorf("no system takes folders: got %v, want game_unknown", err)
	}
	if _, err := Recognise(among, filepath.Join(root, "gone.txt")); errs.CodeOf(err) != errs.GameMissing {
		t.Errorf("missing path of no system's extension: got %v, want game_missing", err)
	}
}

func TestCandidatesAreTheSystemsTheNameAllows(t *testing.T) {
	for path, want := range map[string][]ID{
		"/roms/Patapon (Europe).chd": {PS2ID, PSPID, PSXID},
		"/roms/Mario Kart.NSP":       {SwitchID},
		"/roms/notes.txt":            {},
	} {
		if got := Candidates(All(), path); !slices.Equal(got, want) {
			t.Errorf("Candidates(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestOnlySwitchHasExtras(t *testing.T) {
	if !HasExtras(SwitchID) || HasExtras(PSPID) {
		t.Error("want extras for switch only")
	}
}
