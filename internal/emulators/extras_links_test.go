package emulators

import (
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/armcade-dev/armcade/internal/config"
)

func setUpdatesDir(e Configurable, home Home, dir string) error {
	return e.ApplySettings(home, Place{}, map[string]string{config.UpdatesDir: dir})
}

func TestUpdatesDirMayBeALink(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	target := t.TempDir()
	dlcFolder(t, filepath.Join(target, "ULUS10418"), "ULUS10418")
	installedTitle(t, filepath.Join(target, "Sun"), 0x0004000E00164800, 2112)
	dir := filepath.Join(t.TempDir(), "updates")
	if err := os.Symlink(target, dir); err != nil {
		t.Fatal(err)
	}
	for range 2 { // the second time, the links are there
		if err := setUpdatesDir(PPSSPP{}, home, dir); err != nil {
			t.Fatal(err)
		}
		if err := setUpdatesDir(Azahar{}, home, dir); err != nil {
			t.Fatal(err)
		}
		if got := links(t, home); !maps.Equal(got, map[string]string{"ULUS10418": filepath.Join(dir, "ULUS10418")}) {
			t.Errorf("PPSSPP linked %v", got)
		}
		if got := titleLinks(t, home); len(got) != 1 {
			t.Errorf("Azahar linked %v", got)
		}
	}
}

func TestAGameRunsWhenItsExtrasCannotBeLinked(t *testing.T) {
	home := Home{Config: t.TempDir(), Data: t.TempDir()}
	dir := t.TempDir()
	for _, e := range []Configurable{PPSSPP{}, Azahar{}} {
		if err := setUpdatesDir(e, home, dir); err != nil {
			t.Fatal(err)
		}
	}
	dlcFolder(t, filepath.Join(dir, "ULUS10418"), "ULUS10418")
	installedTitle(t, filepath.Join(dir, "Sun"), 0x0004000E00164800, 2112)
	// A file where the folder goes: no link can be made, whoever runs the test.
	writeFile(t, ppssppGameDir(home.Config), "")
	writeFile(t, sdTitles(home), "")
	for _, e := range []interface {
		Preparer
		Configurable
	}{PPSSPP{}, Azahar{}} {
		if err := e.Prepare(home); err != nil {
			t.Errorf("%T: the run stops: %v", e, err)
		}
		if err := setUpdatesDir(e, home, dir); err == nil {
			t.Errorf("%T: setting the folder hides that it cannot be linked", e)
		}
	}
}

func TestPPSSPPLeavesTheUsersLinksIntoTheUpdatesFolder(t *testing.T) {
	home := Home{Config: t.TempDir()}
	dir := t.TempDir()
	homebrew := filepath.Join(dir, "MyHomebrew")
	writeFile(t, filepath.Join(homebrew, "EBOOT.PBP"), "x")
	if err := os.MkdirAll(ppssppGameDir(home.Config), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(homebrew, filepath.Join(ppssppGameDir(home.Config), "MyHomebrew")); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{dir, ""} {
		if err := setUpdatesDir(PPSSPP{}, home, d); err != nil {
			t.Fatal(err)
		}
		if got := links(t, home); got["MyHomebrew"] != homebrew {
			t.Errorf("updates.dir %q: %v", d, got)
		}
	}
}

func TestPPSSPPLinksDLCUnderTheNameItsGameOpens(t *testing.T) {
	home := Home{Config: t.TempDir()}
	dir := t.TempDir()
	dlcFolder(t, dir, "ULES01243") // unpacked straight into the folder: it hides no other
	dlcFolder(t, filepath.Join(dir, "Backup", "ULUS10418"), "ULUS10418")
	dlcFolder(t, filepath.Join(dir, "Old Rock Band"), "ULUS10418")
	dlcFolder(t, filepath.Join(dir, "ULUS10418"), "ULUS10418")
	dlcFolder(t, filepath.Join(dir, "ULJS00354 - Railgun DLC"), "ULJS00354")
	if err := setUpdatesDir(PPSSPP{}, home, dir); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"ULES01243": dir, "ULUS10418": filepath.Join(dir, "ULUS10418"),
		"ULJS00354": filepath.Join(dir, "ULJS00354 - Railgun DLC")}
	if got := links(t, home); !maps.Equal(got, want) {
		t.Errorf("linked %v, want %v", got, want)
	}
}

func TestPPSSPPKeepsTheUpdatesDirInAConfigItSaved(t *testing.T) {
	home := Home{Config: t.TempDir()}
	dir := t.TempDir()
	if err := setUpdatesDir(PPSSPP{}, home, dir); err != nil { // before PPSSPP's first run: the file's first section
		t.Fatal(err)
	}
	path, _ := ppssppFile(home.Config, "")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, "\xEF\xBB\xBF"+string(data)) // as PPSSPP saves it
	if got, err := (PPSSPP{}).ReadSettings(home, Place{}); got[config.UpdatesDir] != dir {
		t.Errorf("read %v, %v", got, err)
	}
}

func TestAFailedChangeOfUpdatesDirKeepsTheOldOne(t *testing.T) {
	home := Home{Config: t.TempDir()}
	a, b := t.TempDir(), t.TempDir()
	dlcFolder(t, filepath.Join(a, "ULUS10418"), "ULUS10418")
	dlcFolder(t, filepath.Join(b, "ULUS10418"), "ULUS10418")
	if err := setUpdatesDir(PPSSPP{}, home, a); err != nil {
		t.Fatal(err)
	}
	// The links go through a parent that is a file: b's cannot be made, after a's is removed.
	old := pspDLCLinks(ppssppGameDir(home.Config), a)
	links2 := func(dir string) extraLinks {
		l := pspDLCLinks(ppssppGameDir(home.Config), dir)
		if dir == b {
			l.want["blocked/ULUS10418"] = "x"
		}
		return l
	}
	writeFile(t, filepath.Join(ppssppGameDir(home.Config), "blocked"), "")
	if err := changeLinks(links2, a, b); err == nil {
		t.Fatal("want an error")
	}
	if got := links(t, home); got["ULUS10418"] != old.want["ULUS10418"] {
		t.Errorf("linked %v, want a's back", got)
	}
}
