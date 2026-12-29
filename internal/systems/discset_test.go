package systems

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

// gcDisc is a GameCube disc of game id, the n-th of its game.
func gcDisc(id string, n int) []byte {
	d := systemstest.Disc(id, false)
	d[6] = byte(n - 1)
	return d
}

// discFolder writes files into a new folder and returns it.
func discFolder(t *testing.T, files map[string][]byte) string {
	t.Helper()
	dir := t.TempDir()
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	return dir
}

// killer7 are the two discs of a game, as Redump names them.
func killer7() map[string][]byte {
	return map[string][]byte{
		"Killer7 (Europe) (Disc 1).iso": gcDisc("GK7P08", 1),
		"Killer7 (Europe) (Disc 2).iso": gcDisc("GK7P08", 2),
	}
}

func discNames(set File) []string {
	names := make([]string, len(set.Discs))
	for i, d := range set.Discs {
		names[i] = filepath.Base(d.Path)
	}
	return names
}

func TestRecogniseSetFromTheDiscsNames(t *testing.T) {
	dir := discFolder(t, killer7())
	path := filepath.Join(dir, "Killer7 (Europe).m3u")
	set, err := Resolve(All(), path)
	if err != nil {
		t.Fatal(err)
	}
	if set.Path != path || set.System != GameCubeID || set.Identity != "gc:GK7P08" || set.Kind != KindGame {
		t.Errorf("set = %+v", set)
	}
	want := []string{"Killer7 (Europe) (Disc 1).iso", "Killer7 (Europe) (Disc 2).iso"}
	if got := discNames(set); !slices.Equal(got, want) {
		t.Errorf("discs = %v, want %v", got, want)
	}
	if want := []string{filepath.Join(dir, want[0]), filepath.Join(dir, want[1])}; !slices.Equal(set.Parts, want) {
		t.Errorf("parts = %v, want %v", set.Parts, want)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("recognising a set wrote its playlist")
	}
	// The path asked for in another case is the set's own.
	if again, err := Resolve(All(), filepath.Join(dir, "killer7 (EUROPE).M3U")); err != nil || again.Path != path {
		t.Errorf("another case: %q, %v; want %q", again.Path, err, path)
	}
}

func TestNoSetIsGameMissing(t *testing.T) {
	gc := gcDisc
	tests := map[string]map[string][]byte{
		"one disc":         {"Game (Disc 1).iso": gc("GAAE01", 1)},
		"disc 1 missing":   {"Game (Disc 2).iso": gc("GAAE01", 2), "Game (Disc 3).iso": gc("GAAE01", 3)},
		"a number skipped": {"Game (Disc 1).iso": gc("GAAE01", 1), "Game (Disc 3).iso": gc("GAAE01", 3)},
		"a number twice":   {"Game (Disc 1).iso": gc("GAAE01", 1), "Game (Disc 1).gcm": gc("GAAE01", 1)},
		"fewer than of":    {"Game (Disc 1 of 3).iso": gc("GAAE01", 1), "Game (Disc 2 of 3).iso": gc("GAAE01", 2)},
		"another game has the name": {"Game (Disc 1).iso": gc("GAAE01", 1), "Game (Disc 2).iso": gc("GAAE01", 2),
			"Game.iso": gc("GBBE01", 1)},
		"the disc says another number": {"Game (Disc 1).iso": gc("GAAE01", 1), "Game (Disc 2).iso": gc("GAAE01", 1)},
		"another game's disc":          {"Game (Disc 1).iso": gc("GAAE01", 1), "Game (Disc 2).iso": gc("GBBE01", 2)},
		"a system without sets": {"Game (Disc 1).iso": systemstest.Disc("RAAE01", true),
			"Game (Disc 2).iso": systemstest.Disc("RAAE01", true)},
		"not a disc": {"Game (Disc 1).iso": gc("GAAE01", 1), "Game (Disc 2).iso": []byte("no disc at all")},
	}
	for name, files := range tests {
		_, err := Resolve(All(), filepath.Join(discFolder(t, files), "Game.m3u"))
		if errs.CodeOf(err) != errs.CodeGameMissing {
			t.Errorf("%s: got %v, want game_missing", name, err)
		}
	}
	if _, err := Resolve(All(), filepath.Join(t.TempDir(), "gone", "Game.m3u")); errs.CodeOf(err) != errs.CodeGameMissing {
		t.Errorf("a folder that is not there: got %v, want game_missing", err)
	}
}

func TestSetsGroupWithoutCaseAndAcrossFormats(t *testing.T) {
	dir := discFolder(t, map[string][]byte{
		"Game (USA) (Disc 1).iso":    gcDisc("GAAE01", 1),
		"game (usa) (Disc 2).rvz":    systemstest.RVZ("RVZ\x01", gcDisc("GAAE01", 2)),
		"Game (Europe) (Disc 1).iso": gcDisc("GAAP01", 1), // another region: another game
	})
	set, err := Resolve(All(), filepath.Join(dir, "Game (USA).m3u"))
	if err != nil || len(set.Discs) != 2 {
		t.Fatalf("got %+v, %v; want a set of two discs", set, err)
	}
}

func TestAUsersPlaylistIsTheSetAsWritten(t *testing.T) {
	files := killer7()
	files["Other.iso"] = gcDisc("GK7P08", 1)
	// Windows line ends, a byte order mark, comments and a blank line; names in another case; the discs backwards.
	files["Killer7.m3u"] = []byte("\uFEFF#EXTM3U\r\n\r\nkiller7 (europe) (disc 2).ISO\r\nKiller7 (Europe) (Disc 1).iso\r\n")
	dir := discFolder(t, files)
	path := filepath.Join(dir, "Killer7.m3u")
	set, err := Resolve(All(), path)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Killer7 (Europe) (Disc 2).iso", "Killer7 (Europe) (Disc 1).iso"}
	if got := discNames(set); set.Path != path || !slices.Equal(got, want) {
		t.Errorf("set %q of %v, want %q of %v", set.Path, got, path, want)
	}
	// Its discs are its own: they make no set under the name armcade would give it.
	if _, err := Resolve(All(), filepath.Join(dir, "Killer7 (Europe).m3u")); errs.CodeOf(err) != errs.CodeGameMissing {
		t.Errorf("the discs of a user's playlist made another set: %v", err)
	}
	if sets := FolderSets(All(), dir, mustRecognise(t, dir, "Killer7 (Europe) (Disc 1).iso")); len(sets) != 1 ||
		sets[0].Path != path {
		t.Errorf("FolderSets = %+v, want the user's set alone", sets)
	}
	if err := WriteSet(set); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(path); string(after) != string(files["Killer7.m3u"]) {
		t.Errorf("a user's playlist was rewritten: %q", after)
	}
}

func TestAUsersPlaylistThatIsNoSetIsUnknown(t *testing.T) {
	for name, content := range map[string]string{
		"a file that is not there": "Killer7 (Europe) (Disc 1).iso\nKiller7 (Europe) (Disc 3).iso\n",
		"a path":                   "sub/Killer7 (Europe) (Disc 1).iso\n",
		"a disc twice":             "Killer7 (Europe) (Disc 1).iso\nKiller7 (Europe) (Disc 1).iso\n",
		"nothing":                  "#EXTM3U\n",
		"itself":                   "Mine.m3u\n",
	} {
		files := killer7()
		files["Mine.m3u"] = []byte(content)
		if _, err := Resolve(All(), filepath.Join(discFolder(t, files), "Mine.m3u")); errs.CodeOf(err) != errs.CodeGameUnknown {
			t.Errorf("%s: got %v, want game_unknown", name, err)
		}
	}
}

func mustRecognise(t *testing.T, dir string, names ...string) []File {
	t.Helper()
	found := make([]File, len(names))
	for i, name := range names {
		f, err := Recognise(All(), filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		found[i] = f
	}
	return found
}

func TestFolderSetsOfTheGamesFound(t *testing.T) {
	files := killer7()
	files["Alone (USA).iso"] = gcDisc("GAAE01", 1)
	files["Wii (Disc 1).iso"] = systemstest.Disc("RAAE01", true)
	files["Wii (Disc 2).iso"] = systemstest.Disc("RAAE01", true)
	dir := discFolder(t, files)
	// One disc found is enough: the other is read from the folder. Both found give the set once.
	for _, found := range [][]string{
		{"Killer7 (Europe) (Disc 2).iso"},
		{"Alone (USA).iso", "Killer7 (Europe) (Disc 1).iso", "Killer7 (Europe) (Disc 2).iso", "Wii (Disc 1).iso"},
	} {
		sets := FolderSets(All(), dir, mustRecognise(t, dir, found...))
		if len(sets) != 1 || sets[0].Path != filepath.Join(dir, "Killer7 (Europe).m3u") || len(sets[0].Discs) != 2 {
			t.Errorf("found %v: sets = %+v, want Killer7's alone", found, sets)
		}
	}
}

func TestWriteSetAndTidySets(t *testing.T) {
	dir := discFolder(t, killer7())
	path := filepath.Join(dir, "Killer7 (Europe).m3u")
	set, err := Resolve(All(), path)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteSet(set); err != nil {
		t.Fatal(err)
	}
	want := setHeader + "\nKiller7 (Europe) (Disc 1).iso\nKiller7 (Europe) (Disc 2).iso\n"
	if got, _ := os.ReadFile(path); string(got) != want {
		t.Fatalf("playlist = %q, want %q", got, want)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 3 {
		t.Errorf("the folder holds %d entries, want the discs and the playlist", len(entries))
	}
	// Written, it is the same set, and its file is not written again.
	before, _ := os.Stat(path)
	if again, err := Resolve(All(), path); err != nil || len(again.Discs) != 2 || WriteSet(again) != nil {
		t.Fatalf("the written set: %+v, %v", again, err)
	}
	if after, _ := os.Stat(path); !os.SameFile(before, after) {
		t.Error("an unchanged playlist was written again")
	}

	// A third disc arrives: the playlist follows. A disc goes: so does the playlist, a set no more.
	third := filepath.Join(dir, "Killer7 (Europe) (Disc 3).iso")
	if err := os.WriteFile(third, gcDisc("GK7P08", 3), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := TidySets(All(), dir); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); !strings.HasSuffix(string(got), "(Disc 3).iso\n") {
		t.Errorf("after a third disc: %q", got)
	}
	for _, n := range []string{"2", "3"} {
		if err := os.Remove(filepath.Join(dir, "Killer7 (Europe) (Disc "+n+").iso")); err != nil {
			t.Fatal(err)
		}
	}
	if err := TidySets(All(), dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the playlist of a set that is no more was left")
	}
}

func TestAFolderThatCannotBeWrittenHasOnlyThePlaylistsThere(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes anywhere")
	}
	dir := discFolder(t, killer7())
	path := filepath.Join(dir, "Killer7 (Europe).m3u")
	set, err := Resolve(All(), path)
	if err != nil {
		t.Fatal(err)
	}
	readOnly := func(yes bool) {
		mode := os.FileMode(0o700)
		if yes {
			mode = 0o500
		}
		if err := os.Chmod(dir, mode); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { readOnly(false) })

	readOnly(true)
	if _, err := Resolve(All(), path); errs.CodeOf(err) != errs.CodeGameMissing {
		t.Errorf("no playlist, read-only: got %v, want game_missing", err)
	}
	readOnly(false)
	if err := WriteSet(set); err != nil {
		t.Fatal(err)
	}
	readOnly(true)
	if got, err := Resolve(All(), path); err != nil || len(got.Discs) != 2 {
		t.Errorf("a playlist there, read-only: got %+v, %v; want the set", got, err)
	}
}

func TestWriteSetLeavesAPlaylistNamingTheSameDiscs(t *testing.T) {
	dir := discFolder(t, map[string][]byte{
		"Killer7 (Europe) (Disc 1).iso": gcDisc("GK7P08", 1),
		"Killer7 (Europe) (Disc 2).iso": gcDisc("GK7P08", 2),
	})
	path := filepath.Join(dir, "Killer7 (Europe).m3u")
	old := "# armcade: an older version's line\r\nKiller7 (Europe) (Disc 1).iso\r\nKiller7 (Europe) (Disc 2).iso\r\n"
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	set, err := Resolve(All(), path)
	if err != nil || WriteSet(set) != nil {
		t.Fatalf("%+v, %v", set, err)
	}
	if got, _ := os.ReadFile(path); string(got) != old {
		t.Errorf("rewritten as %q", got)
	}
}

func TestAUsersPlaylistOfSeveralGamesIsNoSet(t *testing.T) {
	dir := discFolder(t, map[string][]byte{
		"Melee.iso": gcDisc("GALE01", 1),
		"Luigi.iso": gcDisc("GLMP01", 1),
		"Best.m3u":  []byte("Melee.iso\nLuigi.iso\n"),
	})
	if _, err := Resolve(All(), filepath.Join(dir, "Best.m3u")); errs.CodeOf(err) != errs.CodeGameUnknown {
		t.Errorf("got %v, want game_unknown", err)
	}
}

func TestPlayStationDiscsWithASerialEachAreOneSet(t *testing.T) {
	dir := discFolder(t, map[string][]byte{
		"Chrono Cross (USA) (Disc 1).iso": systemstest.PSXDisc("SLUS_010.41"),
		"Chrono Cross (USA) (Disc 2).iso": systemstest.PSXDisc("SLUS_010.80"),
	})
	set, err := Resolve(All(), filepath.Join(dir, "Chrono Cross (USA).m3u"))
	if err != nil || set.System != PSXID || len(set.Discs) != 2 || set.Identity != set.Discs[0].Identity ||
		set.Discs[0].Identity == set.Discs[1].Identity {
		t.Fatalf("got %+v, %v", set, err)
	}
	if got := SetTwin(set); got != set.Discs[0].Path {
		t.Errorf("the set's twin: %q", got)
	}
	if got := SetTwin(set.Discs[0]); got != set.Path {
		t.Errorf("its first disc's twin: %q, want %q", got, set.Path)
	}
	if got := SetTwin(set.Discs[1]); got != "" {
		t.Errorf("its second disc has a twin: %q", got)
	}
}

func TestASetOfCueSheetsTakesTheirBinsAsParts(t *testing.T) {
	files := map[string][]byte{}
	for n, serial := range map[string]string{"1": "SLUS_010.41", "2": "SLUS_010.80"} {
		name := "Chrono Cross (USA) (Disc " + n + ")"
		files[name+".bin"] = systemstest.RawBin(systemstest.PSXDisc(serial))
		files[name+".cue"] = []byte("FILE \"" + name + ".bin\" BINARY\n  TRACK 01 MODE2/2352\n    INDEX 01 00:00:00\n")
	}
	dir := discFolder(t, files)
	set, err := Resolve(All(), filepath.Join(dir, "Chrono Cross (USA).m3u"))
	if err != nil || len(set.Discs) != 2 || filepath.Ext(set.Discs[0].Path) != ".cue" || len(set.Parts) != 4 {
		t.Fatalf("got %+v, %v", set, err)
	}
}

func TestSegaDiscsMakeSets(t *testing.T) {
	_, boot := systemstest.DreamcastBoot("MK-51058", true), systemstest.DreamcastBoot("T-1204N", false)
	dir := discFolder(t, map[string][]byte{
		"Code Veronica (USA) (Disc 1).chd": systemstest.GDROM(boot),
		"Code Veronica (USA) (Disc 2).chd": systemstest.GDROM(boot),
		"Night Trap (USA) (Disc 1).iso":    systemstest.SegaCDTrack(),
		"Night Trap (USA) (Disc 2).iso":    systemstest.SegaCDTrack(),
		"Panzer Saga (USA) (Disc 1).chd":   systemstest.CHD(systemstest.SaturnTrack("MK-81307"), "MODE1_RAW"),
		"Panzer Saga (USA) (Disc 2).chd":   systemstest.CHD(systemstest.SaturnTrack("MK-81307"), "MODE1_RAW"),
	})
	for name, system := range map[string]ID{"Code Veronica (USA).m3u": DreamcastID, "Night Trap (USA).m3u": SegaCDID,
		"Panzer Saga (USA).m3u": SaturnID} {
		set, err := Resolve(All(), filepath.Join(dir, name))
		if err != nil || set.System != system || len(set.Discs) != 2 {
			t.Errorf("%s: got %+v, %v", name, set, err)
		}
	}
}
