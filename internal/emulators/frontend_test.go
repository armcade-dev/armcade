package emulators

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

func missingResources(home Home) []string {
	missing := MissingResources(RetroArch{}, home)
	names := make([]string, 0, len(missing))
	for _, r := range missing {
		names = append(names, r.Name)
	}
	return names
}

func installResource(t *testing.T, home Home, name string, files map[string]string) error {
	t.Helper()
	i := slices.IndexFunc(RetroArch{}.Resources(home), func(r Resource) bool { return r.Name == name })
	return InstallResource(RetroArch{}.Resources(home)[i], bytes.NewReader(systemstest.Zip(files)))
}

// RetroArch's resources are the program's, in its data folder, whichever build reads them.
func TestRetroArchsResourcesAreUnpackedInItsDataFolder(t *testing.T) {
	home := Home{Data: t.TempDir()}
	if got := missingResources(home); !slices.Equal(got, []string{"assets", "info", "shaders"}) {
		t.Errorf("missing %v, want all", got)
	}
	if err := installResource(t, home, "assets", map[string]string{"xmb/font.ttf": "font", "old.png": "old"}); err != nil {
		t.Fatal(err)
	}
	if err := installResource(t, home, "assets", map[string]string{"xmb/font.ttf": "new font"}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home.Data, "retroarch", "assets")
	if font, _ := os.ReadFile(filepath.Join(dir, "xmb", "font.ttf")); string(font) != "new font" ||
		exists(filepath.Join(dir, "old.png")) {
		t.Errorf("want the resource replaced by the new zip's files, got font %q", font)
	}
	if got := missingResources(home); !slices.Equal(got, []string{"info", "shaders"}) {
		t.Errorf("missing %v, want info and shaders", got)
	}
}

func TestInstallResourceRejectsABadZipKeepingTheOneThere(t *testing.T) {
	home := Home{Data: t.TempDir()}
	if err := installResource(t, home, "assets", map[string]string{"font.ttf": "font"}); err != nil {
		t.Fatal(err)
	}
	err := installResource(t, home, "assets", map[string]string{"../../../escaped": "x"})
	if errs.CodeOf(err) != errs.CodeInvalidFile {
		t.Errorf("a name out of its folder: got %v, want %s", err, errs.CodeInvalidFile)
	}
	err = InstallResource(RetroArch{}.Resources(home)[0], bytes.NewReader([]byte("not a zip")))
	if errs.CodeOf(err) != errs.CodeInvalidFile {
		t.Errorf("not a zip: got %v, want %s", err, errs.CodeInvalidFile)
	}
	if font, _ := os.ReadFile(filepath.Join(home.Data, "retroarch", "assets", "font.ttf")); string(font) != "font" {
		t.Errorf("want the assets there kept, got %q", font)
	}
	entries, _ := os.ReadDir(filepath.Join(home.Data, "retroarch"))
	if len(entries) != 1 {
		t.Errorf("left behind: %v", entries)
	}
}
