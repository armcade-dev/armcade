package games

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

const sunProgram = 0x0004000000164800

// n3dsExtras writes, next to Pokémon Sun, its update's CIA and a DLC's CIA of two contents, the second left out.
func n3dsExtras(t *testing.T) (dir string, update, dlc Game) {
	t.Helper()
	contents := systemstest.N3DSDLC(sunProgram, 2)
	contents[2].Absent = true
	dir = tree(t, map[string][]byte{
		"Pokemon Sun.cxi":                systemstest.NCCH(sunProgram, true),
		"Pokemon Sun update v2.4.0.cia":  systemstest.N3DSCIA(0x0004000E00164800, 2112, systemstest.N3DSUpdate(sunProgram, true)),
		"Pokemon Sun Festival Plaza.cia": systemstest.N3DSCIA(0x0004008C00164800, 16, contents),
	})
	recognise := func(name string) Game {
		f, err := systems.Recognise(systems.All(), filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return Of(f, systems.All())
	}
	return dir, recognise("Pokemon Sun update v2.4.0.cia"), recognise("Pokemon Sun Festival Plaza.cia")
}

func TestCopyUnpacksA3DSCIAAsAzaharInstallsIt(t *testing.T) {
	_, update, dlc := n3dsExtras(t)
	dest := t.TempDir()
	for _, tc := range []struct {
		g    Game
		want []string
	}{
		{update, []string{systems.N3DSTMDMarker, "content/00000010.app", "content/00000011.app"}},
		{dlc, []string{systems.N3DSTMDMarker, "content/00000000/00000010.app", "content/00000000/00000011.app"}},
	} {
		out, err := roomy().Copy(t.Context(), tc.g, dest)
		folder := filepath.Join(dest, systems.N3DSTitleUnpacked(tc.g.Path))
		if err != nil || out.Path != folder || !slices.Equal(out.Files, []string{folder}) || out.Kind != tc.g.Kind ||
			out.Base != "n3ds:0004000000164800" {
			t.Fatalf("%s: got %+v, %v", tc.g.Path, out, err)
		}
		for _, rel := range tc.want {
			if _, err := os.Stat(filepath.Join(folder, rel)); err != nil {
				t.Error(err)
			}
		}
		f, err := systems.Recognise(systems.All(), folder)
		if err != nil || f.Identity != tc.g.Identity || *f.Version != *tc.g.Version {
			t.Errorf("the copy of %s reads %+v, %v", tc.g.Path, f, err)
		}
		if _, err := roomy().Copy(t.Context(), tc.g, dest); errs.CodeOf(err) != errs.CodeAlreadyExists {
			t.Errorf("a second copy: %v", err)
		}
	}
	// The folders are listed as the CIAs were, and copied, moved and removed whole.
	var listed []string
	for l := range List([]string{dest}, Options{Systems: systems.All(), Recursive: true}) {
		listed = append(listed, string(l.Found.Kind)+" "+filepath.Base(l.Found.Path))
	}
	if want := []string{"dlc Pokemon Sun Festival Plaza", "update Pokemon Sun update v2.4.0"}; !slices.Equal(listed, want) {
		t.Errorf("listed %v, want %v", listed, want)
	}
	f, err := systems.Recognise(systems.All(), filepath.Join(dest, "Pokemon Sun update v2.4.0"))
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckWhole(Of(f, systems.All()), systems.All()); err != nil {
		t.Errorf("a title's own contents are no other game: %v", err)
	}
}

func TestCandidatesTellA3DSExtraByItsName(t *testing.T) {
	dir, _, _ := n3dsExtras(t)
	if err := os.Rename(filepath.Join(dir, "Pokemon Sun update v2.4.0.cia"),
		filepath.Join(dir, "0004000E00164800 Pokemon Sun (v2.4.0).cia")); err != nil {
		t.Fatal(err)
	}
	got := map[string]systems.Kind{}
	for l := range Candidates([]string{dir}, Options{Systems: systems.All()}) {
		got[filepath.Base(l.Found.Path)] = l.Found.Kind
	}
	want := map[string]systems.Kind{"Pokemon Sun.cxi": systems.KindGame,
		"0004000E00164800 Pokemon Sun (v2.4.0).cia": systems.KindUpdate,
		"Pokemon Sun Festival Plaza.cia":            systems.KindGame} // its name tells nothing: --long reads it
	for name, kind := range want {
		if got[name] != kind {
			t.Errorf("%s: %s, want %s", name, got[name], kind)
		}
	}
}

func TestMoveUnpacksA3DSCIAThenRemovesIt(t *testing.T) {
	_, update, _ := n3dsExtras(t)
	dest := t.TempDir()
	out, err := roomy().Move(t.Context(), update, dest)
	if err != nil || out.Path != filepath.Join(dest, "Pokemon Sun update v2.4.0") {
		t.Fatalf("got %+v, %v", out, err)
	}
	if !gone(update.Files) {
		t.Error("the CIA is still there")
	}
}

func TestCopyOfA3DSCIACancelledLeavesNothing(t *testing.T) {
	_, update, _ := n3dsExtras(t)
	dest := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	tr := roomy()
	tr.Progress = func(int64) { cancel() }
	if _, err := tr.Copy(ctx, update, dest); errs.CodeOf(err) != errs.CodeCancelled {
		t.Fatalf("got %v, want cancelled", err)
	}
	if n := names(t, dest); len(n) != 0 {
		t.Errorf("dest holds %v after a cancelled copy", n)
	}
	if !gone([]string{filepath.Join(dest, "Pokemon Sun update v2.4.0")}) || gone(update.Files) {
		t.Error("a cancelled copy changed something")
	}
}

func TestCopyOfAnEncrypted3DSCIAIsRefused(t *testing.T) {
	dir := tree(t, map[string][]byte{
		"update.cia": systemstest.N3DSCIA(0x0004000E00164800, 0, systemstest.N3DSUpdate(sunProgram, false)),
	})
	f, err := systems.Recognise(systems.All(), filepath.Join(dir, "update.cia"))
	if err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	if _, err := roomy().Copy(context.Background(), Of(f, systems.All()), dest); errs.CodeOf(err) != errs.CodeGameEncrypted {
		t.Errorf("got %v, want game_encrypted", err)
	}
	if n := names(t, dest); len(n) != 0 {
		t.Errorf("dest holds %v", n)
	}
}

func TestExtrasUnpackedNextToGamesTakeNoneAlong(t *testing.T) {
	const sun = 0x0004000000164800
	psp, n3ds := t.TempDir(), t.TempDir()
	put := func(dir, rel string, data []byte) {
		path := filepath.Join(dir, rel)
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, data, 0o644)); err != nil {
			t.Fatal(err)
		}
	}
	for rel, data := range systemstest.PSPDLCFiles("ULUS10418", "Song") {
		put(psp, rel, []byte(data))
		put(psp, "Alone/ULUS10418/"+rel, []byte(data))
		put(psp, "Nested/"+rel, []byte(data))
	}
	put(psp, "Alone/ULUS10418/DATA.BIN", []byte("data")) // a name the Mega Drive takes
	put(psp, "Nested/Patapon.iso", systemstest.PSPDisc("UCES00995"))
	put(psp, "Rock Band.iso", systemstest.PSPDisc("ULUS10418"))
	put(n3ds, systems.N3DSTMDMarker, systemstest.N3DSTMD(0x0004000E00164800, 2112, systemstest.N3DSUpdate(sun, true)))
	put(n3ds, "content/00000000.app", systemstest.NCCH(sun, true))
	put(n3ds, "Zelda.cxi", systemstest.NCCH(0x0004000000033500, true))

	for dir, want := range map[string][]string{
		psp:  {".", "Alone/ULUS10418", "Nested", "Nested/Patapon.iso", "Rock Band.iso"},
		n3ds: {".", "Zelda.cxi"},
	} {
		var got []string
		for l := range List([]string{dir}, Options{Recursive: true, Systems: systems.All()}) {
			rel, _ := filepath.Rel(dir, l.Found.Path)
			got = append(got, rel)
		}
		if !slices.Equal(got, want) {
			t.Errorf("listed %v, want %v", got, want)
		}
	}
	for path, want := range map[string]errs.Code{
		psp: errs.CodeHoldsGames, n3ds: errs.CodeHoldsGames, filepath.Join(psp, "Nested"): errs.CodeHoldsGames,
		filepath.Join(psp, "Alone/ULUS10418"): "",
	} {
		f, err := systems.Recognise(systems.All(), path)
		if err != nil {
			t.Fatal(err)
		}
		if got := errs.CodeOf(CheckWhole(Of(f, systems.All()), systems.All())); got != want {
			t.Errorf("%s: got %q, want %q", path, got, want)
		}
	}
}
