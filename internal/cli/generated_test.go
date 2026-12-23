package cli

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/systems"
)

const wonderHex = "010015100B514000" // wonderID, as an identity and a pack name it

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
		Identity: "switch:" + wonderHex}
	if found := generators(d.env, builds, file); len(found) != 0 {
		t.Fatalf("nothing is there yet: got %v", found)
	}
	pack := filepath.Join(d.env.Dirs.Home, "Games", "BananaNative", "packs", wonderHex)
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
