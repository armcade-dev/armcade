package emulators

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

const (
	sunUpdate = 0x0004000E00164800
	sunDLC    = 0x0004008C00164800
	moonPatch = 0x0004000E00175E00
)

// installedTitle writes at path an update's or DLC's folder as games copy unpacks its CIA: its TMD and content.
func installedTitle(t *testing.T, path string, id uint64, version uint16) {
	t.Helper()
	contents := []systemstest.N3DSContent{{Data: systemstest.NCCH(id, true)}}
	writeFile(t, filepath.Join(path, systems.N3DSTMDMarker), string(systemstest.N3DSTMD(id, version, contents)))
	writeFile(t, filepath.Join(path, "content", "00000010.app"), string(contents[0].Data))
}

// sdTitles returns the folder Azahar reads installed titles from in home.
func sdTitles(home Home) string {
	zeros := strings.Repeat("0", 32)
	return filepath.Join(home.Data, "azahar-emu", "sdmc", "Nintendo 3DS", zeros, zeros, "title")
}

// titleLinks returns the update and DLC titles on Azahar's SD card in home, "<high>/<low>" → link target; a real
// folder as "".
func titleLinks(t *testing.T, home Home) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, high := range []string{"00040000", "0004000e", "0004008c"} {
		entries, err := os.ReadDir(filepath.Join(sdTitles(home), high))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
		for _, e := range entries {
			target, _ := os.Readlink(filepath.Join(sdTitles(home), high, e.Name()))
			out[high+"/"+e.Name()] = target
		}
	}
	return out
}

func TestAzaharReadsTheTitlesOfItsUpdatesFolderFromItsSDCard(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	dir := t.TempDir()
	update := filepath.Join(dir, "Pokemon Sun update v2.3.0")
	installedTitle(t, update, sunUpdate, 0x0830)
	dlc := filepath.Join(dir, "DLC", "Pokemon Sun DLC") // in a subfolder
	installedTitle(t, dlc, sunDLC, 0)
	installedTitle(t, filepath.Join(dir, ".armcade-copy-1-0"), moonPatch, 0) // a copy under way
	writeFile(t, filepath.Join(dir, "Pokemon Moon update.cia"), "a CIA: games copy unpacks it")
	// A game's own folder (its saves) and an update Azahar installed itself stay as they are.
	writeFile(t, filepath.Join(sdTitles(home), "00040000", "00164800", "data", "save"), "save")
	writeFile(t, filepath.Join(sdTitles(home), "0004000e", "00175e00", "content", "00000000.tmd"), "Azahar's own")
	installedTitle(t, filepath.Join(dir, "Pokemon Moon update"), moonPatch, 0)

	if err := (Azahar{}).ApplySettings(home, Place{}, map[string]string{config.UpdatesDir: dir}); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"0004000e/00164800": update, "0004008c/00164800": dlc, "00040000/00164800": "",
		"0004000e/00175e00": ""}
	if got := titleLinks(t, home); !maps.Equal(got, want) {
		t.Errorf("linked %v, want %v", got, want)
	}
	if got, _ := (Azahar{}).ReadSettings(home, Place{}); got[config.UpdatesDir] != dir {
		t.Errorf("read back %v", got)
	}
	if got, _ := (Azahar{}).ReadSettings(home, Place{Game: "n3ds:0004000000164800"}); got[config.UpdatesDir] != "" {
		t.Errorf("a game has no updates folder of its own: %v", got)
	}

	// A newer update copied in since, and the DLC removed: linked and unlinked before the next run.
	newer := filepath.Join(dir, "Pokemon Sun update v2.4.0")
	installedTitle(t, newer, sunUpdate, 0x0840)
	if err := os.RemoveAll(filepath.Join(dir, "DLC")); err != nil {
		t.Fatal(err)
	}
	if err := (Azahar{}).Prepare(home); err != nil {
		t.Fatal(err)
	}
	want = map[string]string{"0004000e/00164800": newer, "00040000/00164800": "", "0004000e/00175e00": ""}
	if got := titleLinks(t, home); !maps.Equal(got, want) {
		t.Errorf("after a run, linked %v, want %v", got, want)
	}
}

func TestAzaharKeepsItsLinksWhileTheCardIsOut(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	card := t.TempDir()
	dir := filepath.Join(card, "n3ds_updates")
	update := filepath.Join(dir, "Pokemon Sun update")
	installedTitle(t, update, sunUpdate, 0)
	if err := (Azahar{}).ApplySettings(home, Place{}, map[string]string{config.UpdatesDir: dir}); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, dir+".out"); err != nil { // the card is out: the folder cannot be read
		t.Fatal(err)
	}
	if err := (Azahar{}).Prepare(home); err != nil {
		t.Fatal(err)
	}
	if got := titleLinks(t, home); got["0004000e/00164800"] != update {
		t.Errorf("the link went while the card was out: %v", got)
	}
}

func TestAzaharUnlinksTheOldUpdatesFolder(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	old, dir := t.TempDir(), t.TempDir()
	installedTitle(t, filepath.Join(old, "Sun"), sunUpdate, 0)
	moon := filepath.Join(dir, "Moon")
	installedTitle(t, moon, moonPatch, 0)
	theirs := t.TempDir() // the user's own link elsewhere
	if err := os.MkdirAll(filepath.Join(sdTitles(home), "0004008c"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(theirs, filepath.Join(sdTitles(home), "0004008c", "00164800")); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{old, dir} {
		if err := (Azahar{}).ApplySettings(home, Place{}, map[string]string{config.UpdatesDir: d}); err != nil {
			t.Fatal(err)
		}
	}
	want := map[string]string{"0004000e/00175e00": moon, "0004008c/00164800": theirs}
	if got := titleLinks(t, home); !maps.Equal(got, want) {
		t.Errorf("after a change, linked %v, want %v", got, want)
	}
	if err := (Azahar{}).ApplySettings(home, Place{}, map[string]string{config.UpdatesDir: ""}); err != nil {
		t.Fatal(err)
	}
	want = map[string]string{"0004008c/00164800": theirs}
	if got := titleLinks(t, home); !maps.Equal(got, want) {
		t.Errorf("after unset, linked %v, want %v", got, want)
	}
	if got, _ := (Azahar{}).ReadSettings(home, Place{}); got[config.UpdatesDir] != "" {
		t.Errorf("unset reads back %v", got)
	}
}

func TestAzaharLinksIntoTheSDCardItsConfigNames(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	sd := t.TempDir()
	writeFile(t, azaharConfigPath(home), "[Data%20Storage]\nuse_custom_storage=true\nuse_custom_storage\\default=false\n"+
		"sdmc_directory="+sd+"/\nsdmc_directory\\default=false\n")
	dir := t.TempDir()
	update := filepath.Join(dir, "Sun")
	installedTitle(t, update, sunUpdate, 0)
	if err := (Azahar{}).ApplySettings(home, Place{}, map[string]string{config.UpdatesDir: dir}); err != nil {
		t.Fatal(err)
	}
	zeros := strings.Repeat("0", 32)
	link := filepath.Join(sd, "Nintendo 3DS", zeros, zeros, "title", "0004000e", "00164800")
	if target, err := os.Readlink(link); err != nil || target != update {
		t.Errorf("custom SD card: %q, %v", target, err)
	}
}
