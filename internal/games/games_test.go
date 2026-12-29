package games

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"iter"
	"os"
	"path/filepath"
	"reflect"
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

// listing is what a listing yielded, its items split by what they are.
type listing struct {
	Games   []Game
	Skipped []Skipped
}

func collect(items iter.Seq[Listed[Game]]) listing {
	var l listing
	for it := range items {
		if it.Skipped != nil {
			l.Skipped = append(l.Skipped, *it.Skipped)
		} else {
			l.Games = append(l.Games, it.Found)
		}
	}
	return l
}

func candidates(dir string, opts Options) []Candidate {
	var out []Candidate
	for it := range Candidates([]string{dir}, opts) {
		out = append(out, it.Found)
	}
	return out
}

func list(t *testing.T, dir string, recursive bool) listing {
	t.Helper()
	return collect(List([]string{dir}, Options{Recursive: recursive, Systems: systems.All()}))
}

func titlesOf(l listing) []string {
	out := make([]string, 0, len(l.Games))
	for _, g := range l.Games {
		out = append(out, g.Title)
	}
	return out
}

func TestListGivesEveryFileAsAnItemWithItsKindInWalkOrder(t *testing.T) {
	root := tree(t, map[string][]byte{
		"Mario Kart 8 Deluxe (Europe).nsp":           systemstest.SwitchGame(mk8),
		"updates/MK8D v3.0.nsp":                      systemstest.SwitchGame("0100152000022800"),
		"dlc/MK8D Booster Course Pass.nsp":           systemstest.SwitchGame("0100152000023001"),
		"Orphan DLC [0100AAAA00001001].nsp":          systemstest.NSP("x.nca"),
		"Super Mario Odyssey [0100000000010000].xci": systemstest.XCI(),
		"readme.txt":  []byte("hi"),
		".hidden.nsp": systemstest.SwitchGame(mk8),
	})
	l := collect(List([]string{root}, Options{Recursive: true, Systems: systems.All(), All: true}))

	type item struct {
		name string
		kind systems.Kind
		base string
	}
	want := []item{
		{"Mario Kart 8 Deluxe (Europe).nsp", systems.KindGame, ""},
		{"Orphan DLC [0100AAAA00001001].nsp", systems.KindDLC, "switch:0100AAAA00000000"},
		{"Super Mario Odyssey [0100000000010000].xci", systems.KindGame, ""},
		{"MK8D Booster Course Pass.nsp", systems.KindDLC, "switch:" + mk8},
		{"MK8D v3.0.nsp", systems.KindUpdate, "switch:" + mk8},
	}
	got := make([]item, len(l.Games))
	for i, g := range l.Games {
		got[i] = item{filepath.Base(g.Path), g.Kind, g.Base}
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if want := []Skipped{{filepath.Join(root, "readme.txt"), SkipReasonUnknown}}; !slices.Equal(l.Skipped, want) {
		t.Errorf("skipped %v, want %v", l.Skipped, want)
	}
}

func TestListLeavesOutFilesOfNoSystemWithoutAll(t *testing.T) {
	root := tree(t, map[string][]byte{"readme.txt": []byte("hi"), "A.nsp": systemstest.SwitchGame(mk8)})
	if l := list(t, root, true); len(l.Games) != 1 || len(l.Skipped) != 0 {
		t.Errorf("got %+v, want the game alone", l)
	}
}

func TestListGivesFilesOfNoSystemNameWithAllAsUnknown(t *testing.T) {
	root := tree(t, map[string][]byte{"readme.txt": []byte("hi"), "A.nsp": systemstest.SwitchGame(mk8)})
	l := collect(List([]string{root}, Options{Recursive: true, Systems: systems.All(), All: true}))
	want := []Skipped{{filepath.Join(root, "readme.txt"), SkipReasonUnknown}}
	if len(l.Games) != 1 || !slices.Equal(l.Skipped, want) {
		t.Errorf("got %+v, want the game, then readme.txt as unknown", l)
	}
}

func TestWalkLeavesOutFilesNoSystemMayTakeByName(t *testing.T) {
	root := tree(t, map[string][]byte{
		"readme.txt": nil, "A.nsp": nil, "B.zip": nil, "sub/data.bin.bak": nil, "sub/C.chd": nil,
	})
	var got []string
	for e := range files([]string{root}, Options{Recursive: true, Systems: systems.All()}) {
		got = append(got, filepath.Base(e.path))
	}
	if want := []string{"A.nsp", "B.zip", "C.chd"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestListGoesOnPastAnUnreadableFolder(t *testing.T) {
	root := tree(t, map[string][]byte{"A/B.nsp": nil, "C.nsp": systemstest.SwitchGame(mk8)})
	locked := tree(t, nil)
	for _, dir := range []string{filepath.Join(root, "A"), locked} {
		if err := os.Chmod(dir, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	}
	if _, err := os.ReadDir(locked); err == nil {
		t.Skip("permissions not enforced (root)")
	}
	l := collect(List([]string{root, locked}, Options{Recursive: true, Systems: systems.All()}))
	if want := []Skipped{{locked, SkipReasonUnreadable}}; len(l.Games) != 1 || !slices.Equal(l.Skipped, want) {
		t.Errorf("got %+v, want C, then %s unreadable", l, locked)
	}
}

func TestListTellsScanningTheFoldersItWalks(t *testing.T) {
	root := tree(t, map[string][]byte{"a/x.dat": nil, "a/y.dat": nil, "b/c/z.dat": nil})
	var dirs []string
	opts := Options{Recursive: true, Systems: systems.All(), Scanning: func(dir string) {
		if len(dirs) == 0 || dirs[len(dirs)-1] != dir {
			dirs = append(dirs, dir)
		}
	}}
	for range List([]string{root}, opts) {
	}
	rel := func(p ...string) string { return filepath.Join(append([]string{root}, p...)...) }
	if want := []string{root, rel("a"), root, rel("b"), rel("b", "c")}; !slices.Equal(dirs, want) {
		t.Errorf("got %v, want %v", dirs, want)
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

func TestListSeveralPathsGoesOnPastAMissingOne(t *testing.T) {
	a := tree(t, map[string][]byte{"A.nsp": systemstest.SwitchGame("0100000000010000")})
	b := tree(t, map[string][]byte{"B.nsp": systemstest.SwitchGame("0100000000020000"), "C.nsp": nil})
	if err := os.Chmod(filepath.Join(b, "C.nsp"), 0); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(t.TempDir(), "gone")
	roots := []string{a, gone, filepath.Join(b, "B.nsp"), b} // B twice: as a file given and found in b
	for _, recursive := range []bool{false, true} {
		var got []string
		for it := range List(roots, Options{Recursive: recursive, Systems: systems.All()}) {
			if it.Skipped != nil {
				got = append(got, string(it.Skipped.Reason)+" "+it.Skipped.Path)
				continue
			}
			got = append(got, string(it.Found.Kind)+" "+it.Found.Path)
		}
		want := []string{
			"game " + filepath.Join(a, "A.nsp"), "missing " + gone, "game " + filepath.Join(b, "B.nsp"),
			"unreadable " + filepath.Join(b, "C.nsp"), // listed without --all: it may be a game
		}
		if !slices.Equal(got, want) {
			t.Errorf("recursive %v: got %q, want %q", recursive, got, want)
		}
	}
	var got []Listed[Candidate]
	for it := range Candidates([]string{gone, a}, Options{Systems: systems.All()}) {
		got = append(got, it)
	}
	if len(got) != 2 || got[0].Skipped == nil || *got[0].Skipped != (Skipped{gone, SkipReasonMissing}) ||
		got[1].Found.Path != filepath.Join(a, "A.nsp") {
		t.Errorf("candidates %+v, want the missing path, then A", got)
	}
}

func TestListStopsWhenTheCallerDoes(t *testing.T) {
	files := map[string][]byte{}
	for i := range 100 {
		files[fmt.Sprintf("sub%d/G%03d.nsp", i%7, i)] = systemstest.SwitchGame(mk8)
	}
	root := tree(t, files)
	walked := 0
	for range walkAll(root) {
		if walked++; walked == 3 {
			break
		}
	}
	n := 0
	for range List([]string{root}, Options{Recursive: true, Systems: systems.All()}) {
		if n++; n == 3 {
			break
		}
	}
	if walked != 3 || n != 3 {
		t.Errorf("walked %d, listed %d; want 3 each", walked, n)
	}
}

func TestListStopsWhenDoneEvenWhereNoItemComes(t *testing.T) {
	files := map[string][]byte{"A.nsp": systemstest.SwitchGame(mk8), "Z.nsp": systemstest.SwitchGame(mk8)}
	for i := range 500 {
		files[fmt.Sprintf("Dump/%03d.dat", i)] = nil // a folder of files no system takes: nothing for the caller
	}
	root := tree(t, files)
	for _, candidates := range []bool{false, true} {
		done := make(chan struct{})
		scanned := 0
		opts := Options{Recursive: true, Systems: systems.All(), Done: done, Scanning: func(string) {
			if scanned++; scanned == 10 {
				close(done) // inside Dump/
			}
		}}
		var got []string
		if candidates {
			for it := range Candidates([]string{root}, opts) {
				got = append(got, it.Found.Path)
			}
		} else {
			for it := range List([]string{root}, opts) {
				got = append(got, it.Found.Path)
			}
		}
		// The walk stops at the next entry: Z.nsp, after Dump/, is never found.
		if scanned != 10 || !slices.Equal(got, []string{filepath.Join(root, "A.nsp")}) {
			t.Errorf("candidates %v: scanned %d entries, got %v; want 10, then A alone", candidates, scanned, got)
		}
	}
}

// walkAll walks root recursively among every system, every file found.
func walkAll(root string) iter.Seq[entry] {
	return files([]string{root}, Options{Recursive: true, Systems: systems.All(), All: true})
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

// folders is a system whose games are folders marked by GAME/ID.TXT, holding their ID: "?" is a folder it refuses,
// "!" one it cannot read.
type folders struct{}

func (folders) ID() systems.ID       { return "folders" }
func (folders) Extensions() []string { return []string{".folder"} }
func (folders) Markers() []string    { return []string{"GAME/ID.TXT"} }

func (folders) Match(r io.ReaderAt, size int64, path string) (systems.File, bool, error) {
	b := make([]byte, size)
	if _, err := r.ReadAt(b, 0); err != nil && !errors.Is(err, io.EOF) {
		return systems.File{}, false, err
	}
	switch id := string(b); id {
	case "?":
		return systems.File{}, false, nil
	case "!":
		return systems.File{}, false, errs.New(errs.CodeInternal, nil, "broken")
	default:
		return systems.File{Path: path, System: "folders", Kind: systems.KindGame, Identity: "folders:" + id}, true, nil
	}
}

func TestListGivesAGameFolderAsOneGameWithoutWalkingIntoIt(t *testing.T) {
	root := tree(t, map[string][]byte{
		"Blur/GAME/ID.TXT":                    []byte("BLUS30187"),
		"Blur/PS3_GAME/USRDIR/game.nsp":       systemstest.SwitchGame(mk8), // a game's file, not a game
		"PS3/LittleBigPlanet/game/id.txt":     []byte("BCES00141"),         // a copy from exFAT: another case
		"PS3/Patch/GAME/ID.TXT":               []byte("?"),
		"PS3/Patch/PS3_GAME/USRDIR/game.nsp":  systemstest.SwitchGame(mk8),
		"PS3/Broken/GAME/ID.TXT":              []byte("!"),
		"PS3/Broken/PS3_GAME/USRDIR/game.nsp": systemstest.SwitchGame(mk8),
		"Photos/holiday.jpg":                  []byte("jpeg"),
	})
	among := []systems.System{systems.Switch{}, folders{}}
	for recursive, want := range map[bool][]string{
		false: {filepath.Join(root, "Blur")},
		true:  {filepath.Join(root, "Blur"), filepath.Join(root, "PS3/LittleBigPlanet")},
	} {
		l := collect(List([]string{root}, Options{Recursive: recursive, Systems: among, All: true}))
		var got []string
		for _, g := range l.Games {
			got = append(got, g.Path)
		}
		if !slices.Equal(got, want) {
			t.Errorf("recursive %v: got %v, want %v", recursive, got, want)
		}
		if !recursive {
			continue
		}
		for _, sk := range []Skipped{{Path: filepath.Join(root, "PS3/Patch"), Reason: SkipReasonUnknown},
			{Path: filepath.Join(root, "PS3/Broken"), Reason: SkipReasonUnreadable}} {
			if !slices.Contains(l.Skipped, sk) {
				t.Errorf("want %+v skipped, not walked into: %+v", sk, l.Skipped)
			}
		}
	}
}

func TestCandidatesListAGameFolderOnce(t *testing.T) {
	root := tree(t, map[string][]byte{
		"Blur (Europe)/GAME/ID.TXT":              []byte("?"), // by name nothing is read: a candidate all the same
		"Blur (Europe)/PS3_GAME/USRDIR/game.nsp": nil,
	})
	got := candidates(root, Options{Recursive: true, Systems: []systems.System{systems.Switch{}, folders{}}})
	want := []Candidate{{filepath.Join(root, "Blur (Europe)"), "Blur", []systems.ID{"folders"}, systems.KindGame, "", nil}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v; want %+v", got, want)
	}
}

func TestListTheRootWhenItIsAGameFolderAndTheGameFoldersInIt(t *testing.T) {
	root := tree(t, map[string][]byte{
		"GAME/ID.TXT":                 []byte("BLUS30187"),         // a dump unpacked straight into the system's folder
		"PS3_GAME/game.nsp":           systemstest.SwitchGame(mk8), // its own file, not a game
		"LittleBigPlanet/GAME/ID.TXT": []byte("BCES00141"),         // other games next to its files
	})
	among := []systems.System{systems.Switch{}, folders{}}
	want := []string{root, filepath.Join(root, "LittleBigPlanet")}
	for _, recursive := range []bool{false, true} {
		l := collect(List([]string{root}, Options{Recursive: recursive, Systems: among, All: true}))
		var got []string
		for _, g := range l.Games {
			got = append(got, g.Path)
		}
		if !slices.Equal(got, want) || len(l.Skipped) != 0 {
			t.Errorf("List recursive %v: got %v, skipped %v; want %v", recursive, got, l.Skipped, want)
		}
		c := candidates(root, Options{Recursive: recursive, Systems: among})
		if len(c) != 2 || c[0].Path != root {
			t.Errorf("Candidates recursive %v: got %+v; want %v", recursive, c, want)
		}
	}
}

func TestOfAFolderIsItsTreeSize(t *testing.T) {
	root := tree(t, map[string][]byte{"GAME/ID.TXT": []byte("BLUS30187"), "PS3_GAME/USRDIR/a.pak": make([]byte, 1000)})
	f, err := systems.Recognise([]systems.System{folders{}}, root)
	if err != nil {
		t.Fatal(err)
	}
	if g := Of(f, []systems.System{folders{}}); !slices.Equal(g.Files, []string{root}) || g.Size != 1009 ||
		!slices.Equal(g.Systems, []systems.ID{"folders"}) {
		t.Errorf("got files %v, size %d, systems %v; want [root], 1009, [folders]", g.Files, g.Size, g.Systems)
	}
}

func TestCandidatesListByNameWithoutReadingContent(t *testing.T) {
	dir := tree(t, map[string][]byte{
		"b/Patapon (Europe).chd": []byte("not a chd"), // content is never read
		"a.nsp":                  nil,
		"notes.txt":              nil,
	})
	got := candidates(dir, Options{Recursive: true, Systems: systems.All()})
	want := []Candidate{
		{filepath.Join(dir, "a.nsp"), "a", []systems.ID{systems.SwitchID}, systems.KindGame, "", nil},
		{filepath.Join(dir, "b/Patapon (Europe).chd"), "Patapon",
			[]systems.ID{systems.PS2ID, systems.PSPID, systems.PSXID, systems.SegaCDID, systems.SaturnID, systems.DreamcastID, systems.XboxID},
			systems.KindGame, "", nil},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v; want %+v", got, want)
	}
}

func TestCandidatesTellASwitchKindByName(t *testing.T) {
	dir := tree(t, map[string][]byte{
		"MK8D [0100152000022800][v65536].nsp": nil,
		"Pass [0100152000023001][v0].nsp":     nil,
		"MK8D [0100152000022000][v0].nsp":     nil,
		"MK8D.nsp":                            nil,
	})
	got := candidates(dir, Options{Systems: systems.All()}) // every kind by default
	base := "switch:" + mk8
	want := map[string][2]string{
		"MK8D [0100152000022800][v65536].nsp": {string(systems.KindUpdate), base},
		"Pass [0100152000023001][v0].nsp":     {string(systems.KindDLC), base},
		"MK8D [0100152000022000][v0].nsp":     {string(systems.KindGame), ""},
		"MK8D.nsp":                            {string(systems.KindGame), ""},
	}
	for _, c := range got {
		if w := want[filepath.Base(c.Path)]; string(c.Kind) != w[0] || c.Base != w[1] {
			t.Errorf("%s: got kind %q, base %q; want %q, %q", c.Path, c.Kind, c.Base, w[0], w[1])
		}
	}
	if len(got) != len(want) {
		t.Errorf("got %d candidates, want %d", len(got), len(want))
	}
	games := candidates(dir, Options{Systems: systems.All(), Kinds: []systems.Kind{systems.KindGame}})
	if len(games) != 2 || games[0].Kind != systems.KindGame || games[1].Kind != systems.KindGame {
		t.Errorf("--kind game got %+v; want the two games alone", games)
	}
}

// extrasTree holds a game, its update and DLC, and an update whose game is not there. Their title IDs are in their
// names only, as an NSP without ticket nor plain metadata read without keys.
func extrasTree(t *testing.T) string {
	t.Helper()
	return tree(t, map[string][]byte{
		"MK8D [0100152000022000][v0].nsp":       systemstest.SwitchGame(mk8),
		"MK8D [0100152000022800][v393216].nsp":  systemstest.NSP("x.nca"),
		"Booster [0100152000023001].nsp":        systemstest.NSP("x.nca"),
		"Orphan [0100AAAA00000800][v65536].nsp": systemstest.NSP("x.nca"),
	})
}

func listKinds(t *testing.T, dir string, kinds ...systems.Kind) listing {
	t.Helper()
	return collect(List([]string{dir}, Options{Systems: systems.All(), Kinds: kinds}))
}

func TestListGivesEveryKindByDefault(t *testing.T) {
	l := listKinds(t, extrasTree(t))
	kinds := make([]systems.Kind, 0, len(l.Games))
	for _, g := range l.Games {
		kinds = append(kinds, g.Kind)
	}
	want := []systems.Kind{systems.KindDLC, systems.KindGame, systems.KindUpdate, systems.KindUpdate}
	if !slices.Equal(kinds, want) || len(l.Skipped) != 0 {
		t.Errorf("got kinds %v, skipped %v; want %v, none skipped", kinds, l.Skipped, want)
	}
}

func TestListKindsAskedForAreItemsOfTheirOwn(t *testing.T) {
	dir := extrasTree(t)
	l := listKinds(t, dir, systems.KindUpdate, systems.KindDLC)
	type item struct {
		name, identity, base string
		kind                 systems.Kind
		version              int // -1: none
	}
	want := []item{
		{"Booster [0100152000023001].nsp", "switch:0100152000023001", "switch:" + mk8, systems.KindDLC, -1},
		{"MK8D [0100152000022800][v393216].nsp", "switch:0100152000022800", "switch:" + mk8, systems.KindUpdate, 393216},
		{"Orphan [0100AAAA00000800][v65536].nsp", "switch:0100AAAA00000800", "switch:0100AAAA00000000",
			systems.KindUpdate, 65536},
	}
	got := make([]item, len(l.Games))
	for i, g := range l.Games {
		v := -1
		if g.Version != nil {
			v = *g.Version
		}
		got[i] = item{filepath.Base(g.Path), g.Identity, g.Base, g.Kind, v}
		if len(g.Files) != 1 || g.Size == 0 {
			t.Errorf("%s: files %v, size %d; want its own file and size", g.Path, g.Files, g.Size)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if len(l.Skipped) != 0 {
		t.Errorf("skipped %+v, want none: the orphan update is listed", l.Skipped)
	}
}

func TestListOnlyTheKindsAskedFor(t *testing.T) {
	l := listKinds(t, extrasTree(t), systems.KindGame, systems.KindUpdate)
	kinds := make([]systems.Kind, 0, len(l.Games))
	for _, g := range l.Games {
		kinds = append(kinds, g.Kind)
	}
	if !slices.Equal(kinds, []systems.Kind{systems.KindGame, systems.KindUpdate, systems.KindUpdate}) {
		t.Errorf("got kinds %v, want the game and both updates", kinds)
	}
}

func TestCandidatesScreensZips(t *testing.T) {
	dir := tree(t, map[string][]byte{
		"Mario Kart DS.zip": systemstest.Zip(map[string]string{
			"Mario Kart DS (Europe).nds": string(systemstest.NDSHeader("AMCP", "MARIOKARTDS", 0)),
		}),
		"Firmware.zip":   systemstest.Zip(map[string]string{"a.nca": "x", "b.nca": "y"}),
		"Nintendogs.nds": systemstest.NDSHeader("ADGP", "NINTENDOGS", 0),
	})
	opts := Options{Systems: systems.All()}
	want := []Candidate{
		{filepath.Join(dir, "Mario Kart DS.zip"), "Mario Kart DS", []systems.ID{systems.NDSID}, systems.KindGame, "", nil},
		{filepath.Join(dir, "Nintendogs.nds"), "Nintendogs", []systems.ID{systems.NDSID}, systems.KindGame, "", nil},
	}
	for range 2 {
		if got := candidates(dir, opts); !reflect.DeepEqual(got, want) {
			t.Errorf("got %+v; want %+v", got, want)
		}
	}
}

// psxBinCue is a PlayStation BIN/CUE: g.cue naming tracks (g.bin holds the disc), as a tree's files.
func psxBinCue(tracks ...string) map[string][]byte {
	var sheet bytes.Buffer
	for i, track := range tracks {
		mode := "MODE2/2352"
		if i > 0 {
			mode = "AUDIO"
		}
		fmt.Fprintf(&sheet, "FILE %q BINARY\n  TRACK %02d %s\n    INDEX 01 00:00:00\n", track, i+1, mode)
	}
	return map[string][]byte{"g.cue": sheet.Bytes(), "g.bin": systemstest.RawBin(systemstest.PSXDisc("SCES_003.44"))}
}

func TestListGivesAGamesFilesAndSize(t *testing.T) {
	files := psxBinCue("g.bin")
	files["g.sbi"], files["other.sbi"] = []byte("SBI"), []byte("SBI")
	dir := tree(t, files)
	l := collect(List([]string{dir}, Options{Systems: systems.All(), All: true}))
	if len(l.Games) != 1 {
		t.Fatalf("got %+v", l)
	}
	g := l.Games[0]
	want := []string{filepath.Join(dir, "g.cue"), filepath.Join(dir, "g.bin"), filepath.Join(dir, "g.sbi")}
	size := int64(len(files["g.cue"]) + len(files["g.bin"]) + 3)
	// Systems are what the name allows: every system reading cue sheets.
	wantSystems := []systems.ID{systems.PSXID, systems.SegaCDID, systems.SaturnID, systems.DreamcastID}
	if !slices.Equal(g.Files, want) || g.Size != size || !slices.Equal(g.Systems, wantSystems) {
		t.Errorf("got files %v, size %d, systems %v; want %v, %d, %v", g.Files, g.Size, g.Systems, want, size,
			wantSystems)
	}
	if want := []Skipped{{Path: filepath.Join(dir, "other.sbi"), Reason: SkipReasonUnknown}}; !slices.Equal(l.Skipped, want) {
		t.Errorf("skipped %+v, want only %+v: a game's own files, even the .bin before its .cue, are not", l.Skipped,
			want)
	}
}

func TestListLeavesOutATrackThatIsMissing(t *testing.T) {
	dir := tree(t, psxBinCue("g.bin", "g2.bin"))
	l := list(t, dir, false)
	if len(l.Games) != 1 {
		t.Fatalf("got %+v", l)
	}
	if want := []string{filepath.Join(dir, "g.cue"), filepath.Join(dir, "g.bin")}; !slices.Equal(l.Games[0].Files, want) {
		t.Errorf("files %v, want %v", l.Games[0].Files, want)
	}
}

func TestListTitlesAGameByWhatItSays(t *testing.T) {
	root := tree(t, map[string][]byte{"BLUS30187.iso": systemstest.PS3Disc("BLUS30187", "Blur")})
	l := collect(List([]string{root}, Options{Systems: []systems.System{systems.PS3{}}}))
	if !slices.Equal(titlesOf(l), []string{"Blur"}) {
		t.Errorf("got %v; want the PARAM.SFO's title, not the file name", titlesOf(l))
	}
}
