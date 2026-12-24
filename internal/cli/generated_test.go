package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"

	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems"
)

func TestGeneratedCountsFilesAndFoldersAndLeavesOutWhatItHadNoTimeFor(t *testing.T) {
	dir := t.TempDir()
	file, folder := filepath.Join(dir, "a.log"), filepath.Join(dir, "pack")
	write(t, file, "12345")
	write(t, filepath.Join(folder, "pack.tsv"), "123")
	write(t, filepath.Join(folder, "shaders", "lib"), "1234")
	out := generated(t.Context(), []string{file, folder})
	if out == nil || out.Size == nil || *out.Size != 12 || *out.Files[0].Size != 5 || *out.Files[1].Size != 7 {
		t.Fatalf("got %+v, want 5 and 7 bytes, 12 in all", out)
	}
	late, cancel := context.WithCancel(t.Context())
	cancel()
	out = generated(late, []string{file, folder})
	if out == nil || out.Size != nil || out.Files[0].Size != nil || len(out.Files) != 2 || out.Files[1].Path != folder {
		t.Errorf("out of time: got %+v, want the files without sizes", out)
	}
	if generated(t.Context(), nil) != nil {
		t.Error("nothing generated: want nothing told")
	}
}

// Only a game has generated files, and only those that are there.
func TestGeneratorsAsksEveryBuildForWhatIsThere(t *testing.T) {
	d, _, game := wonderDevice(t)
	builds, err := d.env.builds(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	file := systems.File{Path: game, System: systems.SwitchID, Format: systems.FormatNUP, Kind: systems.KindGame,
		Identity: "switch:" + wonderHost}
	if found := generators(d.env, builds, file); len(found) != 0 {
		t.Fatalf("nothing is there yet: got %v", found)
	}
	pack := filepath.Join(d.env.Dirs.Home, "Games", "BananaNative", "packs", wonderHost)
	write(t, filepath.Join(pack+"-work", "main.o"), "x")
	found := generators(d.env, builds, file)
	if len(found) != 1 || found[0].Build.Emulator.ID() != (emulators.BananaNative{}).ID() ||
		len(found[0].Files) != 1 || found[0].Files[0] != pack+"-work" {
		t.Errorf("got %+v, want Banana Native's work folder", found)
	}
	update := file
	update.Kind = systems.KindUpdate
	if found := generators(d.env, builds, update); len(found) != 0 {
		t.Errorf("an update: got %v", found)
	}
	if _, err := os.Stat(pack + "-work"); err != nil {
		t.Fatal(err)
	}
}

// preparedWonder is a device with Wonder prepared: its file, and the pack, work folder and log made from it.
func preparedWonder(t *testing.T) (d bananaDevice, game string, made []string) {
	t.Helper()
	d, app, game := wonderDevice(t)
	d.launcher(app, preparedBody)
	if r, out := d.run("games", "prepare", game); !out.OK {
		t.Fatalf("prepare: %s", r.stdout)
	}
	pack := filepath.Join(d.env.Dirs.Home, "Games", "BananaNative", "packs", wonderHost)
	write(t, filepath.Join(pack+"-work", "main.o"), "x")
	builds, err := d.env.builds(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	banana, _ := builds.Find("banana-native")
	made = emulators.BananaNative{}.GeneratedFiles(d.env.homeOf(banana), systems.File{Path: game,
		Format: systems.FormatNUP, Identity: "switch:" + wonderHost})
	slices.Sort(made)
	for _, path := range made {
		if !there(path) {
			t.Fatalf("%s was not made", path)
		}
	}
	return d, game, made
}

func TestGamesRemoveDeletesWhatWasGeneratedFromTheGame(t *testing.T) {
	d, game, made := preparedWonder(t)
	r, _ := d.run("games", "remove", game)
	var out struct {
		Data gameRemoveOutput `json:"data"`
	}
	if err := json.Unmarshal([]byte(lastLine(r.stdout)), &out); err != nil {
		t.Fatalf("%v: %s", err, r.stdout)
	}
	if r.code != ExitOK || !slices.Equal(out.Data.Generated, made) {
		t.Fatalf("got %s, want generated %v", r.stdout, made)
	}
	for _, path := range append(made, game) {
		if there(path) {
			t.Errorf("%s is still there", path)
		}
	}
	packs := filepath.Dir(pathOf(made, wonderHost))
	if !there(packs) {
		t.Error("the folder of every game's pack is gone")
	}
}

func TestGamesRemoveKeepsWhatWasGeneratedWhenAsked(t *testing.T) {
	d, game, made := preparedWonder(t)
	r, _ := d.run("games", "remove", game, "--keep-generated")
	var out struct {
		Data gameRemoveOutput `json:"data"`
	}
	if err := json.Unmarshal([]byte(lastLine(r.stdout)), &out); err != nil {
		t.Fatalf("%v: %s", err, r.stdout)
	}
	if r.code != ExitOK || out.Data.Generated != nil || there(game) {
		t.Fatalf("got %s, want the game alone removed", r.stdout)
	}
	for _, path := range made {
		if !there(path) {
			t.Errorf("%s is gone", path)
		}
	}
}

// Nothing is deleted under a preparation, armcade's or one started outside it: the game stays too, to try again.
func TestGamesRemoveWaitsForAPreparationToEnd(t *testing.T) {
	for name, busy := range map[string]func(d bananaDevice){
		"armcade prepares": func(d bananaDevice) { d.lock() },
		"a packer outside": func(d bananaDevice) {
			d.env.Executor.Commands = func(match func([]string) bool) bool {
				return match([]string{"python3", "/x/scripts/pack_android.py"})
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			d, game, made := preparedWonder(t)
			busy(d)
			r, out := d.run("games", "remove", game)
			if out.Error == nil || out.Error.Code != errs.CodePrepareBusy || out.Error.Params["emulator"] != "banana-native" {
				t.Fatalf("got %s, want prepare_busy", r.stdout)
			}
			for _, path := range append(made, game) {
				if !there(path) {
					t.Errorf("%s is gone", path)
				}
			}
		})
	}
}

// The launcher holds its stage's lock also while no packer runs yet, or any more: nothing is deleted under it.
func TestGamesRemoveLeavesAStageInUse(t *testing.T) {
	d, game, made := preparedWonder(t)
	stage := halfMade(t, pathOf(made, wonderHost))
	lock, err := os.Open(filepath.Join(stage, "lock"))
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	r, out := d.run("games", "remove", game)
	if out.Error == nil || out.Error.Code != errs.CodePrepareBusy || out.Error.Params["emulator"] != "banana-native" {
		t.Fatalf("got %s, want prepare_busy", r.stdout)
	}
	for _, path := range append(made, game, stage) {
		if !there(path) {
			t.Errorf("%s is gone", path)
		}
	}
	_ = lock.Close()
	if r, out := d.run("games", "remove", game); !out.OK || there(stage) {
		t.Errorf("got %s, want the stage gone once it is not in use", r.stdout)
	}
}

// pathOf returns the path among paths whose name is name.
func pathOf(paths []string, name string) string {
	for _, path := range paths {
		if filepath.Base(path) == name {
			return path
		}
	}
	return ""
}
