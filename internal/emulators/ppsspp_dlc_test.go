package emulators

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

// dlcFolder writes a PSP DLC folder at path.
func dlcFolder(t *testing.T, path, discID string) {
	t.Helper()
	for rel, data := range systemstest.PSPDLCFiles(discID, "DLC") {
		writeFile(t, filepath.Join(path, rel), data)
	}
}

// links returns PSP/GAME's links in home, name → target; a real folder as "".
func links(t *testing.T, home Home) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(ppssppGameDir(home.Config))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range entries {
		target, _ := os.Readlink(filepath.Join(ppssppGameDir(home.Config), e.Name()))
		out[e.Name()] = target
	}
	return out
}

func TestPPSSPPReadsTheDLCOfItsUpdatesFolderFromItsMemoryStick(t *testing.T) {
	home := Home{Config: t.TempDir()}
	dir := t.TempDir()
	rockBand := filepath.Join(dir, "ULUS10418")
	dlcFolder(t, rockBand, "ULUS10418")
	railgun := filepath.Join(dir, "Japan", "Railgun DLC") // a subfolder, renamed: linked as its game's ID
	dlcFolder(t, railgun, "ULJS00354")
	dlcFolder(t, filepath.Join(dir, "copy", "ULUS10418"), "ULUS10418")          // the same name again: the first one wins
	dlcFolder(t, filepath.Join(dir, ".armcade-copy", "ULES01243"), "ULES01243") // a copy under way
	writeFile(t, filepath.Join(home.Config, "ppsspp", "PSP", "GAME", "ULUS10041", "EBOOT.PBP"), "a PSN game")
	// The user's own copy of a DLC on the memory stick stays theirs.
	writeFile(t, filepath.Join(home.Config, "ppsspp", "PSP", "GAME", "NPUH10001", "PARAM.PBP"), "theirs")
	dlcFolder(t, filepath.Join(dir, "NPUH10001"), "NPUH10001")

	if err := (PPSSPP{}).ApplySettings(home, Place{}, map[string]string{config.UpdatesDir: dir}); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"ULUS10418": rockBand, "ULJS00354": railgun, "ULUS10041": "", "NPUH10001": ""}
	if got := links(t, home); !maps.Equal(got, want) {
		t.Errorf("linked %v, want %v", got, want)
	}
	if got, _ := (PPSSPP{}).ReadSettings(home, Place{}); got[config.UpdatesDir] != dir {
		t.Errorf("read back %v", got)
	}
	if got, _ := (PPSSPP{}).ReadSettings(home, Place{Game: "psp:ULUS10418"}); got[config.UpdatesDir] != "" {
		t.Errorf("a game has no updates folder of its own: %v", got)
	}

	// DLC copied into the folder since, or removed from it: linked and unlinked before the next run.
	if err := os.RemoveAll(railgun); err != nil {
		t.Fatal(err)
	}
	europe := filepath.Join(dir, "ULES01243")
	dlcFolder(t, europe, "ULES01243")
	if err := (PPSSPP{}).Prepare(home); err != nil {
		t.Fatal(err)
	}
	want = map[string]string{"ULUS10418": rockBand, "ULES01243": europe, "ULUS10041": "", "NPUH10001": ""}
	if got := links(t, home); !maps.Equal(got, want) {
		t.Errorf("after a run, linked %v, want %v", got, want)
	}

	// Another folder: the old one's links go; then none.
	other := t.TempDir()
	dlcFolder(t, filepath.Join(other, "ULUS10418"), "ULUS10418")
	if err := (PPSSPP{}).ApplySettings(home, Place{}, map[string]string{config.UpdatesDir: other}); err != nil {
		t.Fatal(err)
	}
	want = map[string]string{"ULUS10418": filepath.Join(other, "ULUS10418"), "ULUS10041": "", "NPUH10001": ""}
	if got := links(t, home); !maps.Equal(got, want) {
		t.Errorf("after a change, linked %v, want %v", got, want)
	}
	if err := (PPSSPP{}).ApplySettings(home, Place{}, map[string]string{config.UpdatesDir: ""}); err != nil {
		t.Fatal(err)
	}
	want = map[string]string{"ULUS10041": "", "NPUH10001": ""}
	if got := links(t, home); !maps.Equal(got, want) {
		t.Errorf("unset, linked %v, want %v", got, want)
	}
	ini, _ := os.ReadFile(filepath.Join(home.Config, "ppsspp", "PSP", "SYSTEM", "ppsspp.ini"))
	if got, _ := (PPSSPP{}).ReadSettings(home, Place{}); got[config.UpdatesDir] != "" {
		t.Errorf("unset, read %v from\n%s", got, ini)
	}
}

func TestPPSSPPKeepsTheDLCLinksWhileTheirCardIsOut(t *testing.T) {
	home := Home{Config: t.TempDir()}
	card := t.TempDir()
	dir := filepath.Join(card, "ROMs", "psp_updates")
	dlcFolder(t, filepath.Join(dir, "ULUS10418"), "ULUS10418")
	if err := (PPSSPP{}).ApplySettings(home, Place{}, map[string]string{config.UpdatesDir: dir}); err != nil {
		t.Fatal(err)
	}
	out := card + ".out"
	if err := os.Rename(card, out); err != nil {
		t.Fatal(err)
	}
	if err := (PPSSPP{}).Prepare(home); err != nil {
		t.Fatal(err)
	}
	if got := links(t, home); got["ULUS10418"] != filepath.Join(dir, "ULUS10418") {
		t.Errorf("card out: linked %v", got)
	}
	if err := os.Rename(out, card); err != nil {
		t.Fatal(err)
	}
	// Set elsewhere while it is out: its links go all the same.
	if err := os.Rename(card, out); err != nil {
		t.Fatal(err)
	}
	if err := (PPSSPP{}).ApplySettings(home, Place{}, map[string]string{config.UpdatesDir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if got := links(t, home); len(got) != 0 {
		t.Errorf("moved away: linked %v", got)
	}
}

func TestPPSSPPOffersAnUpdatesFolder(t *testing.T) {
	keys := make([]string, 0, 3)
	for _, s := range (PPSSPP{}).Settings() {
		keys = append(keys, s.Key)
	}
	if !slices.Contains(keys, config.UpdatesDir) {
		t.Errorf("settings %v", keys)
	}
}
