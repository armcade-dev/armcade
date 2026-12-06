package games

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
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
	out := make([]string, 0, len(l.Games))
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
	if mk.Identity != "switch:"+mk8 || mk.System != "switch" || mk.Kind != systems.KindGame || mk.Base != "" ||
		!slices.Equal(mk.Extras, wantExtras) {
		t.Errorf("got %+v, want identity, system and extras %v", mk, wantExtras)
	}
	wantSkipped := []Skipped{
		{Path: filepath.Join(root, "readme.txt"), Reason: SkipReasonUnknown},
		{Path: filepath.Join(root, "Orphan DLC [0100AAAA00001001].nsp"), Reason: SkipReasonNoBaseGame,
			Kind: systems.KindDLC, Base: "switch:0100AAAA00000000"},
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
	if errs.CodeOf(err) != errs.CodeNotFound {
		t.Errorf("got %v, want %s", err, errs.CodeNotFound)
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
	got, err := Candidates(root, Options{Recursive: true, Systems: []systems.System{systems.Switch{}, folders{}}})
	want := []Candidate{{filepath.Join(root, "Blur (Europe)"), "Blur", []systems.ID{"folders"}, systems.KindGame, "", nil}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v; want %+v", got, err, want)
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
		l, err := List(root, Options{Recursive: recursive, Systems: among})
		var got []string
		for _, g := range l.Games {
			got = append(got, g.Path)
		}
		if err != nil || !slices.Equal(got, want) || len(l.Skipped) != 0 {
			t.Errorf("List recursive %v: got %v, skipped %v, %v; want %v", recursive, got, l.Skipped, err, want)
		}
		c, err := Candidates(root, Options{Recursive: recursive, Systems: among})
		if err != nil || len(c) != 2 || c[0].Path != root {
			t.Errorf("Candidates recursive %v: got %+v, %v; want %v", recursive, c, err, want)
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
	got, err := Candidates(dir, Options{Recursive: true, Systems: systems.All()})
	want := []Candidate{
		{filepath.Join(dir, "a.nsp"), "a", []systems.ID{systems.SwitchID}, systems.KindGame, "", nil},
		{filepath.Join(dir, "b/Patapon (Europe).chd"), "Patapon",
			[]systems.ID{systems.PS2ID, systems.PSPID, systems.PSXID, systems.SegaCDID, systems.DreamcastID}, systems.KindGame, "", nil},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v; want %+v", got, err, want)
	}
}

func TestCandidatesTellASwitchKindByName(t *testing.T) {
	dir := tree(t, map[string][]byte{
		"MK8D [0100152000022800][v65536].nsp": nil,
		"Pass [0100152000023001][v0].nsp":     nil,
		"MK8D [0100152000022000][v0].nsp":     nil,
		"MK8D.nsp":                            nil,
	})
	all := []systems.Kind{systems.KindGame, systems.KindUpdate, systems.KindDLC}
	got, err := Candidates(dir, Options{Systems: systems.All(), Kinds: all})
	if err != nil {
		t.Fatal(err)
	}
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
	games, err := Candidates(dir, Options{Systems: systems.All()})
	if err != nil || len(games) != 2 || games[0].Kind != systems.KindGame || games[1].Kind != systems.KindGame {
		t.Errorf("by default got %+v, %v; want the two games alone", games, err)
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

func listKinds(t *testing.T, dir string, kinds ...systems.Kind) Listing {
	t.Helper()
	l, err := List(dir, Options{Systems: systems.All(), Kinds: kinds})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestListByDefaultGroupsExtrasUnderTheirGame(t *testing.T) {
	dir := extrasTree(t)
	l := listKinds(t, dir)
	if len(l.Games) != 1 || l.Games[0].Kind != systems.KindGame || len(l.Games[0].Extras) != 2 ||
		l.Games[0].Version != nil {
		t.Fatalf("got %+v, want the game alone, with its two extras and no version", l.Games)
	}
	want := []Skipped{{Path: filepath.Join(dir, "Orphan [0100AAAA00000800][v65536].nsp"),
		Reason: SkipReasonNoBaseGame, Kind: systems.KindUpdate, Base: "switch:0100AAAA00000000"}}
	if !slices.Equal(l.Skipped, want) {
		t.Errorf("skipped %+v, want %+v", l.Skipped, want)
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
		if len(g.Extras) != 0 || len(g.Files) != 1 || g.Size == 0 {
			t.Errorf("%s: extras %v, files %v, size %d; want no extras, its own file and size", g.Path, g.Extras,
				g.Files, g.Size)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if len(l.Skipped) != 0 {
		t.Errorf("skipped %+v, want none: the orphan update is listed", l.Skipped)
	}
}

func TestListAKindNotAskedForStaysWithItsGame(t *testing.T) {
	l := listKinds(t, extrasTree(t), systems.KindGame, systems.KindUpdate)
	kinds := make([]systems.Kind, 0, len(l.Games))
	for _, g := range l.Games {
		kinds = append(kinds, g.Kind)
		if g.Kind == systems.KindGame && (len(g.Extras) != 1 || !strings.Contains(g.Extras[0], "Booster")) {
			t.Errorf("game extras %v, want the DLC alone", g.Extras)
		}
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
		got, err := Candidates(dir, opts)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("got %+v, %v; want %+v", got, err, want)
		}
	}
}

func TestCandidatesOfAFolderWithoutGamesIsEmptyNotNil(t *testing.T) {
	got, err := Candidates(tree(t, map[string][]byte{"notes.txt": nil}), Options{Systems: systems.All()})
	if err != nil || got == nil || len(got) != 0 {
		t.Errorf("got %#v, %v; want an empty list", got, err)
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
	l, err := List(dir, Options{Systems: systems.All()})
	if err != nil || len(l.Games) != 1 {
		t.Fatalf("got %+v, %v", l, err)
	}
	g := l.Games[0]
	want := []string{filepath.Join(dir, "g.cue"), filepath.Join(dir, "g.bin"), filepath.Join(dir, "g.sbi")}
	size := int64(len(files["g.cue"]) + len(files["g.bin"]) + 3)
	// Systems are what the name allows: every system reading cue sheets.
	wantSystems := []systems.ID{systems.PSXID, systems.SegaCDID, systems.DreamcastID}
	if !slices.Equal(g.Files, want) || g.Size != size || !slices.Equal(g.Systems, wantSystems) {
		t.Errorf("got files %v, size %d, systems %v; want %v, %d, %v", g.Files, g.Size, g.Systems, want, size,
			wantSystems)
	}
	if want := []Skipped{{Path: filepath.Join(dir, "other.sbi"), Reason: SkipReasonUnknown}}; !slices.Equal(l.Skipped, want) {
		t.Errorf("skipped %+v, want only %+v: a game's own files are not skipped", l.Skipped, want)
	}
}

func TestListLeavesOutATrackThatIsMissing(t *testing.T) {
	dir := tree(t, psxBinCue("g.bin", "g2.bin"))
	l, err := List(dir, Options{Systems: systems.All()})
	if err != nil || len(l.Games) != 1 {
		t.Fatalf("got %+v, %v", l, err)
	}
	if want := []string{filepath.Join(dir, "g.cue"), filepath.Join(dir, "g.bin")}; !slices.Equal(l.Games[0].Files, want) {
		t.Errorf("files %v, want %v", l.Games[0].Files, want)
	}
}

func TestListTitlesAGameByWhatItSays(t *testing.T) {
	root := tree(t, map[string][]byte{"BLUS30187.iso": systemstest.PS3Disc("BLUS30187", "Blur")})
	l, err := List(root, Options{Systems: []systems.System{systems.PS3{}}})
	if err != nil || !slices.Equal(titlesOf(l), []string{"Blur"}) {
		t.Errorf("got %v, %v; want the PARAM.SFO's title, not the file name", titlesOf(l), err)
	}
}
