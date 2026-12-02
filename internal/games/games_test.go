package games

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

const mk8 = "0100152000022000"

// tree writes files (relative path → content) under a new folder and returns it.
func tree(t *testing.T, files map[string][]byte) string {
	t.Helper()
	root := t.TempDir()
	for name, data := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func list(t *testing.T, dir string, recursive bool) Listing {
	t.Helper()
	l, err := List(dir, Options{Recursive: recursive, Systems: systems.All()})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func titlesOf(l Listing) []string {
	var out []string
	for _, g := range l.Games {
		out = append(out, g.Title)
	}
	return out
}

func TestListGroupsUpdatesAndDLCUnderTheirGame(t *testing.T) {
	root := tree(t, map[string][]byte{
		"Mario Kart 8 Deluxe (Europe).nsp":           systemstest.SwitchGame(mk8),
		"updates/MK8D v3.0.nsp":                      systemstest.SwitchGame("0100152000022800"),
		"dlc/MK8D Booster Course Pass.nsp":           systemstest.SwitchGame("0100152000023001"),
		"Orphan DLC [0100AAAA00001001].nsp":          systemstest.NSP("x.nca"),
		"Super Mario Odyssey [0100000000010000].xci": systemstest.XCI(),
		"readme.txt":  []byte("hi"),
		".hidden.nsp": systemstest.SwitchGame(mk8),
	})
	l := list(t, root, true)

	if got, want := titlesOf(l), []string{"Mario Kart 8 Deluxe", "Super Mario Odyssey"}; !slices.Equal(got, want) {
		t.Fatalf("titles %v, want %v", got, want)
	}
	mk := l.Games[0]
	wantExtras := []string{
		filepath.Join(root, "dlc/MK8D Booster Course Pass.nsp"),
		filepath.Join(root, "updates/MK8D v3.0.nsp"),
	}
	if mk.Identity != "switch:"+mk8 || mk.System != "switch" || !slices.Equal(mk.Extras, wantExtras) {
		t.Errorf("got %+v, want identity, system and extras %v", mk, wantExtras)
	}
	wantSkipped := []Skipped{
		{filepath.Join(root, "readme.txt"), ReasonUnknown},
		{filepath.Join(root, "Orphan DLC [0100AAAA00001001].nsp"), ReasonNoBaseGame},
	}
	if !slices.Equal(l.Skipped, wantSkipped) {
		t.Errorf("skipped %v, want %v", l.Skipped, wantSkipped)
	}
}

func TestListNotRecursive(t *testing.T) {
	root := tree(t, map[string][]byte{
		"A.nsp":     systemstest.SwitchGame("0100000000010000"),
		"sub/B.nsp": systemstest.SwitchGame("0100000000020000"),
	})
	if got := titlesOf(list(t, root, false)); !slices.Equal(got, []string{"A"}) {
		t.Errorf("got %v, want only the top-level game", got)
	}
}

func TestListMissingFolder(t *testing.T) {
	_, err := List(filepath.Join(t.TempDir(), "gone"), Options{Systems: systems.All()})
	if errs.CodeOf(err) != errs.NotFound {
		t.Errorf("got %v, want %s", err, errs.NotFound)
	}
}

func TestListFollowsASymlinkedFolderAndGivesRealPaths(t *testing.T) {
	resolved := tree(t, map[string][]byte{"A.nsp": systemstest.SwitchGame("0100000000010000")})
	link := filepath.Join(t.TempDir(), "SD")
	if err := os.Symlink(resolved, link); err != nil {
		t.Fatal(err)
	}
	l := list(t, link, true)
	if len(l.Games) != 1 || l.Games[0].Path != filepath.Join(resolved, "A.nsp") {
		t.Errorf("got %+v, want A.nsp under %s", l.Games, resolved)
	}
}

func TestListIncludesSymlinkedFilesButNotSymlinkedFolders(t *testing.T) {
	elsewhere := tree(t, map[string][]byte{"B.nsp": systemstest.SwitchGame("0100000000020000")})
	root := tree(t, nil)
	if err := os.Symlink(filepath.Join(elsewhere, "B.nsp"), filepath.Join(root, "B.nsp")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root, filepath.Join(root, "loop")); err != nil {
		t.Fatal(err)
	}
	l := list(t, root, true)
	if len(l.Games) != 1 || l.Games[0].Path != filepath.Join(elsewhere, "B.nsp") {
		t.Errorf("got %+v, want only B, at its real path", l.Games)
	}
}

func TestListGivesAFileAndALinkToItOnce(t *testing.T) {
	root := tree(t, map[string][]byte{"A.nsp": systemstest.SwitchGame("0100000000010000")})
	if err := os.Symlink(filepath.Join(root, "A.nsp"), filepath.Join(root, "Z.nsp")); err != nil {
		t.Fatal(err)
	}
	if got := titlesOf(list(t, root, false)); !slices.Equal(got, []string{"A"}) {
		t.Errorf("got %v, want only A", got)
	}
}

func TestListEmptyFolderHasNoGamesNotNil(t *testing.T) {
	if l := list(t, t.TempDir(), true); l.Games == nil || len(l.Games) != 0 {
		t.Errorf("got %#v, want an empty, non-nil slice", l.Games)
	}
}

// folders is a system whose games are folders holding a GAME.ID file with their ID; "?" reads as broken.
type folders struct{ systems.PS2 }

func (folders) ID() systems.ID { return "folders" }

func (folders) MatchDir(path string) (systems.File, bool, error) {
	id, err := os.ReadFile(filepath.Join(path, "GAME.ID"))
	switch {
	case err != nil:
		return systems.File{}, false, nil
	case string(id) == "?":
		return systems.File{}, false, errs.New(errs.Internal, nil, "broken")
	}
	return systems.File{Path: path, System: "folders", Kind: systems.KindGame, Identity: "folders:" + string(id)},
		true, nil
}

func TestListGivesAGameFolderAsOneGameWithoutWalkingIntoIt(t *testing.T) {
	root := tree(t, map[string][]byte{
		"Blur/GAME.ID":                        []byte("BLUS30187"),
		"Blur/PS3_GAME/USRDIR/game.nsp":       systemstest.SwitchGame(mk8), // a game's file, not a game
		"PS3/LittleBigPlanet/GAME.ID":         []byte("BCES00141"),
		"PS3/Broken/GAME.ID":                  []byte("?"),
		"PS3/Broken/PS3_GAME/USRDIR/game.nsp": systemstest.SwitchGame(mk8),
		"Photos/holiday.jpg":                  []byte("jpeg"),
	})
	among := []systems.System{systems.Switch{}, folders{}}
	for recursive, want := range map[bool][]string{
		false: {filepath.Join(root, "Blur")},
		true:  {filepath.Join(root, "Blur"), filepath.Join(root, "PS3/LittleBigPlanet")},
	} {
		l, err := List(root, Options{Recursive: recursive, Systems: among})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, g := range l.Games {
			got = append(got, g.Path)
		}
		if !slices.Equal(got, want) {
			t.Errorf("recursive %v: got %v, want %v", recursive, got, want)
		}
		if recursive && !slices.Contains(l.Skipped, Skipped{filepath.Join(root, "PS3/Broken"), ReasonUnreadable}) {
			t.Errorf("an unreadable game folder is skipped as unreadable, not walked into: %+v", l.Skipped)
		}
	}
}
