package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/games"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
	"github.com/spf13/cobra"
)

// gcDisc is a GameCube disc of game id, the n-th of its game.
func gcDisc(id string, n int) string {
	d := systemstest.Disc(id, false)
	d[6] = byte(n - 1)
	return string(d)
}

// setDir is a folder with the two discs of a game and a game alone; it returns the folder, the set's path, whose
// .m3u is not written, and its discs'.
func setDir(t *testing.T) (dir, set string, discs []string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	discs = []string{filepath.Join(dir, "Killer7 (Europe) (Disc 1).iso"), filepath.Join(dir, "Killer7 (Europe) (Disc 2).iso")}
	write(t, discs[0], gcDisc("GK7P08", 1))
	write(t, discs[1], gcDisc("GK7P08", 2))
	write(t, filepath.Join(dir, "Luigi's Mansion (Europe).iso"), gcDisc("GLMP01", 1))
	return dir, filepath.Join(dir, "Killer7 (Europe).m3u"), discs
}

func showGame(t *testing.T, r result) gameShowOutput {
	t.Helper()
	var g gameShowOutput
	if err := json.Unmarshal(decode(t, r.stdout).Data, &g); err != nil {
		t.Fatalf("%v: %q", err, r.stdout)
	}
	return g
}

func TestGamesListGroupsDiscsOnlyWhenAsked(t *testing.T) {
	dir, set, discs := setDir(t)
	if r := armcade(t, "games", "list", dir, "--group-discs"); r.code != ExitUsage {
		t.Errorf("without --long: code %d, want usage", r.code)
	}
	paths := func(args ...string) []string {
		listed := listGames(t, armcade(t, append([]string{"--json", "games", "list", dir, "--long"}, args...)...).stdout)
		out := make([]string, len(listed))
		for i, g := range listed {
			out[i] = g.Path
		}
		return out
	}
	alone := filepath.Join(dir, "Luigi's Mansion (Europe).iso")
	if got, want := paths(), []string{discs[0], discs[1], alone}; !slices.Equal(got, want) {
		t.Errorf("not asked: %v, want %v", got, want)
	}
	if got, want := paths("--group-discs"), []string{alone, set}; !slices.Equal(got, want) {
		t.Errorf("asked: %v, want %v", got, want)
	}
	if _, err := os.Stat(set); err == nil {
		t.Error("a listing wrote the set's playlist")
	}
}

func TestGamesShowASetGivesItsDiscs(t *testing.T) {
	_, set, discs := setDir(t)
	g := showGame(t, armcade(t, "--json", "games", "show", set))
	if g.Path != set || g.System != "gc" || g.Identity != "gc:GK7P08" || g.Title != "Killer7" ||
		!slices.Equal(g.Files, discs) {
		t.Errorf("set = %+v", g.Game)
	}
	want := []games.Disc{{Path: discs[0], Disc: 1, Files: discs[:1], Size: g.Size / 2},
		{Path: discs[1], Disc: 2, Files: discs[1:], Size: g.Size / 2}}
	if len(g.Discs) != 2 || g.Discs[0].Path != want[0].Path || g.Discs[1].Disc != 2 || g.Discs[1].Size != want[1].Size ||
		!slices.Equal(g.Discs[1].Files, want[1].Files) {
		t.Errorf("discs = %+v, want %+v", g.Discs, want)
	}
	// A disc is still the game it is, and has no discs.
	if d := showGame(t, armcade(t, "--json", "games", "show", discs[1])); d.Path != discs[1] || len(d.Discs) != 0 {
		t.Errorf("a disc: %+v", d.Game)
	}
}

func TestGamesCopyOfASetWritesItsPlaylist(t *testing.T) {
	dir, set, discs := setDir(t)
	dest := filepath.Join(dir, "copy")
	r := armcade(t, "--json", "games", "copy", set, dest)
	_, d := jsonLines(t, r.stdout)
	var c games.Copied
	if err := json.Unmarshal(d.Data, &c); err != nil || !d.OK {
		t.Fatalf("copy: %q, %v", r.stdout, err)
	}
	want := []string{filepath.Join(dest, filepath.Base(set)), filepath.Join(dest, filepath.Base(discs[0])),
		filepath.Join(dest, filepath.Base(discs[1]))}
	if c.Path != want[0] || !slices.Equal(c.Files, want) {
		t.Errorf("copied %+v, want %v", c, want)
	}
	list, err := os.ReadFile(c.Path)
	if err != nil || !strings.HasPrefix(string(list), "# armcade:") ||
		!strings.HasSuffix(string(list), "\nKiller7 (Europe) (Disc 1).iso\nKiller7 (Europe) (Disc 2).iso\n") {
		t.Errorf("playlist %q, %v", list, err)
	}
	if _, err := os.Stat(set); err == nil {
		t.Error("the copy wrote a playlist where the game came from")
	}
	// Copied again with its playlist, the playlist is one file more of the game.
	again := filepath.Join(dir, "again")
	_, d = jsonLines(t, armcade(t, "--json", "games", "copy", c.Path, again).stdout)
	if err := json.Unmarshal(d.Data, &c); err != nil || c.Path != filepath.Join(again, filepath.Base(set)) || len(c.Files) != 3 {
		t.Errorf("copied again: %+v, %v", c, err)
	}
	// A file of the set's name where it goes stops the copy before anything is written.
	taken := filepath.Join(dir, "taken")
	write(t, filepath.Join(taken, filepath.Base(set)), "mine\n")
	if d := decode(t, armcade(t, "--json", "games", "copy", set, taken).stdout); d.Error == nil ||
		d.Error.Code != errs.CodeAlreadyExists {
		t.Errorf("a playlist in the way: %+v", d)
	}
	if entries, _ := os.ReadDir(taken); len(entries) != 1 {
		t.Errorf("a refused copy left %d entries", len(entries))
	}
}

func TestGamesMoveOfASetCarriesItsChoice(t *testing.T) {
	dirs := testDirs(t)
	dir, set, discs := setDir(t)
	if r := runIn(t, dirs, "games", "use", set, "dolphin"); r.code != ExitOK {
		t.Fatalf("use: %q", r.stderr)
	}
	dest := filepath.Join(dir, "moved")
	_, d := jsonLines(t, runIn(t, dirs, "--json", "games", "move", set, dest).stdout)
	var c games.Copied
	if err := json.Unmarshal(d.Data, &c); err != nil || !d.OK || c.Path != filepath.Join(dest, filepath.Base(set)) {
		t.Fatalf("move: %+v, %v", d, err)
	}
	if g := showGame(t, runIn(t, dirs, "--json", "games", "show", c.Path)); g.EmulatorChoice != "game" || len(g.Discs) != 2 {
		t.Errorf("the moved set: choice %q, %d discs", g.EmulatorChoice, len(g.Discs))
	}
	for _, old := range append(discs, set) {
		if _, err := os.Stat(old); err == nil {
			t.Errorf("%s was left behind", old)
		}
	}
}

func TestGamesRemoveOfASetTakesEveryDisc(t *testing.T) {
	for _, written := range []bool{false, true} {
		dir, set, _ := setDir(t)
		if written { // by a run, or a copy
			write(t, set, "# armcade: generated\nKiller7 (Europe) (Disc 1).iso\nKiller7 (Europe) (Disc 2).iso\n")
		}
		if d := decode(t, armcade(t, "--json", "games", "remove", set).stdout); !d.OK {
			t.Fatalf("written=%v: %+v", written, d)
		}
		entries, _ := os.ReadDir(dir)
		if len(entries) != 1 || entries[0].Name() != "Luigi's Mansion (Europe).iso" {
			t.Errorf("written=%v: left %v", written, entries)
		}
		// Gone, its path is only forgotten.
		if d := decode(t, armcade(t, "--json", "games", "remove", set).stdout); !d.OK {
			t.Errorf("written=%v, again: %+v", written, d)
		}
	}
}

func TestRemovingADiscTakesThePlaylistArmcadeWrote(t *testing.T) {
	_, set, discs := setDir(t)
	write(t, set, "# armcade: generated\nKiller7 (Europe) (Disc 1).iso\nKiller7 (Europe) (Disc 2).iso\n")
	if d := decode(t, armcade(t, "--json", "games", "remove", discs[1]).stdout); !d.OK {
		t.Fatalf("remove: %+v", d)
	}
	if _, err := os.Stat(set); err == nil {
		t.Error("the playlist of a set that is no more was left")
	}
	if _, err := os.Stat(discs[0]); err != nil {
		t.Error("the other disc went too")
	}
	if d := decode(t, armcade(t, "--json", "games", "show", set).stdout); d.Error == nil ||
		d.Error.Code != errs.CodeGameMissing {
		t.Errorf("the set that is no more: %+v", d)
	}
}

func TestRunOfASetWritesItsPlaylistAndGivesItToTheEmulator(t *testing.T) {
	env := systemDolphinEnv(t)
	_, set, discs := setDir(t)
	cmd := &cobra.Command{}
	cmd.SetContext(t.Context())
	runner, err := newRunner(cmd, env)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := runner.Plan(set)
	if err != nil || plan.Args[len(plan.Args)-1] != set {
		t.Fatalf("plan %+v, %v; want the playlist as the game", plan.Args, err)
	}
	list, err := os.ReadFile(set)
	if err != nil || !strings.HasSuffix(string(list), "\nKiller7 (Europe) (Disc 1).iso\nKiller7 (Europe) (Disc 2).iso\n") {
		t.Errorf("playlist %q, %v", list, err)
	}
	// A disc's own path still runs that disc alone.
	if plan, err := runner.Plan(discs[1]); err != nil || plan.Args[len(plan.Args)-1] != discs[1] {
		t.Errorf("a disc: %+v, %v", plan.Args, err)
	}
}

func TestRAHashOfASetIsItsFirstDiscs(t *testing.T) {
	dirs := testDirs(t)
	dir, set, discs := setDir(t)
	items := func(args ...string) map[string]raItem {
		lines, _ := streamed(t, runIn(t, dirs, append([]string{"--json", "ra", "hash", dir}, args...)...).stdout)
		out := map[string]raItem{}
		for _, l := range lines {
			var it raItem
			b, _ := json.Marshal(l)
			if err := json.Unmarshal(b, &it); err != nil {
				t.Fatal(err)
			}
			out[it.Path] = it
		}
		return out
	}
	plain, grouped := items(), items("--group-discs")
	first, ok := plain[discs[0]]
	if _, both := plain[discs[1]]; !ok || !both || len(plain) != 3 {
		t.Fatalf("not asked: %+v", plain)
	}
	got, ok := grouped[set]
	if !ok || len(grouped) != 2 || got.Hash != first.Hash || got.Console != first.Console ||
		len(got.Problems) != len(first.Problems) {
		t.Errorf("asked: %+v, want the set as its first disc %+v", grouped, first)
	}
}

const armcadeList = "# armcade: generated\nKiller7 (Europe) (Disc 1).iso\nKiller7 (Europe) (Disc 2).iso\n"

func TestMovingASetIsRefusedBeforeAnythingMovesWhenItsNameIsTaken(t *testing.T) {
	dir, set, discs := setDir(t)
	dest := filepath.Join(dir, "dest")
	write(t, filepath.Join(dest, "killer7 (europe).txt"), "notes\n") // another case, another extension
	d := decode(t, armcade(t, "--json", "games", "move", set, dest).stdout)
	if d.Error == nil || d.Error.Code != errs.CodeAlreadyExists {
		t.Fatalf("got %+v, want already_exists", d)
	}
	for _, disc := range discs {
		if _, err := os.Stat(disc); err != nil {
			t.Errorf("%s moved by a refused move", disc)
		}
	}
}

func TestMovingADiscAwayTakesThePlaylistArmcadeWrote(t *testing.T) {
	dir, set, discs := setDir(t)
	write(t, set, armcadeList)
	if _, d := jsonLines(t, armcade(t, "--json", "games", "move", discs[1], filepath.Join(dir, "away")).stdout); !d.OK {
		t.Fatalf("move: %+v", d)
	}
	if _, err := os.Stat(set); err == nil {
		t.Error("the playlist of a set that is no more was left")
	}
}

func TestAPlaylistLeftByDiscsDeletedByHandGoesWhenRemoved(t *testing.T) {
	dirs := testDirs(t)
	_, set, discs := setDir(t)
	write(t, set, armcadeList)
	runIn(t, dirs, "games", "use", set, "dolphin")
	if err := os.Remove(discs[1]); err != nil {
		t.Fatal(err)
	}
	if d := decode(t, runIn(t, dirs, "--json", "games", "remove", set).stdout); !d.OK {
		t.Fatalf("remove: %+v", d)
	}
	if _, err := os.Stat(set); err == nil {
		t.Error("the stale playlist was left")
	}
	if _, err := os.Stat(discs[0]); err != nil {
		t.Error("the disc left went with it")
	}
	// A playlist of the user's that names what is gone is not armcade's to remove.
	write(t, set, "Killer7 (Europe) (Disc 1).iso\nKiller7 (Europe) (Disc 2).iso\n")
	if d := decode(t, runIn(t, dirs, "--json", "games", "remove", set).stdout); d.Error == nil {
		t.Errorf("a user's playlist: %+v", d)
	}
	if _, err := os.Stat(set); err != nil {
		t.Error("the user's playlist was removed")
	}
}

func TestAFolderNamedAsTheSetIsNeverTheSet(t *testing.T) {
	_, set, discs := setDir(t)
	write(t, filepath.Join(set, "keep.txt"), "mine\n") // a folder named Killer7 (Europe).m3u
	if d := decode(t, armcade(t, "--json", "games", "remove", set).stdout); d.Error == nil {
		t.Errorf("remove answered %+v", d)
	}
	if _, err := os.Stat(filepath.Join(set, "keep.txt")); err != nil {
		t.Error("the folder's file was deleted")
	}
	if g := showGame(t, armcade(t, "--json", "games", "show", discs[0])); g.Path != discs[0] {
		t.Errorf("a disc: %+v", g.Game)
	}
}

func TestALinkedDiscMakesNoSet(t *testing.T) {
	dir, set, discs := setDir(t)
	store := filepath.Join(t.TempDir(), filepath.Base(discs[1]))
	if err := os.Rename(discs[1], store); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(store, discs[1]); err != nil {
		t.Fatal(err)
	}
	for _, g := range listGames(t, armcade(t, "--json", "games", "list", dir, "--long", "--group-discs").stdout) {
		if g.Path == set {
			t.Errorf("a set with a linked disc: %+v", g)
		}
	}
}

func TestASetGoneThroughALinkedFolderIsForgotten(t *testing.T) {
	dirs := testDirs(t)
	dir, set, discs := setDir(t)
	link := filepath.Join(t.TempDir(), "roms")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	linked := filepath.Join(link, filepath.Base(set))
	runIn(t, dirs, "games", "use", linked, "dolphin")
	for _, disc := range discs {
		if err := os.Remove(disc); err != nil {
			t.Fatal(err)
		}
	}
	if d := decode(t, runIn(t, dirs, "--json", "games", "remove", linked).stdout); !d.OK {
		t.Fatalf("remove: %+v", d)
	}
	write(t, discs[0], gcDisc("GK7P08", 1))
	write(t, discs[1], gcDisc("GK7P08", 2))
	if g := showGame(t, runIn(t, dirs, "--json", "games", "show", set)); g.EmulatorChoice == "game" {
		t.Error("the choice of a set removed through a link was kept")
	}
}
