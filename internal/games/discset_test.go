package games

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

// gcDisc is a GameCube disc of game id, the n-th of its game.
func gcDisc(id string, n int) []byte {
	d := systemstest.Disc(id, false)
	d[6] = byte(n - 1)
	return d
}

// setTree is a folder with a two-disc game, a game alone before it and one after, and a subfolder.
func setTree(t *testing.T) string {
	t.Helper()
	root := tree(t, map[string][]byte{
		"Alone (USA).iso":               gcDisc("GAAE01", 1),
		"Killer7 (Europe) (Disc 1).iso": gcDisc("GK7P08", 1),
		"Killer7 (Europe) (Disc 2).iso": gcDisc("GK7P08", 2),
		"Zelda (USA).iso":               gcDisc("GZLE01", 1),
		"sub/Other (USA).iso":           gcDisc("GBBE01", 1),
	})
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	return root
}

func pathsOf(l listing, root string) []string {
	out := make([]string, len(l.Games))
	for i, g := range l.Games {
		out[i], _ = filepath.Rel(root, g.Path)
	}
	return out
}

func TestListGroupsTheDiscsOfAGameWhenAsked(t *testing.T) {
	root := setTree(t)
	opts := Options{Recursive: true, Systems: systems.All()}

	plain := collect(List([]string{root}, opts))
	if got, want := pathsOf(plain, root), []string{"Alone (USA).iso", "Killer7 (Europe) (Disc 1).iso",
		"Killer7 (Europe) (Disc 2).iso", "Zelda (USA).iso", "sub/Other (USA).iso"}; !slices.Equal(got, want) {
		t.Fatalf("without grouping: %v, want %v", got, want)
	}

	opts.GroupDiscs = true
	l := collect(List([]string{root}, opts))
	// The set comes once the walk has left its folder: after the folder's other games.
	want := []string{"Alone (USA).iso", "Zelda (USA).iso", "sub/Other (USA).iso", "Killer7 (Europe).m3u"}
	if got := pathsOf(l, root); !slices.Equal(got, want) {
		t.Fatalf("grouped: %v, want %v", got, want)
	}
	set := l.Games[3]
	discs := []string{filepath.Join(root, "Killer7 (Europe) (Disc 1).iso"), filepath.Join(root, "Killer7 (Europe) (Disc 2).iso")}
	if set.System != systems.GameCubeID || set.Identity != "gc:GK7P08" || set.Title != "Killer7" ||
		!slices.Equal(set.Systems, l.Games[0].Systems) || !slices.Equal(set.Files, discs) ||
		set.Size != int64(2*len(gcDisc("GK7P08", 1))) {
		t.Errorf("set = %+v", set)
	}
	if len(set.Discs) != 2 || set.Discs[1].Path != discs[1] || set.Discs[1].Disc != 2 ||
		!slices.Equal(set.Discs[1].Files, discs[1:]) {
		t.Errorf("discs = %+v", set.Discs)
	}
	if entries, _ := os.ReadDir(root); len(entries) != 5 {
		t.Errorf("listing wrote into the folder: %d entries", len(entries))
	}
}

func TestListGivesASetsPlaylistFirstOfItsFilesOnceWritten(t *testing.T) {
	root := setTree(t)
	path := filepath.Join(root, "Killer7 (Europe).m3u")
	set, err := systems.Resolve(systems.All(), path)
	if err != nil {
		t.Fatal(err)
	}
	if err := systems.WriteSet(set); err != nil {
		t.Fatal(err)
	}
	for _, all := range []bool{false, true} {
		l := collect(List([]string{root}, Options{Systems: systems.All(), GroupDiscs: true, All: all}))
		if len(l.Games) != 3 || l.Games[2].Path != path || len(l.Games[2].Files) != 3 || l.Games[2].Files[0] != path {
			t.Errorf("all=%v: games = %+v", all, l.Games)
		}
		if len(l.Skipped) != 0 { // with --all the playlist is a file of the set, not one of no system
			t.Errorf("all=%v: skipped = %+v", all, l.Skipped)
		}
	}
	// Not asked to group, a listing gives the discs and no playlist, written or not.
	l := collect(List([]string{root}, Options{Systems: systems.All()}))
	if got := pathsOf(l, root); len(got) != 4 || slices.Contains(got, "Killer7 (Europe).m3u") {
		t.Errorf("without grouping, the playlist written: %v", got)
	}
}

func TestListADiscGivenAloneGivesItsSetOnce(t *testing.T) {
	root := setTree(t)
	disc := func(n string) string { return filepath.Join(root, "Killer7 (Europe) (Disc "+n+").iso") }
	opts := Options{Systems: systems.All(), GroupDiscs: true}
	for name, roots := range map[string][]string{
		"one disc":                    {disc("2")},
		"both":                        {disc("1"), disc("2")},
		"both, another game between":  {disc("1"), filepath.Join(root, "sub", "Other (USA).iso"), disc("2")},
		"a disc and then its folder":  {disc("2"), root},
		"the set's own path, and one": {filepath.Join(root, "Killer7 (Europe).m3u"), disc("1")},
		"a disc, then the set's path": {disc("2"), filepath.Join(root, "Killer7 (Europe).m3u")},
	} {
		l := collect(List(roots, opts))
		sets := 0
		for _, g := range l.Games {
			if g.Path == filepath.Join(root, "Killer7 (Europe).m3u") {
				sets++
			}
			if len(g.Discs) == 0 && g.Identity == "gc:GK7P08" {
				t.Errorf("%s: the disc %s listed beside its set", name, g.Path)
			}
		}
		if sets != 1 {
			t.Errorf("%s: the set listed %d times: %v", name, sets, pathsOf(l, root))
		}
	}
}

func TestListLeavesDiscsThatMakeNoSetAsGames(t *testing.T) {
	root := tree(t, map[string][]byte{
		"Game (Disc 1).iso": gcDisc("GAAE01", 1),
		"Game (Disc 3).iso": gcDisc("GAAE01", 3),
	})
	l := collect(List([]string{root}, Options{Systems: systems.All(), GroupDiscs: true}))
	if len(l.Games) != 2 || len(l.Games[0].Discs) != 0 {
		t.Errorf("games = %+v, want the two discs", l.Games)
	}
}
